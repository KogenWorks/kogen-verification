const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { execFile } = require('node:child_process');
const { Given, When, Then } = require('@cucumber/cucumber');

const P = 'repair-main-4159bfa4: ';
const KEY = 'repair-main-4159bfa4';

Given(P + 'these tests of the verify package', function (table) {
  const names = table.raw().flat();
  const source = fs
    .readdirSync('verify')
    .filter((file) => file.endsWith('_test.go'))
    .map((file) => fs.readFileSync(path.join('verify', file), 'utf8'))
    .join('\n');
  for (const name of names) assert.ok(source.includes(`func ${name}(`), `got no test ${name}, want it in verify`);
  this[KEY] = { names };
});

When(P + 'they run with trimmed paths', { timeout: 115000 }, async function () {
  const state = this[KEY];
  const args = ['test', '-json', '-count=1', '-run', `^(${state.names.join('|')})$`, './verify'];
  const env = { ...process.env, GOFLAGS: '-trimpath' };
  const { error, stdout, stderr } = await new Promise((resolve) => {
    execFile('go', args, { env, maxBuffer: 64 * 1024 * 1024, timeout: 110000 }, (error, stdout, stderr) =>
      resolve({ error, stdout, stderr }),
    );
  });
  state.command = `go ${args.join(' ')}`;
  state.exit = error ? error.code ?? error.signal : 0;
  state.stderr = stderr;
  state.events = stdout
    .split('\n')
    .filter((line) => line.startsWith('{'))
    .map((line) => JSON.parse(line));
});

function missing(state, action) {
  const seen = new Set(state.events.filter((event) => event.Action === action).map((event) => event.Test));
  return state.names.filter((name) => !seen.has(name));
}

Then(P + 'each of them passes', function () {
  const state = this[KEY];
  const context = `${state.command} exited ${state.exit}\n${state.stderr.slice(-2000)}`;
  assert.deepEqual(missing(state, 'pass'), [], `got these tests not passing, want all to pass: ${context}`);
  assert.equal(state.exit, 0, context);
});

Then(P + 'each of them runs beside the others', function () {
  const state = this[KEY];
  assert.deepEqual(missing(state, 'pause'), [], `got these tests run one at a time by ${state.command}, want each in parallel`);
});
