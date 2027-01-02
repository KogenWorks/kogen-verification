const assert = require('node:assert');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const key = 'repair-main-7c088da7';
const command = 'GOFLAGS=-trimpath go test -count=1 -v ./prereq';

Given('repair-main-7c088da7: a temporary directory inside a Go module that has Cucumber installed', function () {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'repair-'));
  this[key] = { dir };
  fs.writeFileSync(path.join(dir, 'go.mod'), 'module enclosing\n');
  const bin = path.join(dir, 'testdata', 'tools', 'cucumber', 'node_modules', '@cucumber', 'cucumber', 'bin');
  fs.mkdirSync(bin, { recursive: true });
  fs.writeFileSync(path.join(bin, 'cucumber.js'), '');
});

When('repair-main-7c088da7: the prerequisite tests run with that temporary directory', { timeout: 110000 }, async function () {
  const state = this[key];
  const env = { ...process.env, TMPDIR: state.dir, GOFLAGS: '-trimpath' };
  state.output = await new Promise((resolve) => {
    execFile('go', ['test', '-count=1', '-v', './prereq'], { env, timeout: 100000, maxBuffer: 1 << 24 }, (error, stdout, stderr) => {
      resolve(`${stdout}${stderr}${error ? `\n${error.message}` : ''}`);
    });
  });
});

Then('repair-main-7c088da7: the test {string} passes', function (name) {
  const { output } = this[key];
  assert.ok(
    output.split('\n').some((line) => line.startsWith(`--- PASS: ${name} `)),
    `got no passing run of ${name}, want one from ${command}; output:\n${output}`,
  );
});

Then('repair-main-7c088da7: the prerequisite package passes', function () {
  const { output } = this[key];
  assert.match(
    output,
    /^ok\s+github\.com\/KogenAI\/kogen-verification\/prereq\s/m,
    `got a failing package, want ok including TestCucumberReportsMissingModuleRoot from ${command}; output:\n${output}`,
  );
});

After(function () {
  if (this[key]) fs.rmSync(this[key].dir, { recursive: true, force: true });
});
