'use strict';
const { Given, When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFile } = require('node:child_process');

const PREFIX = 'redaction-leaves-short-values-alone: ';
const DRIVER = './features/steps/redaction-leaves-short-values-alone__driver';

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
      const binary = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'short-values-')), 'driver');
      const result = await run('go', ['build', '-o', binary, DRIVER], '');
      assert.equal(result.error, null, `go build ${DRIVER}: ${result.stdout}\n${result.stderr}`);
      return binary;
    })();
  }
  return built;
}

function stateOf(world) {
  world.redactionLeavesShortValuesAlone ??= { env: [], login: null };
  return world.redactionLeavesShortValuesAlone;
}

Given(PREFIX + 'the environment entry {string}', function (entry) {
  stateOf(this).env.push(entry);
});

Given(PREFIX + 'no home directory', function () {
  stateOf(this).login = null;
});

Given(PREFIX + 'a saved login file holding auth_mode {string} and api_key {string}', function (authMode, apiKey) {
  stateOf(this).login = { auth_mode: authMode, api_key: apiKey };
});

When(PREFIX + 'redacting {string}', { timeout: -1 }, async function (text) {
  const state = stateOf(this);
  const binary = await driverBinary();
  let home = '';
  try {
    if (state.login) {
      home = fs.mkdtempSync(path.join(os.tmpdir(), 'short-values-home-'));
      const credentials = path.join(home, '.kogen', 'credentials');
      fs.mkdirSync(credentials, { recursive: true });
      fs.writeFileSync(path.join(credentials, 'login.json'), JSON.stringify(state.login), { mode: 0o600 });
    }
    const result = await run(binary, [], JSON.stringify({ env: state.env, home, text }));
    assert.equal(result.error, null, `${binary}: ${result.stdout}\n${result.stderr}`);
    state.input = text;
    state.output = result.stdout;
  } finally {
    if (home) fs.rmSync(home, { recursive: true, force: true });
  }
});

Then(PREFIX + 'the result is {string}', function (expected) {
  const state = stateOf(this);
  assert.equal(state.output, expected, `redacting ${JSON.stringify(state.input)}`);
});
