'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, AfterAll } = require('@cucumber/cucumber');

const KEY = 'skip-acceptance-without-a-feature';
const DRIVER_PKG = './features/steps/skip-acceptance-without-a-feature__driver';

let driverPromise = null;
let driverDir = null;

function execFileAsync(cmd, args, opts) {
  return new Promise((resolve, reject) => {
    execFile(cmd, args, opts, (err, stdout, stderr) => {
      if (err) {
        err.stdout = stdout;
        err.stderr = stderr;
        reject(err);
        return;
      }
      resolve({ stdout, stderr });
    });
  });
}

function getDriver() {
  if (!driverPromise) {
    driverPromise = (async () => {
      driverDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-scenarioless-bin-'));
      const bin = path.join(driverDir, 'driver');
      await execFileAsync('go', ['build', '-o', bin, DRIVER_PKG], { cwd: process.cwd() });
      return bin;
    })();
  }
  return driverPromise;
}

AfterAll(async function () {
  if (driverDir) {
    fs.rmSync(driverDir, { recursive: true, force: true });
    driverDir = null;
    driverPromise = null;
  }
});

async function runMode(world, mode) {
  const bin = await getDriver();
  const { stdout } = await execFileAsync(bin, ['-mode', mode], { cwd: process.cwd() });
  world[KEY] = { mode, result: JSON.parse(stdout) };
}

function getResult(world) {
  const state = world[KEY];
  assert.ok(state && state.result, 'expected driver result to be recorded');
  return state.result;
}

Given(
  'skip-acceptance-without-a-feature: a repository without an Intent acceptance feature and with fixers, setup, a maintained model, a maintained feature, a check and a maintained specification',
  function () {
    this[KEY] = { mode: 'scenarioless' };
  }
);

When(
  'skip-acceptance-without-a-feature: a whole verification pass runs with Scenarioless set',
  async function () {
    await runMode(this, 'scenarioless');
  }
);

Then(
  'skip-acceptance-without-a-feature: the pass is green without running the acceptance command',
  function () {
    const res = getResult(this);
    assert.equal(res.missing_input_field, false, 'verify.Input must have a bool Scenarioless field');
    assert.equal(res.panicked, false, `unexpected panic: ${res.panic || ''}`);
    assert.equal(res.err || '', '', `unexpected verify error: ${res.err || ''}`);
    assert.equal(res.green, true, `expected green pass, failing=${JSON.stringify(res.failing)}`);
    assert.ok(!(res.trace || []).includes('intent-acceptance'), `Intent acceptance ran unexpectedly: ${JSON.stringify(res.trace)}`);
  }
);

Then(
  'skip-acceptance-without-a-feature: acceptance is recorded as passed with zero scenarios',
  function () {
    const res = getResult(this);
    assert.equal(res.acceptance_nil, false, 'expected non-nil Pass.Acceptance');
    assert.equal(res.acceptance_status, 0, 'expected acceptance status 0');
    assert.equal(res.acceptance_passed, 0, 'expected acceptance passed count 0');
    assert.equal(res.acceptance_failed, 0, 'expected acceptance failed count 0');
    assert.equal(res.acceptance_scenarios, 0, 'expected 0 acceptance scenarios');
    assert.equal(res.acceptance_problems, 0, 'expected 0 acceptance problems');
    assert.equal(res.valid, true, 'expected pass.Valid() to be true');
    assert.equal(res.complete, true, 'expected pass.Complete(cfg, nil, nil) to be true');
  }
);

Then(
  'skip-acceptance-without-a-feature: the pass record carries scenarioless and round-trips through JSON',
  function () {
    const res = getResult(this);
    assert.equal(res.has_pass_scenarioless, true, 'verify.Pass must have a bool Scenarioless field');
    assert.equal(res.pass_scenarioless, true, 'expected Pass.Scenarioless to be true');
    assert.equal(res.json_has_scenarioless, true, 'expected JSON pass record to carry scenarioless');
    assert.equal(res.json_scenarioless, true, 'expected JSON scenarioless to be true');
    assert.equal(res.roundtrip_scenarioless, true, 'expected JSON round-trip to preserve Pass.Scenarioless');
  }
);

