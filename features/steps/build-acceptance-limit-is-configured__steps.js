'use strict';

const { AfterAll, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const driverTest = 'TestBuildAcceptanceLimitIsConfiguredDriver';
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
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'build-acc-limit-'));
      const repoDir = path.join(tmpDir, 'repo');
      fs.cpSync(process.cwd(), repoDir, {
        recursive: true,
        filter: (p) => !['.git', 'node_modules', '.kogen'].includes(path.basename(p)),
      });
      fs.copyFileSync(
        path.join(repoDir, 'features/steps/build-acceptance-limit-is-configured__driver/testdata/driver.go'),
        path.join(repoDir, 'verify/build_acceptance_limit_is_configured_driver_test.go'),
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
    env: { ...process.env, ...envExtra, BALIC_RESULT: resultPath },
  }, 60000);
  if (!fs.existsSync(resultPath)) {
    return {
      compileError: null,
      driverError: `${driverTest} via ${built.bin} ${args.join(' ')} in ./verify wrote no result (status=${r.status}, timedOut=${r.timedOut}):\n${r.stdout}\n${r.stderr}`,
    };
  }
  const data = JSON.parse(fs.readFileSync(resultPath, 'utf8'));
  fs.rmSync(resultPath, { force: true });
  return { compileError: null, driverError: null, data };
}

function requireResult(world) {
  const state = world.buildAcceptanceLimitIsConfigured;
  assert.ok(state, 'missing build-acceptance-limit-is-configured driver state');
  assert.equal(state.compileError, null, `compiling ${driverTest} in ./verify failed:\n${state.compileError}`);
  assert.equal(state.driverError, null, state.driverError);
  return state.data;
}

When('build-acceptance-limit-is-configured: the uncontracted build acceptance deadline is read', { timeout: 120000 }, async function () {
  this.buildAcceptanceLimitIsConfigured = await runDriver({ BALIC_MODE: 'default' });
});

Then('build-acceptance-limit-is-configured: the build acceptance deadline is 30 minutes', function () {
  const data = requireResult(this);
  assert.equal(data.deadline_ns, 30 * 60 * 1e9, `expected buildAcceptanceDeadline to be 30 minutes, got ${data.deadline_ns} ns`);
});

When('build-acceptance-limit-is-configured: Verify runs with an explicit {int} ms acceptance timeout and an acceptance command that copies a partial report for failed scenario {string} with message {string} and sleeps',
  { timeout: 120000 }, async function (timeoutMs, scenario, failureMsg) {
    this.buildAcceptanceLimitIsConfigured = await runDriver({
      BALIC_MODE: 'explicit_timeout',
      BALIC_EXPLICIT_MS: String(timeoutMs),
      BALIC_SCENARIO: scenario,
      BALIC_FAILURE_MSG: failureMsg,
    });
  });

When('build-acceptance-limit-is-configured: Verify runs with buildAcceptanceDeadline contracted to {int} ms, no explicit timeout setting, and a sleeping acceptance command',
  { timeout: 120000 }, async function (defaultMs) {
    this.buildAcceptanceLimitIsConfigured = await runDriver({
      BALIC_MODE: 'default_timeout',
      BALIC_DEFAULT_MS: String(defaultMs),
    });
  });

When('build-acceptance-limit-is-configured: Verify runs with buildAcceptanceDeadline contracted to {int} ms, an explicit timeout of none, and an acceptance command that sleeps {int} seconds before writing a passing report',
  { timeout: 120000 }, async function (defaultMs, sleepSecs) {
    this.buildAcceptanceLimitIsConfigured = await runDriver({
      BALIC_MODE: 'none_timeout',
      BALIC_DEFAULT_MS: String(defaultMs),
      BALIC_SLEEP_SECS: String(sleepSecs),
    });
  });

When('build-acceptance-limit-is-configured: Verify runs with buildAcceptanceDeadline contracted to {int} ms, an explicit {int} second timeout, and an acceptance command that sleeps {int} second before writing a passing report',
  { timeout: 120000 }, async function (defaultMs, explicitSecs, sleepSecs) {
    this.buildAcceptanceLimitIsConfigured = await runDriver({
      BALIC_MODE: 'explicit_replaces_default',
      BALIC_DEFAULT_MS: String(defaultMs),
      BALIC_EXPLICIT_MS: String(explicitSecs * 1000),
      BALIC_SLEEP_SECS: String(sleepSecs),
    });
  });

Then('build-acceptance-limit-is-configured: Verify finishes in under {int} seconds without a runner error and Failing is {string}', function (maxSeconds, expectedFailing) {
  const data = requireResult(this);
  assert.ok(data.elapsed_ms < maxSeconds * 1000, `expected Verify to finish in under ${maxSeconds}s, took ${data.elapsed_ms} ms`);
  assert.equal(data.err, '', `expected nil runner error from Verify, got: ${data.err}`);
  assert.deepEqual(data.failing, [expectedFailing], `expected Pass.Failing to be [${expectedFailing}], got ${JSON.stringify(data.failing)}`);
});

Then('build-acceptance-limit-is-configured: the pass feedback contains {string}, {string}, and {string}', function (a, b, c) {
  const data = requireResult(this);
  for (const needle of [a, b, c]) {
    assert.ok(data.feedback.includes(needle), `expected feedback to contain ${JSON.stringify(needle)}, got:\n${data.feedback}`);
  }
});

Then('build-acceptance-limit-is-configured: the pass feedback contains {string} and {string}', function (a, b) {
  const data = requireResult(this);
  for (const needle of [a, b]) {
    assert.ok(data.feedback.includes(needle), `expected feedback to contain ${JSON.stringify(needle)}, got:\n${data.feedback}`);
  }
});

Then('build-acceptance-limit-is-configured: Verify succeeds with a green pass', function () {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil error from Verify, got: ${data.err}`);
  assert.equal(data.green, true, `expected green pass, got failing=${JSON.stringify(data.failing)} feedback:\n${data.feedback}`);
  assert.deepEqual(data.failing, [], `expected empty Failing, got ${JSON.stringify(data.failing)}`);
});
