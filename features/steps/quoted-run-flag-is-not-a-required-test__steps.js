'use strict';
const { Then } = require('@cucumber/cucumber');
const { spawn } = require('node:child_process');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { isDeepStrictEqual } = require('node:util');

// The failure messages of these steps never repeat the analysed message or the whole
// feedback block: their run flags would be read as tests these scenarios require.
const slug = 'quoted-run-flag-is-not-a-required-test';
const timeout = { timeout: 115000 };
let binary;

function run(command, args, env = process.env) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { env });
    let output = '';
    child.stdout.on('data', d => { output += d; });
    child.stderr.on('data', d => { output += d; });
    child.on('error', reject);
    child.on('close', code => code === 0 ? resolve(output) : reject(new Error(command + ' exited ' + code + ':\n' + output)));
  });
}

function built() {
  if (!binary) binary = (async () => {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'quoted-run-flag-'));
    const overlay = path.join(dir, 'overlay.json');
    const source = path.resolve('features/steps/' + slug + '__driver/probe_test.go');
    await fs.writeFile(overlay, JSON.stringify({ Replace: { [path.resolve('verify/quoted_run_flag_probe_test.go')]: source } }));
    const bin = path.join(dir, 'probe');
    await run('go', ['test', '-tags=quotedrunflagprobe', '-overlay', overlay, '-c', '-o', bin, './verify']);
    return bin;
  })();
  return binary;
}

async function analyse(message, names) {
  const output = await run(await built(), ['-test.run=^TestQuotedRunFlagProbe$'],
    { ...process.env, QUOTED_RUN_FLAG_INPUT: JSON.stringify({ message, names }) });
  const prefix = 'QUOTED_RUN_FLAG_RESULT=';
  const line = output.split('\n').find(l => l.startsWith(prefix));
  if (!line) throw new Error('TestQuotedRunFlagProbe in ./verify produced no result:\n' + output);
  return JSON.parse(line.slice(prefix.length));
}

function testLines(block) {
  return block.split('\nacceptance ran them in: ')[0];
}

function nothing(result) {
  if (!isDeepStrictEqual(result, { block: '', unwritten: null })) {
    throw new Error('got unwritten ' + JSON.stringify(result.unwritten) + ' and feedback lines ' +
      JSON.stringify(testLines(result.block)) + '; want no feedback block and no unwritten test');
  }
}

function only(result, want) {
  const lines = "\nrequired tests that did not run (from the step's arguments and the acceptance output):\n  " + want;
  if (!isDeepStrictEqual(result.unwritten, [want]) || testLines(result.block) !== lines) {
    throw new Error('got unwritten ' + JSON.stringify(result.unwritten) + ' and feedback lines ' +
      JSON.stringify(testLines(result.block)) + '; want only ' + JSON.stringify(want));
  }
}

Then(slug + ': a failed step with this message has no feedback block and no unwritten test', timeout, async function (message) {
  nothing(await analyse(message, []));
});

Then(slug + ': a failed step with this message reports only the unwritten test {string}', timeout, async function (want, message) {
  only(await analyse(message, []), want);
});

Then(slug + ': a failed step that names TestWanted with this message has no feedback block and no unwritten test', timeout, async function (message) {
  nothing(await analyse(message, ['TestWanted']));
});

Then(slug + ': a failed step that names TestWanted with this message reports only the unwritten test {string}', timeout, async function (want, message) {
  only(await analyse(message, ['TestWanted']), want);
});
