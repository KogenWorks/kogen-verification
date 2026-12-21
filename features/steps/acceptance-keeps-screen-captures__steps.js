'use strict';

const { AfterAll, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const driverTest = 'TestAcceptanceKeepsScreenCapturesDriver';
const baselineAcceptanceKeys = new Set([
  'status',
  'output',
  'scenarios',
  'problems',
  'binding_problems',
  'passed',
  'failed',
]);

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
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'acc-captures-'));
      const repoDir = path.join(tmpDir, 'repo');
      fs.cpSync(process.cwd(), repoDir, {
        recursive: true,
        filter: (p) => !['.git', 'node_modules', '.kogen'].includes(path.basename(p)),
      });
      fs.copyFileSync(
        path.join(repoDir, 'features/steps/acceptance-keeps-screen-captures__driver/testdata/driver.go'),
        path.join(repoDir, 'verify/acceptance_keeps_screen_captures_driver_test.go'),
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
    env: { ...process.env, ...envExtra, AKSC_RESULT: resultPath },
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
  const state = world.acceptanceKeepsScreenCaptures;
  assert.ok(state, 'missing acceptance-keeps-screen-captures driver state');
  assert.equal(state.compileError, null, `compiling ${driverTest} in ./verify failed:\n${state.compileError}`);
  assert.equal(state.driverError, null, state.driverError);
  return state.data;
}

function extraAcceptanceEntries(acceptance) {
  assert.ok(acceptance && typeof acceptance === 'object', `expected acceptance object, got ${JSON.stringify(acceptance)}`);
  return Object.entries(acceptance).filter(([k]) => !baselineAcceptanceKeys.has(k));
}

function collectObjects(value, parentKey, out) {
  if (Array.isArray(value)) {
    for (const item of value) {
      collectObjects(item, parentKey, out);
    }
    return;
  }
  if (value && typeof value === 'object') {
    out.push({ parentKey, obj: value });
    for (const [k, v] of Object.entries(value)) {
      collectObjects(v, k, out);
    }
  }
}

function isIgnoredContext(parentKey) {
  return typeof parentKey === 'string' && parentKey.toLowerCase().includes('ignored');
}

When('acceptance-keeps-screen-captures: Verify runs with an acceptance step that writes valid PNG {string} into KOGEN_CAPTURE_DIR',
  { timeout: 120000 }, async function (filename) {
    this.acceptanceKeepsScreenCaptures = await runDriver({
      AKSC_MODE: 'valid_png',
      AKSC_FILE: filename,
    });
  });

When('acceptance-keeps-screen-captures: Verify runs with an acceptance step that writes {string} and {string} into KOGEN_CAPTURE_DIR',
  { timeout: 120000 }, async function (nonPng, nestedPng) {
    this.acceptanceKeepsScreenCaptures = await runDriver({
      AKSC_MODE: 'ignored_files',
      AKSC_NON_PNG: nonPng,
      AKSC_NESTED_PNG: nestedPng,
    });
  });

When('acceptance-keeps-screen-captures: Verify runs once writing {string} and then runs again on a changed tree writing nothing',
  { timeout: 120000 }, async function (filename) {
    this.acceptanceKeepsScreenCaptures = await runDriver({
      AKSC_MODE: 'two_runs_changed_tree',
      AKSC_FILE: filename,
    });
  });

When('acceptance-keeps-screen-captures: Verify runs with an acceptance step that ignores KOGEN_CAPTURE_DIR',
  { timeout: 120000 }, async function () {
    this.acceptanceKeepsScreenCaptures = await runDriver({
      AKSC_MODE: 'ignore_var',
    });
  });

When('acceptance-keeps-screen-captures: Verify runs with an acceptance step that records KOGEN_CAPTURE_DIR and KOGEN_ACCEPTANCE_REPORT',
  { timeout: 120000 }, async function () {
    this.acceptanceKeepsScreenCaptures = await runDriver({
      AKSC_MODE: 'record_env',
    });
  });

Then('acceptance-keeps-screen-captures: the acceptance pass succeeds', function () {
  const data = requireResult(this);
  assert.equal(data.err, '', `expected nil error from Verify, got: ${data.err}`);
  assert.equal(data.green, true, `expected green pass, got pass=${JSON.stringify(data.pass_json)}`);
});

Then('acceptance-keeps-screen-captures: the acceptance record lists {string} with its sha256, byte size and the run\'s candidate tree identity', function (filename) {
  const data = requireResult(this);
  const extras = extraAcceptanceEntries(data.pass_json.acceptance);
  assert.ok(extras.length > 0, `expected capture field in acceptance record, got keys ${JSON.stringify(Object.keys(data.pass_json.acceptance))}`);
  const objs = [];
  for (const [k, v] of extras) {
    collectObjects(v, k, objs);
  }
  const matches = objs.filter(({ parentKey, obj }) =>
    !isIgnoredContext(parentKey) && Object.values(obj).includes(filename),
  );
  assert.ok(matches.length > 0, `expected kept capture entry for ${filename} in ${JSON.stringify(Object.fromEntries(extras))}`);
  const hit = matches.find(({ obj }) =>
    obj.sha256 === data.expected_sha256 &&
    Object.values(obj).includes(data.expected_size) &&
    Object.values(obj).includes(data.tree),
  );
  assert.ok(
    hit,
    `expected entry for ${filename} with sha256=${data.expected_sha256}, size=${data.expected_size}, tree=${data.tree}; got ${JSON.stringify(matches.map((m) => m.obj))}`,
  );
});

