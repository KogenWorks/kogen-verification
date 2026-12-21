'use strict';

const { AfterAll, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const driverTest = 'TestBoundBuildAcceptanceRunDriver';
let tmpDir;
let buildPromise;
let runCounter = 0;

function runAsync(command, args, opts, timeoutMs) {
  return new Promise((resolve) => {
    const child = spawn(command, args, { ...opts, stdio: ['ignore', 'pipe', 'pipe'] });
    let stdout = '';
    let stderr = '';
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill('SIGKILL');
    }, timeoutMs);
    child.stdout.on('data', (d) => { stdout += d; });
    child.stderr.on('data', (d) => { stderr += d; });
    child.on('error', (err) => {
      clearTimeout(timer);
      resolve({ status: -1, stdout, stderr: stderr + String(err), timedOut });
    });
    child.on('close', (status) => {
      clearTimeout(timer);
      resolve({ status, stdout, stderr, timedOut });
    });
  });
}

function ensureBuilt() {
  if (!buildPromise) {
    buildPromise = (async () => {
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'bound-build-acc-'));
      const repoDir = path.join(tmpDir, 'repo');
      fs.cpSync(process.cwd(), repoDir, {
        recursive: true,
        filter: (p) => !['.git', 'node_modules', '.kogen'].includes(path.basename(p)),
      });
      fs.copyFileSync(
        path.join(repoDir, 'features/steps/bound-build-acceptance-run__driver/testdata/driver.go'),
        path.join(repoDir, 'verify/bound_build_acceptance_run_driver_test.go'),
      );
      const bin = path.join(tmpDir, 'verify.test');
      const build = await runAsync('go', ['test', '-c', '-o', bin, './verify'], { cwd: repoDir, env: process.env }, 100000);
      if (build.status !== 0) {
        return { bin: null, repoDir, compileError: `${build.stdout}\n${build.stderr}`.trim() };
      }
      return { bin, repoDir, compileError: null };
    })();
  }
  return buildPromise;
}

AfterAll(function () {
  if (tmpDir) {
    fs.rmSync(tmpDir, { recursive: true, force: true });
    tmpDir = null;
  }
});

async function runDriver(envExtra) {
  const built = await ensureBuilt();
  if (built.compileError) {
    return { compileError: built.compileError };
  }
  const resultPath = path.join(tmpDir, `result-${++runCounter}.json`);
  const args = ['-test.run', `^${driverTest}$`, '-test.count=1'];
  const r = await runAsync(built.bin, args, {
    cwd: path.join(built.repoDir, 'verify'),
    env: { ...process.env, ...envExtra, BBEAR_RESULT: resultPath },
  }, 60000);
  if (!fs.existsSync(resultPath)) {
    return {
      compileError: null,
      driverError: `${driverTest} via ${built.bin} ${args.join(' ')} wrote no result (status=${r.status}, timedOut=${r.timedOut}):\n${r.stdout}\n${r.stderr}`,
    };
  }
  const data = JSON.parse(fs.readFileSync(resultPath, 'utf8'));
  fs.rmSync(resultPath, { force: true });
  return { compileError: null, driverError: null, data };
}

function requireResult(world) {
  const state = world.boundBuildAcceptanceRun;
  assert.ok(state, 'missing bound-build-acceptance-run driver state');
  assert.equal(state.compileError, null, `compiling ${driverTest} in ./verify failed:\n${state.compileError}`);
  assert.equal(state.driverError, null, state.driverError);
  return state.data;
}

When('bound-build-acceptance-run: the uncontracted build acceptance deadline is read', { timeout: 120000 }, async function () {
  this.boundBuildAcceptanceRun = await runDriver({ BBEAR_MODE: 'default' });
});

Then('bound-build-acceptance-run: the build acceptance deadline is 20 minutes', function () {
  const data = requireResult(this);
  assert.equal(data.deadline_ns, 20 * 60 * 1e9, `expected buildAcceptanceDeadline to be 20 minutes, got ${data.deadline_ns} ns`);
});

When('bound-build-acceptance-run: Verify runs with a {int} ms deadline and an acceptance command that records a child pid, writes a report ending in failed scenario {string} with message {string}, and sleeps',
  { timeout: 120000 }, async function (deadlineMs, scenario, failureMsg) {
    this.boundBuildAcceptanceRun = await runDriver({
      BBEAR_MODE: 'report_sleep',
      BBEAR_DEADLINE_MS: String(deadlineMs),
      BBEAR_SCENARIO: scenario,
      BBEAR_FAILURE_MSG: failureMsg,
    });
  });

When('bound-build-acceptance-run: Verify runs with a {int} ms deadline and a silent acceptance command that sleeps without writing a report',
  { timeout: 120000 }, async function (deadlineMs) {
    this.boundBuildAcceptanceRun = await runDriver({
      BBEAR_MODE: 'silent_sleep',
      BBEAR_DEADLINE_MS: String(deadlineMs),
    });
  });

When('bound-build-acceptance-run: Verify runs with a {int} ms deadline and a passing acceptance command',
  { timeout: 120000 }, async function (deadlineMs) {
    this.boundBuildAcceptanceRun = await runDriver({
      BBEAR_MODE: 'timely',
      BBEAR_DEADLINE_MS: String(deadlineMs),
    });
  });

Then('bound-build-acceptance-run: Verify finishes in under {int} seconds without a runner error and Failing is {string}', function (maxSeconds, expectedFailing) {
  const data = requireResult(this);
  assert.ok(data.elapsed_ms < maxSeconds * 1000, `expected Verify to finish in under ${maxSeconds}s, took ${data.elapsed_ms} ms`);
  assert.equal(data.err, '', `expected nil runner error from Verify, got: ${data.err}`);
  assert.deepEqual(data.failing, [expectedFailing], `expected Pass.Failing to be [${expectedFailing}], got ${JSON.stringify(data.failing)}`);
});

Then('bound-build-acceptance-run: the pass feedback contains {string}, {string}, and {string}', function (a, b, c) {
  const data = requireResult(this);
  for (const needle of [a, b, c]) {
    assert.ok(data.feedback.includes(needle), `expected feedback to contain ${JSON.stringify(needle)}, got:\n${data.feedback}`);
  }
});

Then('bound-build-acceptance-run: the pass feedback contains {string} and {string}', function (a, b) {
  const data = requireResult(this);
  for (const needle of [a, b]) {
    assert.ok(data.feedback.includes(needle), `expected feedback to contain ${JSON.stringify(needle)}, got:\n${data.feedback}`);
  }
});

Then('bound-build-acceptance-run: the recorded child process is no longer alive', function () {
  const data = requireResult(this);
  assert.ok(data.pid > 0, `expected recorded child pid > 0, got ${data.pid}`);
  assert.equal(data.child_alive, false, `expected child process ${data.pid} to be stopped after Verify returned`);
});

Then('bound-build-acceptance-run: Verify succeeds with a green pass', function () {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil error from Verify, got: ${data.err}`);
  assert.equal(data.green, true, `expected green pass, got failing=${JSON.stringify(data.failing)} feedback:\n${data.feedback}`);
  assert.deepEqual(data.failing, [], `expected empty Failing, got ${JSON.stringify(data.failing)}`);
});
