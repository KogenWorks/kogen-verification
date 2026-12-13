'use strict';
const { Given, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFile } = require('node:child_process');

const PREFIX = 'mask-complete-quoted-diagnostic-values: ';
const DRIVER = './features/steps/mask-complete-quoted-diagnostic-values__driver';

let built = null;

function run(command, args, input) {
  return new Promise((resolve) => {
    const child = execFile(command, args, { cwd: process.cwd(), maxBuffer: 1 << 24 }, (error, stdout, stderr) => {
      resolve({ error, stdout: String(stdout), stderr: String(stderr) });
    });
    child.stdin.end(input);
  });
}

function driverBinary() {
  if (!built) {
    built = (async () => {
      const binary = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'mask-quoted-')), 'driver');
      const result = await run('go', ['build', '-o', binary, DRIVER], '');
      assert.equal(result.error, null, `go build ${DRIVER}: ${result.stdout}\n${result.stderr}`);
      return binary;
    })();
  }
  return built;
}

Given(PREFIX + 'the diagnostic text', function (text) {
  this.maskInput = text;
  this.maskOutput = undefined;
});

When(PREFIX + 'it is redacted with an empty environment and no home directory', { timeout: -1 }, async function () {
  const binary = await driverBinary();
  const result = await run(binary, [], this.maskInput);
  assert.equal(result.error, null, `${binary}: ${result.stdout}\n${result.stderr}`);
  this.maskOutput = result.stdout;
});

Then(PREFIX + 'the redacted text is exactly:', function (expected) {
  assert.notEqual(this.maskOutput, undefined, 'the text was not redacted');
  assert.equal(this.maskOutput, expected, `redacting ${JSON.stringify(this.maskInput)}`);
});