Then('acceptance-keeps-screen-captures: the bytes of {string} are kept in custody outside the checkout', function (filename) {
  const data = requireResult(this);
  const kept = (data.custody_files || []).find((f) =>
    path.basename(f.path) === filename &&
    f.sha256 === data.expected_sha256 &&
    f.size === data.expected_size &&
    !f.inside_checkout,
  );
  assert.ok(
    kept,
    `expected ${filename} (sha256=${data.expected_sha256}, size=${data.expected_size}) kept in custody outside checkout; found ${JSON.stringify(data.custody_files)}`,
  );
});

Then('acceptance-keeps-screen-captures: the acceptance record lists {string} as ignored with a reason and not kept in custody', function (filename) {
  const data = requireResult(this);
  const extras = extraAcceptanceEntries(data.pass_json.acceptance);
  assert.ok(extras.length > 0, `expected capture field in acceptance record for ignored ${filename}, got keys ${JSON.stringify(Object.keys(data.pass_json.acceptance))}`);
  const objs = [];
  for (const [k, v] of extras) {
    collectObjects(v, k, objs);
  }
  const ignoredEntry = objs.find(({ parentKey, obj }) =>
    isIgnoredContext(parentKey) &&
    Object.values(obj).includes(filename) &&
    obj.sha256 === undefined &&
    Object.entries(obj).some(([, v]) => typeof v === 'string' && v.trim() !== '' && v !== filename),
  );
  assert.ok(
    ignoredEntry,
    `expected ignored entry with a reason for ${filename} in ${JSON.stringify(Object.fromEntries(extras))}`,
  );
  const keptHit = objs.find(({ parentKey, obj }) =>
    !isIgnoredContext(parentKey) && Object.values(obj).includes(filename),
  );
  assert.equal(keptHit, undefined, `${filename} must not be listed as a kept capture: ${JSON.stringify(keptHit)}`);
  const custodyHit = (data.custody_files || []).find((f) =>
    f.rel === filename || path.basename(f.path) === path.basename(filename) ||
    f.sha256 === data.non_png_sha256 || f.sha256 === data.nested_png_sha256,
  );
  assert.equal(custodyHit, undefined, `${filename} must not be kept in custody, found ${JSON.stringify(custodyHit)}`);
});

Then('acceptance-keeps-screen-captures: the second run\'s acceptance record lists no capture', function () {
  const data = requireResult(this);
  assert.equal(data.err1, '', `first Verify error: ${data.err1}`);
  assert.equal(data.err2, '', `second Verify error: ${data.err2}`);
  assert.equal(data.green1, true, 'expected first pass green');
  assert.equal(data.green2, true, 'expected second pass green');
  assert.notEqual(data.tree1, data.tree2, `expected changed tree between runs, both were ${data.tree1}`);
  const extras2 = extraAcceptanceEntries(data.pass2_json.acceptance);
  assert.equal(extras2.length, 0, `expected second run acceptance record to list no capture, got ${JSON.stringify(Object.fromEntries(extras2))}`);
});

Then('acceptance-keeps-screen-captures: the first run\'s record and kept {string} remain unchanged', function (filename) {
  const data = requireResult(this);
  assert.equal(data.pass1_before, data.pass1_after, 'first run serialized record changed after second run');
  const extras1 = extraAcceptanceEntries(data.pass1_json.acceptance);
  assert.ok(extras1.length > 0, 'expected first run acceptance record to still hold its capture field');
  const keptAfter = (data.custody_files_after_run2 || []).find((f) =>
    path.basename(f.path) === filename &&
    f.sha256 === data.expected_sha256 &&
    f.size === data.expected_size &&
    !f.inside_checkout,
  );
  assert.ok(
    keptAfter,
    `expected first run's kept ${filename} to remain intact after second run; custody files: ${JSON.stringify(data.custody_files_after_run2)}`,
  );
});

Then('acceptance-keeps-screen-captures: the acceptance record has no capture field', function () {
  const data = requireResult(this);
  const extras = extraAcceptanceEntries(data.pass_json.acceptance);
  assert.equal(extras.length, 0, `expected no capture field in acceptance record, got extra keys ${JSON.stringify(Object.fromEntries(extras))}`);
});

Then('acceptance-keeps-screen-captures: KOGEN_CAPTURE_DIR is an empty directory next to KOGEN_ACCEPTANCE_REPORT and outside the checkout', function () {
  const data = requireResult(this);
  assert.ok(data.capture_dir && data.capture_dir.trim() !== '', `expected non-empty KOGEN_CAPTURE_DIR, got ${JSON.stringify(data.capture_dir)}`);
  assert.equal(data.was_dir, true, `expected KOGEN_CAPTURE_DIR ${data.capture_dir} to be an existing directory`);
  assert.equal(data.was_empty, true, `expected KOGEN_CAPTURE_DIR ${data.capture_dir} to be empty at start of run`);
  assert.equal(
    data.next_to_report,
    true,
    `expected KOGEN_CAPTURE_DIR (${data.capture_dir}) to sit next to KOGEN_ACCEPTANCE_REPORT (${data.report_path})`,
  );
  assert.equal(
    data.inside_checkout,
    false,
    `KOGEN_CAPTURE_DIR (${data.capture_dir}) must not be inside checkout (${data.checkout_root})`,
  );
  assert.equal(
    data.inside_scratch,
    false,
    `KOGEN_CAPTURE_DIR (${data.capture_dir}) must not be inside scratch checkout (${data.scratch_cwd})`,
  );
});
