'use strict';
const { Given, When, Then } = require('@cucumber/cucumber');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const assert = require('node:assert/strict');
const observer = require('./unchanged-model-checks-are-not-repeated__observer');

const world = 'unchanged-model-checks-are-not-repeated';

function run(command, args, input) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { cwd: process.cwd() });
    let out = '', err = '';
    child.stdout.on('data', d => { out += d; });
    child.stderr.on('data', d => { err += d; });
    child.on('error', reject);
    child.on('close', code => resolve({ code, out, err }));
    child.stdin.end(input);
  });
}

let built;
function driver() {
  if (!built) built = (async () => {
    const bin = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'model-reuse-driver-')), 'driver');
    const r = await run('go', ['build', '-o', bin, './features/steps/unchanged-model-checks-are-not-repeated__driver']);
    assert.equal(r.code, 0, `the driver does not build: ${r.err}`);
    return bin;
  })();
  return built;
}

Given('unchanged-model-checks-are-not-repeated: a fixture project with two maintained models and a stand-in Quint', function () {
  this[world] = { intentModel: false };
});

Given('unchanged-model-checks-are-not-repeated: the fixture project also has an Intent model', function () {
  this[world].intentModel = true;
});

When('unchanged-model-checks-are-not-repeated: these verification passes run:', { timeout: 110000 }, async function (table) {
  const passes = table.hashes().map(r => ({ build: r.build, pass: Number(r.pass), change: r['change before the pass'] }));
  const r = await run(await driver(), [], JSON.stringify({ intent_model: this[world].intentModel, passes }));
  assert.equal(r.code, 0, `driver failed: ${r.err}`);
  this[world].observed = JSON.parse(r.out);
});

Then('unchanged-model-checks-are-not-repeated: the passes show:', function (table) {
  observer.check(this[world].observed, table.hashes());
});