Then(
  'skip-acceptance-without-a-feature: the checks line is {string}',
  function (expected) {
    const res = getResult(this);
    assert.equal(res.checks_line, expected);
  }
);

Then(
  'skip-acceptance-without-a-feature: fixers, setup, maintained model, maintained feature, configured checks and maintained specification ran as before',
  function () {
    const res = getResult(this);
    const trace = res.trace || [];
    for (const item of ['fix-1', 'setup-1', 'maintained-model', 'maintained-feature', 'lint']) {
      assert.ok(trace.includes(item), `expected ${item} in trace ${JSON.stringify(trace)}`);
    }
    assert.equal(res.maintained_models_ok, true, 'expected maintained model result ok');
    assert.equal(res.maintained_features_ok, true, 'expected maintained feature result passed');
    assert.equal(res.spec_update_not_updated, true, 'expected maintained specification tracking to record SpecsNotUpdated');
  }
);

Given(
  'skip-acceptance-without-a-feature: a repository with an acceptance suite requiring full coverage and an uncovered feature',
  function () {
    this[KEY] = { mode: 'suite' };
  }
);

When(
  'skip-acceptance-without-a-feature: a whole verification pass runs with Scenarioless set and the acceptance suite configured',
  async function () {
    await runMode(this, 'suite');
  }
);

Then(
  'skip-acceptance-without-a-feature: the pass completes without panicking',
  function () {
    const res = getResult(this);
    assert.equal(res.missing_input_field, false, 'verify.Input must have a bool Scenarioless field');
    assert.equal(res.panicked, false, `unexpected panic: ${res.panic || ''}`);
    assert.equal(res.err || '', '', `unexpected verify error: ${res.err || ''}`);
  }
);

Then(
  'skip-acceptance-without-a-feature: the pass is green with acceptance suite coverage skipped',
  function () {
    const res = getResult(this);
    assert.equal(res.green, true, `expected green pass, failing=${JSON.stringify(res.failing)}`);
    assert.equal(res.uncovered_nil, true, 'expected Pass.UncoveredAcceptance to be nil');
    assert.equal(res.uncovered_count_nil, true, 'expected Pass.UncoveredAcceptanceCount to be nil');
    assert.equal(res.json_has_uncovered, false, 'expected JSON pass record to omit uncovered_acceptance');
  }
);

Given(
  'skip-acceptance-without-a-feature: a repository with an acceptance feature and an acceptance suite',
  function () {
    this[KEY] = { mode: 'normal' };
  }
);

When(
  'skip-acceptance-without-a-feature: a whole verification pass runs without Scenarioless set',
  async function () {
    await runMode(this, 'normal');
  }
);

Then(
  'skip-acceptance-without-a-feature: the acceptance command runs',
  function () {
    const res = getResult(this);
    assert.equal(res.missing_input_field, false, 'verify.Input must have a bool Scenarioless field');
    assert.equal(res.panicked, false, `unexpected panic: ${res.panic || ''}`);
    assert.equal(res.err || '', '', `unexpected verify error: ${res.err || ''}`);
    assert.equal(res.green, true, `expected green pass, failing=${JSON.stringify(res.failing)}`);
    assert.ok((res.trace || []).includes('intent-acceptance'), `expected Intent acceptance to run, trace=${JSON.stringify(res.trace)}`);
    assert.deepEqual(res.uncovered_acceptance, ['suite/uncovered.feature']);
  }
);

Then(
  'skip-acceptance-without-a-feature: the pass record omits scenarioless',
  function () {
    const res = getResult(this);
    assert.equal(res.pass_scenarioless, false, 'expected Pass.Scenarioless to be false');
    assert.equal(res.json_has_scenarioless, false, 'expected JSON pass record to omit scenarioless');
  }
);

Then(
  'skip-acceptance-without-a-feature: the zero-scenario non-scenarioless checks line is {string}',
  function (expected) {
    const res = getResult(this);
    assert.equal(res.zero_checks_line, expected);
  }
);
