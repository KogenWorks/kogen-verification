'use strict';
const { When, Then } = require('@cucumber/cucumber');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const assert = require('node:assert/strict');

let driverBuild;

function run(command, args, input, timeout) {
  return new Promise((resolve) => {
    const child = spawn(command, args, { stdio: ['pipe', 'pipe', 'pipe'] });
    let stdout = '';
    let stderr = '';
    const timer = setTimeout(() => child.kill('SIGKILL'), timeout);
    child.stdout.on('data', (d) => { stdout += d; });
    child.stderr.on('data', (d) => { stderr += d; });
    child.on('error', (error) => { clearTimeout(timer); resolve({ status: -1, stdout, stderr: stderr + String(error) }); });
    child.on('close', (status) => { clearTimeout(timer); resolve({ status, stdout, stderr }); });
    child.stdin.end(input);
  });
}

function driver() {
  if (!driverBuild) {
    driverBuild = (async () => {
      const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'runner-observer-neg-'));
      process.on('exit', () => fs.rmSync(tmp, { recursive: true, force: true }));
      const binary = path.join(tmp, 'driver');
      const dir = './features/steps/runner-observer-negative-tests__driver';
      const build = await run('go', ['build', '-o', binary, dir], '', 100000);
      assert.equal(build.status, 0, `go build ${dir}: ${build.stdout}\n${build.stderr}`);
      return binary;
    })();
  }
  return driverBuild;
}

function firstNonBlankLine(msg) {
  return msg.split('\n').map((line) => line.trim()).find((line) => line !== '') || '';
}

When('runner-observer-negative-tests: steps fail with these messages:', { timeout: 120000 }, async function (table) {
  const binary = await driver();
  const messages = table.hashes().map((row) => row.message.replace(/\\n/g, '\n'));
  const result = await run(binary, [], JSON.stringify({ messages }), 20000);
  assert.equal(result.status, 0, `driver exit ${result.status}\n${result.stdout}\n${result.stderr}`);
  const parsed = JSON.parse(result.stdout);
  assert.equal(parsed.results.length, messages.length, `expected ${messages.length} results, got ${parsed.results.length}`);
  this.runnerObserverNegativeTestsResults = messages.map((message, i) => ({
    message,
    runnerObserver: parsed.results[i],
  }));
});

Then('runner-observer-negative-tests: every runner-observer result is empty', function () {
  const items = this.runnerObserverNegativeTestsResults || [];
  assert.ok(items.length > 0, 'no messages were evaluated');
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (item.runnerObserver !== '') {
      const header = firstNonBlankLine(item.message);
      const prefix = item.runnerObserver.split(':')[0];
      assert.fail(`message ${i + 1} (${JSON.stringify(header)}): expected empty runner-observer result, got non-empty refusal (${JSON.stringify(prefix)})`);
    }
  }
});

Then('runner-observer-negative-tests: every runner-observer result reports a passing run', function () {
  const items = this.runnerObserverNegativeTestsResults || [];
  assert.ok(items.length > 0, 'no messages were evaluated');
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (!item.runnerObserver.startsWith('the step failed although the test runner reported a passing run: ')) {
      const header = firstNonBlankLine(item.message);
      const prefix = item.runnerObserver.split(':')[0];
      assert.fail(`message ${i + 1} (${JSON.stringify(header)}): expected passing-run refusal, got ${JSON.stringify(prefix)}`);
    }
  }
});

Then('runner-observer-negative-tests: the runner-observer result for message {int} reports {string}', function (index, expectedSubstring) {
  const items = this.runnerObserverNegativeTestsResults || [];
  assert.ok(index >= 1 && index <= items.length, `message index ${index} out of range (1..${items.length})`);
  const item = items[index - 1];
  if (!item.runnerObserver.includes(expectedSubstring)) {
    const header = firstNonBlankLine(item.message);
    const prefix = item.runnerObserver.split(':')[0];
    assert.fail(`message ${index} (${JSON.stringify(header)}): expected runner-observer result to include ${JSON.stringify(expectedSubstring)}, got ${JSON.stringify(prefix)}`);
  }
});
