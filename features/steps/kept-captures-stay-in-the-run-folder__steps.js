'use strict';

const { AfterAll, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const driverTest = 'TestKeptCapturesStayInTheRunFolderDriver';
const driverSource = 'features/steps/kept-captures-stay-in-the-run-folder__driver/testdata/driver.go';

let workDir;
let built;
let runs = 0;

function run(command, args, options, timeoutMs) {
  return new Promise((resolve) => {
    const child = spawn(command, args, { ...options, stdio: ['ignore', 'pipe', 'pipe'] });
    let output = '';
    const timer = setTimeout(() => {
      output += `\nstopped after ${timeoutMs} ms`;
      child.kill('SIGKILL');
    }, timeoutMs);
    child.stdout.on('data', (d) => { output += d; });
    child.stderr.on('data', (d) => { output += d; });
    child.on('error', (err) => { output += String(err); });
    child.on('close', (status) => {
      clearTimeout(timer);
      resolve({ status, output });
    });
  });
}

// The driver joins package verify through a build overlay, so nothing is written to the checkout.
function build() {
  built ??= (async () => {
    workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kcs-'));
    const root = process.cwd();
    const overlay = path.join(workDir, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({
      Replace: { [path.join(root, 'verify/kept_captures_run_folder_driver_test.go')]: path.join(root, driverSource) },
    }));
    const bin = path.join(workDir, 'verify.test');
    const r = await run('go', ['test', '-c', '-trimpath', '-overlay', overlay, '-o', bin, './verify'], { cwd: root }, 100000);
    assert.equal(r.status, 0, `building ${driverTest} in ./verify failed:\n${r.output}`);
    return bin;
  })();
  return built;
}

async function drive(mode, file, runDir) {
  const bin = await build();
  const result = path.join(workDir, `result-${++runs}.json`);
  const r = await run(bin, ['-test.run', `^${driverTest}$`, '-test.count=1'], {
    cwd: path.join(process.cwd(), 'verify'),
    env: { ...process.env, KCS_MODE: mode, KCS_FILE: file, KCS_RUN_DIR: runDir, KCS_RESULT: result },
  }, 60000);
  assert.ok(fs.existsSync(result), `${driverTest} in ./verify wrote no result (exit ${r.status}):\n${r.output}`);
  return JSON.parse(fs.readFileSync(result, 'utf8'));
}

function onlyKept(pass, file) {
  assert.deepEqual(pass.kept.map((k) => k.name), [file], `kept captures: got ${JSON.stringify(pass.kept)}, want only ${file}`);
  return pass.kept[0];
}

AfterAll(function () {
  if (workDir) fs.rmSync(workDir, { recursive: true, force: true });
});

const slow = { timeout: 120000 };

When('kept-captures-stay-in-the-run-folder: Verify runs with the run folder {string} inside the checkout and an acceptance command that writes {string} into KOGEN_CAPTURE_DIR', slow, async function (runDir, file) {
  this.keptCapturesStayInTheRunFolder = await drive('one_pass', file, runDir);
});

When('kept-captures-stay-in-the-run-folder: Verify runs with the run folder {string} inside the checkout and an acceptance command that writes {string} into KOGEN_CAPTURE_DIR and then runs into the acceptance time limit', slow, async function (runDir, file) {
  this.keptCapturesStayInTheRunFolder = await drive('time_limit', file, runDir);
});

When('kept-captures-stay-in-the-run-folder: Verify runs twice on two different trees with the run folder {string} inside the checkout and an acceptance command that writes a different {string} each time', slow, async function (runDir, file) {
  this.keptCapturesStayInTheRunFolder = await drive('two_trees', file, runDir);
});

When('kept-captures-stay-in-the-run-folder: Verify runs without a run folder and an acceptance command that writes {string} into KOGEN_CAPTURE_DIR', slow, async function (file) {
  this.keptCapturesStayInTheRunFolder = await drive('no_run_folder', file, '');
});

Then('kept-captures-stay-in-the-run-folder: the pass is green', function () {
  const [pass] = this.keptCapturesStayInTheRunFolder.passes;
  assert.equal(pass.green, true, `pass: got ${JSON.stringify(pass)}, want green`);
});

Then('kept-captures-stay-in-the-run-folder: the acceptance run timed out', function () {
  const [pass] = this.keptCapturesStayInTheRunFolder.passes;
  assert.match(pass.problems.join('\n'), /^acceptance timed out after /, `problems: got ${JSON.stringify(pass.problems)}, want an acceptance time-out`);
});

Then('kept-captures-stay-in-the-run-folder: the recorded path of {string} is inside the run folder and the file there has the bytes the command wrote', function (file) {
  const data = this.keptCapturesStayInTheRunFolder;
  const kept = onlyKept(data.passes[0], file);
  assert.equal(kept.in_run_folder, true, `recorded path: got ${kept.path}, want a path inside ${data.run_folder}`);
  assert.equal(kept.bytes_as_wrote, true, `file at ${kept.path}: got ${kept.exists ? 'other bytes' : 'no file'}, want the bytes the command wrote`);
});

Then('kept-captures-stay-in-the-run-folder: KOGEN_CAPTURE_DIR was an empty folder outside the checkout and the scratch copy and is gone after the run', function () {
  const [pass] = this.keptCapturesStayInTheRunFolder.passes;
  const got = {
    empty: pass.capture_dir_empty,
    inCheckout: pass.capture_in_checkout,
    inScratch: pass.capture_in_scratch,
    removed: pass.capture_dir_removed,
  };
  const want = { empty: true, inCheckout: false, inScratch: false, removed: true };
  assert.deepEqual(got, want, `KOGEN_CAPTURE_DIR ${pass.capture_dir}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
});

Then('kept-captures-stay-in-the-run-folder: the system temp folder holds no entry whose name starts with {string}', function (start) {
  const { temp_entries: entries } = this.keptCapturesStayInTheRunFolder;
  assert.deepEqual(entries.filter((name) => name.startsWith(start)), [], `system temp folder entries: got ${JSON.stringify(entries)}, want none starting with ${start}`);
});

Then('kept-captures-stay-in-the-run-folder: the recorded file of {string} is gone and no copy of it is left in the system temp folder', function (file) {
  const data = this.keptCapturesStayInTheRunFolder;
  const kept = onlyKept(data.passes[0], file);
  assert.equal(kept.exists, false, `file at ${kept.path}: got a file, want it removed with the temporary report folder`);
  const copies = data.temp_files.filter((p) => path.basename(p) === file);
  assert.deepEqual(copies, [], `copies of ${file} in the system temp folder: got ${JSON.stringify(copies)}, want none`);
});

Then('kept-captures-stay-in-the-run-folder: each record names its own {string} inside the run folder with the bytes of its own pass and its own tree', function (file) {
  const data = this.keptCapturesStayInTheRunFolder;
  assert.equal(data.passes.length, 2, `passes: got ${data.passes.length}, want 2`);
  const kept = data.passes.map((pass) => onlyKept(pass, file));
  kept.forEach((k, i) => {
    const n = i + 1;
    assert.equal(k.in_run_folder, true, `pass ${n} recorded path: got ${k.path}, want a path inside ${data.run_folder}`);
    assert.equal(k.bytes_as_wrote, true, `pass ${n} file at ${k.path}: got ${k.exists ? 'other bytes' : 'no file'}, want the bytes pass ${n} wrote`);
    assert.equal(k.tree, data.passes[i].candidate_tree, `pass ${n} recorded tree: got ${k.tree}, want ${data.passes[i].candidate_tree}`);
  });
  assert.notEqual(kept[0].path, kept[1].path, `recorded paths: got ${kept[0].path} twice, want two files`);
  assert.notEqual(kept[0].tree, kept[1].tree, `recorded trees: got ${kept[0].tree} twice, want two trees`);
});
