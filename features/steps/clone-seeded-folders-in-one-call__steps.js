'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const P = 'clone-seeded: ';
const KEY = 'cloneSeededFoldersInOneCall';
const DRIVER_DIR = './features/steps/clone-seeded-folders-in-one-call__driver';
const FOLDERS = ['build', 'cache'];
const FILES = ['notes.log'];
const run = promisify(execFile);

let driverBuild = null;
function buildDriver() {
  if (!driverBuild) {
    driverBuild = (async () => {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'csf-driver-'));
      const bin = path.join(dir, 'seed');
      await run('go', ['build', '-o', bin, DRIVER_DIR], { cwd: process.cwd() });
      return bin;
    })();
  }
  return driverBuild;
}

function write(root, rel, content, mode = 0o644) {
  const file = path.join(root, rel);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
  fs.chmodSync(file, mode);
  const past = new Date('2020-03-04T05:06:07Z');
  fs.utimesSync(file, past, past);
}

function snapshot(root, rel, into = {}) {
  const full = path.join(root, rel);
  const st = fs.lstatSync(full);
  if (st.isSymbolicLink()) {
    into[rel] = { link: fs.readlinkSync(full) };
  } else if (st.isDirectory()) {
    into[rel] = { folder: st.mode };
    for (const name of fs.readdirSync(full)) snapshot(root, path.join(rel, name), into);
  } else {
    const hash = crypto.createHash('sha256').update(fs.readFileSync(full)).digest('hex');
    into[rel] = { hash, mode: st.mode, mtime: Math.floor(st.mtimeMs / 1000) };
  }
  return into;
}

const snapshotAll = (root, rels) => rels.reduce((into, rel) => snapshot(root, rel, into), {});

async function seed(state, env = {}) {
  const bin = await buildDriver();
  await run(bin, [state.src, state.dst], { env: { ...process.env, ...env } });
}

async function shim(state, name, script) {
  const { stdout } = await run('/bin/sh', ['-c', `command -v ${name}`]);
  const dir = path.join(state.root, 'shims');
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, name), `#!/bin/sh\nreal='${stdout.trim()}'\n${script}\n`, { mode: 0o755 });
  return { PATH: dir + path.delimiter + process.env.PATH };
}

Given(P + 'a Mac checkout with ignored folders and files', async function () {
  if (process.platform !== 'darwin') return 'skipped';
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'csf-')));
  const src = path.join(root, 'checkout');
  const dst = path.join(root, 'fresh');
  const outside = path.join(root, 'outside.txt');
  fs.mkdirSync(src);
  fs.mkdirSync(dst);
  fs.writeFileSync(outside, 'outside\n');
  await run('git', ['init', '-q', src]);
  write(src, '.gitignore', 'build/\ncache/\n*.log\n');
  write(src, 'build/out/app.bin', 'binary\n', 0o755);
  write(src, 'build/out/read only.txt', 'read only\n', 0o444);
  write(src, 'build/kept.txt', 'from the checkout\n');
  write(src, 'cache/own.txt', 'from the checkout\n');
  write(src, 'build/.hidden', 'hidden\n', 0o600);
  fs.mkdirSync(path.join(src, 'build/empty'));
  write(src, 'cache/deep/er/data', 'data\n');
  write(src, 'notes.log', 'notes\n');
  fs.symlinkSync('out/app.bin', path.join(src, 'build/relative'));
  fs.symlinkSync(path.join(src, 'cache/deep/er/data'), path.join(src, 'build/absolute'));
  fs.symlinkSync(outside, path.join(src, 'build/outside'));
  fs.symlinkSync('nowhere', path.join(src, 'build/dangling'));
  this[KEY] = { root, src, dst, before: snapshotAll(src, [...FOLDERS, ...FILES]), had: {} };
});

Given(P + 'the fresh tree already has its own {string} and {string}', function (first, second) {
  const state = this[KEY];
  for (const rel of [first, second]) {
    write(state.dst, rel, 'already here\n');
    state.had[rel] = 'already here\n';
  }
});

Given(P + 'the fresh tree is on another disk', { timeout: 60000 }, async function () {
  const state = this[KEY];
  const image = path.join(state.root, 'disk.dmg');
  const mount = path.join(state.root, 'disk');
  fs.mkdirSync(mount);
  await run('hdiutil', ['create', '-size', '20m', '-fs', 'APFS', '-volname', 'csf', image]);
  await run('hdiutil', ['attach', '-nobrowse', '-mountpoint', mount, image]);
  state.mount = mount;
  state.dst = path.join(mount, 'fresh');
  fs.mkdirSync(state.dst);
  assert.notEqual(fs.statSync(state.dst).dev, fs.statSync(state.src).dev);
});

