'use strict';

const { AfterAll, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const driverTest = 'TestFinishedRunLeftAliveFailsWithCauseDriver';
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
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'finished-left-alive-'));
      const repoDir = path.join(tmpDir, 'repo');
      fs.cpSync(process.cwd(), repoDir, {
        recursive: true,
        filter: (p) => !['.git', 'node_modules', '.kogen'].includes(path.basename(p)),
      });
      fs.copyFileSync(
        path.join(repoDir, 'features/steps/finished-run-left-alive-fails-with-cause__driver/testdata/driver.go'),
        path.join(repoDir, 'verify/finished_run_left_alive_fails_with_cause_driver_test.go'),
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
    env: { ...process.env, ...envExtra, FRLA_RESULT: resultPath },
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
  const state = world.finishedRunLeftAliveFailsWithCause;
  assert.ok(state, 'missing finished-run-left-alive-fails-with-cause driver state');
  assert.equal(state.compileError, null, `compiling ${driverTest} in ./verify failed:\n${state.compileError}`);
  assert.equal(state.driverError, null, state.driverError);
  return state.data;
}

When('finished-run-left-alive-fails-with-cause: Verify runs with a {int} ms grace and a passing acceptance command ending in testRunFinished that records a child pid and sleeps',
  { timeout: 120000 }, async function (graceMs) {
    this.finishedRunLeftAliveFailsWithCause = await runDriver({
      FRLA_MODE: 'passing_sleep',
      FRLA_GRACE_MS: String(graceMs),
    });
  });

When('finished-run-left-alive-fails-with-cause: Verify runs with a {int} ms grace and a failing acceptance command for scenario {string} ending in testRunFinished that sleeps',
  { timeout: 120000 }, async function (graceMs, scenario) {
    this.finishedRunLeftAliveFailsWithCause = await runDriver({
      FRLA_MODE: 'failing_sleep',
      FRLA_GRACE_MS: String(graceMs),
      FRLA_SCENARIO: scenario,
    });
  });

When('finished-run-left-alive-fails-with-cause: Verify runs under an Attempt with a {int} ms step bound, a {int} ms grace, and a passing acceptance command ending in testRunFinished that sleeps',
  { timeout: 120000 }, async function (stepBoundMs, graceMs) {
    this.finishedRunLeftAliveFailsWithCause = await runDriver({
      FRLA_MODE: 'attempt_passing_sleep',
      FRLA_STEP_BOUND_MS: String(stepBoundMs),
      FRLA_GRACE_MS: String(graceMs),
    });
  });

Then('finished-run-left-alive-fails-with-cause: Verify returns without a runner error and Failing is {string}', function (expectedFailing) {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil runner error from Verify, got: ${data.err}`);
  assert.deepEqual(data.failing, [expectedFailing], `expected Failing [${expectedFailing}], got ${JSON.stringify(data.failing)} (feedback: ${data.feedback})`);
});

Then('finished-run-left-alive-fails-with-cause: the pass feedback contains {string}', function (want) {
  const data = requireResult(this);
  assert.ok(data.feedback.includes(want), `expected feedback to contain ${JSON.stringify(want)}, got:\n${data.feedback}`);
});

Then('finished-run-left-alive-fails-with-cause: the pass feedback contains {string} before {string} and does not contain {string}', function (first, second, forbid) {
  const data = requireResult(this);
  const firstIdx = data.feedback.indexOf(first);
  const secondIdx = data.feedback.indexOf(second);
  assert.ok(firstIdx >= 0, `expected feedback to contain ${JSON.stringify(first)}, got:\n${data.feedback}`);
  assert.ok(secondIdx >= 0, `expected feedback to contain ${JSON.stringify(second)}, got:\n${data.feedback}`);
  assert.ok(firstIdx < secondIdx, `expected ${JSON.stringify(first)} (at ${firstIdx}) before ${JSON.stringify(second)} (at ${secondIdx}) in:\n${data.feedback}`);
  assert.ok(!data.feedback.includes(forbid), `expected feedback not to contain ${JSON.stringify(forbid)}, got:\n${data.feedback}`);
});

Then('finished-run-left-alive-fails-with-cause: the recorded child process is no longer alive', function () {
  const data = requireResult(this);
  assert.ok(data.pid > 0, `expected recorded child pid > 0, got ${data.pid}`);
  assert.equal(data.child_alive, false, `expected child process ${data.pid} to be stopped after Verify returned`);
});

Then('finished-run-left-alive-fails-with-cause: the run log holds {int} {string} event with grace_ms {int}', function (expectedCount, eventName, expectedGraceMs) {
  const data = requireResult(this);
  const events = (data.complete_events || []).filter((e) => e.event === eventName);
  assert.equal(events.length, expectedCount, `expected ${expectedCount} ${eventName} event(s), got ${JSON.stringify(data.complete_events)}`);
  assert.equal(events[0].grace_ms, expectedGraceMs, `expected grace_ms ${expectedGraceMs}, got ${JSON.stringify(events[0])}`);
});

Then('finished-run-left-alive-fails-with-cause: the attempt records the acceptance step as {string} with timed_out false', function (expectedStatus) {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil error from Verify under Attempt, got: ${data.err}`);
  assert.equal(data.attempt_step_status, expectedStatus, `expected attempt acceptance step status ${expectedStatus}, got ${data.attempt_step_status} (timed_out=${data.attempt_step_timed_out})`);
  assert.equal(data.attempt_step_timed_out, false, 'expected attempt acceptance step TimedOut to be false');
});
