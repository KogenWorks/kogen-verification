'use strict';

const { AfterAll, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const driverTest = 'TestAcceptanceEndsWhenReportFinishesDriver';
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
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'acc-ends-report-'));
      const repoDir = path.join(tmpDir, 'repo');
      fs.cpSync(process.cwd(), repoDir, {
        recursive: true,
        filter: (p) => !['.git', 'node_modules', '.kogen'].includes(path.basename(p)),
      });
      fs.copyFileSync(
        path.join(repoDir, 'features/steps/acceptance-ends-when-report-finishes__driver/testdata/driver.go'),
        path.join(repoDir, 'verify/acceptance_ends_when_report_finishes_driver_test.go'),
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
    env: { ...process.env, ...envExtra, AEWRF_RESULT: resultPath },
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
  const state = world.acceptanceEndsWhenReportFinishes;
  assert.ok(state, 'missing acceptance-ends-when-report-finishes driver state');
  assert.equal(state.compileError, null, `compiling ${driverTest} in ./verify failed:\n${state.compileError}`);
  assert.equal(state.driverError, null, state.driverError);
  return state.data;
}

When('acceptance-ends-when-report-finishes: the uncontracted acceptance exit grace is read', { timeout: 120000 }, async function () {
  this.acceptanceEndsWhenReportFinishes = await runDriver({ AEWRF_MODE: 'default' });
});

Then('acceptance-ends-when-report-finishes: the acceptance exit grace is 10 seconds', function () {
  const data = requireResult(this);
  assert.equal(data.grace_ns, 10 * 1e9, `expected acceptanceExitGrace to be 10s, got ${data.grace_ns} ns`);
});

When('acceptance-ends-when-report-finishes: Verify runs with a {int} ms grace and a passing acceptance command ending in testRunFinished that records a child pid and sleeps',
  { timeout: 120000 }, async function (graceMs) {
    this.acceptanceEndsWhenReportFinishes = await runDriver({
      AEWRF_MODE: 'passing_sleep',
      AEWRF_GRACE_MS: String(graceMs),
    });
  });

When('acceptance-ends-when-report-finishes: Verify runs with a {int} ms grace and a failing acceptance command for scenario {string} ending in testRunFinished that records a child pid and sleeps',
  { timeout: 120000 }, async function (graceMs, scenario) {
    this.acceptanceEndsWhenReportFinishes = await runDriver({
      AEWRF_MODE: 'failing_sleep',
      AEWRF_GRACE_MS: String(graceMs),
      AEWRF_SCENARIO: scenario,
    });
  });

When('acceptance-ends-when-report-finishes: Verify runs under an Attempt with a {int} ms step bound, a {int} ms grace, and a passing acceptance command ending in testRunFinished that sleeps',
  { timeout: 120000 }, async function (stepBoundMs, graceMs) {
    this.acceptanceEndsWhenReportFinishes = await runDriver({
      AEWRF_MODE: 'attempt_passing_sleep',
      AEWRF_STEP_BOUND_MS: String(stepBoundMs),
      AEWRF_GRACE_MS: String(graceMs),
    });
  });

When('acceptance-ends-when-report-finishes: Verify runs with a {int} ms grace, a {int} ms build acceptance deadline, and an acceptance command whose report has no testRunFinished and sleeps',
  { timeout: 120000 }, async function (graceMs, deadlineMs) {
    this.acceptanceEndsWhenReportFinishes = await runDriver({
      AEWRF_MODE: 'no_finished_sleep',
      AEWRF_GRACE_MS: String(graceMs),
      AEWRF_DEADLINE_MS: String(deadlineMs),
    });
  });

When('acceptance-ends-when-report-finishes: Verify runs with a {int} ms grace, a {int} ms build acceptance deadline, and an acceptance command whose report has a cut-off last line and sleeps',
  { timeout: 120000 }, async function (graceMs, deadlineMs) {
    this.acceptanceEndsWhenReportFinishes = await runDriver({
      AEWRF_MODE: 'cutoff_sleep',
      AEWRF_GRACE_MS: String(graceMs),
      AEWRF_DEADLINE_MS: String(deadlineMs),
    });
  });

Then('acceptance-ends-when-report-finishes: Verify finishes without a runner error, Failing is empty, and acceptance status is {int}', function (expectedStatus) {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil runner error from Verify, got: ${data.err}`);
  assert.deepEqual(data.failing, [], `expected empty Failing, got ${JSON.stringify(data.failing)} (feedback: ${data.feedback})`);
  assert.equal(data.has_acceptance, true, 'expected Pass.Acceptance to be non-nil');
  assert.equal(data.acceptance_status, expectedStatus, `expected acceptance status ${expectedStatus}, got ${data.acceptance_status}`);
});

Then('acceptance-ends-when-report-finishes: Verify finishes without a runner error and Failing is {string}', function (expectedFailing) {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil runner error from Verify, got: ${data.err}`);
  assert.deepEqual(data.failing, [expectedFailing], `expected Failing [${expectedFailing}], got ${JSON.stringify(data.failing)}`);
});

Then('acceptance-ends-when-report-finishes: the pass feedback contains {string} and does not contain {string}', function (want, forbid) {
  const data = requireResult(this);
  assert.ok(data.feedback.includes(want), `expected feedback to contain ${JSON.stringify(want)}, got:\n${data.feedback}`);
  assert.ok(!data.feedback.includes(forbid), `expected feedback not to contain ${JSON.stringify(forbid)}, got:\n${data.feedback}`);
});

Then('acceptance-ends-when-report-finishes: the recorded child process is no longer alive', function () {
  const data = requireResult(this);
  assert.ok(data.pid > 0, `expected recorded child pid > 0, got ${data.pid}`);
  assert.equal(data.child_alive, false, `expected child process ${data.pid} to be stopped after Verify returned`);
});

Then('acceptance-ends-when-report-finishes: the run log holds {int} {string} event with grace_ms {int}', function (expectedCount, eventName, expectedGraceMs) {
  const data = requireResult(this);
  const events = (data.complete_events || []).filter((e) => e.event === eventName);
  assert.equal(events.length, expectedCount, `expected ${expectedCount} ${eventName} event(s), got ${JSON.stringify(data.complete_events)}`);
  assert.equal(events[0].grace_ms, expectedGraceMs, `expected grace_ms ${expectedGraceMs}, got ${JSON.stringify(events[0])}`);
});

Then('acceptance-ends-when-report-finishes: the attempt records the acceptance step as {string} rather than {string}', function (expectedStatus, forbiddenStatus) {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil error from Verify under Attempt, got: ${data.err}`);
  assert.equal(data.attempt_step_status, expectedStatus, `expected attempt acceptance step status ${expectedStatus}, got ${data.attempt_step_status} (timed_out=${data.attempt_step_timed_out})`);
  assert.notEqual(data.attempt_step_status, forbiddenStatus, `attempt acceptance step must not be ${forbiddenStatus}`);
  assert.equal(data.attempt_step_timed_out, false, 'expected attempt acceptance step TimedOut to be false');
});

Then('acceptance-ends-when-report-finishes: the pass feedback contains {string} and the run log holds no {string} event', function (want, eventName) {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil runner error from Verify, got: ${data.err}`);
  assert.ok(data.feedback.includes(want), `expected feedback to contain ${JSON.stringify(want)}, got:\n${data.feedback}`);
  const events = (data.complete_events || []).filter((e) => e.event === eventName);
  assert.equal(events.length, 0, `expected no ${eventName} event, got ${JSON.stringify(events)}`);
});