When(P + 'the fresh tree is seeded', { timeout: 120000 }, async function () {
  await seed(this[KEY]);
});

When(P + 'the fresh tree is seeded while every call of cp is recorded', { timeout: 120000 }, async function () {
  const state = this[KEY];
  state.calls = path.join(state.root, 'cp-calls');
  fs.writeFileSync(state.calls, '');
  await seed(state, await shim(state, 'cp', `echo "$*" >> '${state.calls}'\nexec "$real" "$@"`));
});

When(P + 'the fresh tree is seeded while {string} and {string} disappear after they were listed', { timeout: 120000 }, async function (folder, file) {
  const state = this[KEY];
  const gone = [folder, file].map((rel) => `'${path.join(state.src, rel)}'`).join(' ');
  const script = `"$real" "$@" || exit\ncase " $* " in *" ls-files "*) rm -rf ${gone} ;; esac`;
  await seed(state, await shim(state, 'git', script));
  assert.ok(!fs.existsSync(path.join(state.src, folder)) && !fs.existsSync(path.join(state.src, file)));
});

When(P + 'files in the fresh tree are written, deleted and added, also through links', function () {
  const { dst } = this[KEY];
  fs.writeFileSync(path.join(dst, 'build/absolute'), 'through the link\n');
  fs.writeFileSync(path.join(dst, 'build/relative'), 'through the link\n');
  fs.writeFileSync(path.join(dst, 'build/kept.txt'), 'changed\n');
  fs.writeFileSync(path.join(dst, 'notes.log'), 'changed\n');
  fs.rmSync(path.join(dst, 'build/.hidden'));
  fs.rmSync(path.join(dst, 'cache/deep'), { recursive: true });
  fs.writeFileSync(path.join(dst, 'build/out/added'), 'added\n');
});

Then(P + 'no cp call copied an ignored folder or anything in it', function () {
  const state = this[KEY];
  const calls = fs.readFileSync(state.calls, 'utf8').split('\n');
  const copies = calls.filter((call) => FOLDERS.some((folder) => call.includes(path.join(state.src, folder))));
  assert.deepEqual(copies, []);
});

Then(P + 'the fresh tree holds the ignored paths as they are in the checkout', function () {
  const state = this[KEY];
  const want = structuredClone(state.before);
  want['build/absolute'] = { link: path.join(state.dst, 'cache/deep/er/data') };
  const got = snapshotAll(state.dst, [...FOLDERS, ...FILES]);
  const kept = Object.keys(state.had).map((rel) => rel.split('/')[0]);
  for (const tree of [want, got]) {
    for (const rel of Object.keys(tree)) if (kept.includes(rel.split('/')[0])) delete tree[rel];
  }
  assert.deepEqual(got, want);
});

Then(P + 'the paths the fresh tree already had are not replaced', function () {
  const state = this[KEY];
  for (const [rel, content] of Object.entries(state.had)) {
    assert.equal(fs.readFileSync(path.join(state.dst, rel), 'utf8'), content, rel);
  }
});

Then(P + 'the checkout is unchanged', function () {
  const state = this[KEY];
  assert.deepEqual(snapshotAll(state.src, [...FOLDERS, ...FILES]), state.before);
});

Then(P + 'the fresh tree holds nothing besides the seeded paths', function () {
  assert.deepEqual(fs.readdirSync(this[KEY].dst).sort(), [...FOLDERS, ...FILES].sort());
});

Then(P + 'the fresh tree holds neither {string} nor {string}', function (folder, file) {
  for (const rel of [folder, file]) assert.ok(!fs.existsSync(path.join(this[KEY].dst, rel)), rel);
});

Then(P + 'the fresh tree still holds {string}', function (rel) {
  assert.equal(fs.readFileSync(path.join(this[KEY].dst, rel), 'utf8'), 'binary\n');
});

After({ timeout: 60000 }, async function () {
  const state = this && this[KEY];
  if (!state) return;
  if (state.mount) await run('hdiutil', ['detach', '-force', state.mount]);
  fs.rmSync(state.root, { recursive: true, force: true });
});
