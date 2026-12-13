'use strict';
const { When, Then } = require('@cucumber/cucumber');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const assert = require('node:assert/strict');

let driverBuild;

function run(command, args, input) {
  return new Promise((resolve) => {
    const child = spawn(command, args, { stdio: ['pipe', 'pipe', 'pipe'] });
    let stdout = '';
    let stderr = '';
    child.stdout.on('data', (d) => { stdout += d; });
    child.stderr.on('data', (d) => { stderr += d; });
    child.on('error', (error) => { resolve({ status: -1, stdout, stderr: stderr + String(error) }); });
    child.on('close', (status) => { resolve({ status, stdout, stderr }); });
    child.stdin.end(input);
  });
}

function driver() {
  if (!driverBuild) {
    driverBuild = (async () => {
      const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'disk-quota-envfailure-'));
      process.on('exit', () => fs.rmSync(tmp, { recursive: true, force: true }));
      const binary = path.join(tmp, 'driver');
      const build = await run('go', ['build', '-o', binary, './features/steps/classify-disk-quota-as-host-failure__driver'], '');
      assert.equal(build.status, 0, `go build ./features/steps/classify-disk-quota-as-host-failure__driver: ${build.stdout}\n${build.stderr}`);
      return binary;
    })();
  }
  return driverBuild;
}

When('classify-disk-quota-as-host-failure: EnvFailure receives status {int} and output {string}', { timeout: -1 }, async function (status, output) {
  const binary = await driver();
  const text = output.replace(/\\n/g, '\n').replace(/\\t/g, '\t').replace(/\\r/g, '\r');
  const result = await run(binary, [], JSON.stringify({ status, output: text }));
  assert.equal(result.status, 0, `EnvFailure driver exit ${result.status}\n${result.stdout}\n${result.stderr}`);
  this.diskQuotaResult = JSON.parse(result.stdout);
});

Then('classify-disk-quota-as-host-failure: its environment failure is {word} with line {string}', function (matched, line) {
  assert.deepEqual(this.diskQuotaResult, { line, matched: matched === 'true' });
});
