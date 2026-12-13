'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { spawn } = require('node:child_process');

function run(command, args, input) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { cwd: process.cwd(), env: process.env });
    let stdout = '', stderr = '';
    child.stdout.on('data', d => { stdout += d; });
    child.stderr.on('data', d => { stderr += d; });
    child.on('error', reject);
    child.on('close', code => {
      if (code !== 0) reject(new Error(`${command} ${args.join(' ')} exited ${code}: ${stderr}\n${stdout}`));
      else resolve(stdout);
    });
    child.stdin.end(input);
  });
}

let build, buildDir;
function driver() {
  if (!build) build = (async () => {
    const dir = buildDir = await fs.mkdtemp(path.join(os.tmpdir(), 'step-packet-driver-'));
    const binary = path.join(dir, 'driver');
    await run('go', ['build', '-o', binary, './features/steps/read-complete-step-check-input__driver']);
    return binary;
  })();
  return build;
}

function checkResult(result, expected, delivery) {
  assert.equal(result.error, '', 'RunStepScript must not return an error');
  assert.equal(result.canceled, false, 'RunStepScript must not report a cancellation');
  assert.equal(result.loaded, true, `RunStepScript must return loaded true for a ${delivery} packet; loads: ${JSON.stringify(result.raw.loads)}`);
  const observed = {
    loads: result.raw.loads,
    defs: (result.raw.defs || []).map(d => ({ file: d.file, pattern: d.pattern, used: d.used })),
    steps: result.raw.steps
  };
  assert.deepEqual(observed, expected, `RunStepScript must keep loads, definitions and step matches for a ${delivery} packet`);
  assert.ok(result.shim, 'the packet shim must report what it delivered');
  assert.equal(result.shim.delivery, delivery, 'the packet must be delivered as the scenario states');
  assert.equal(result.shim.resultLines, 1, 'the check must print exactly one line with the result prefix of the packet');
  assert.equal(result.shim.resultPrefixOK, true, 'the packet must carry a result prefix that starts with KOGEN_SELFCHECK_RESULT:');
  assert.equal(result.shim.resultPrefixHidden, true, 'the result prefix must stay out of the command line and the environment');
  if (delivery === 'split') {
    assert.equal(result.shim.splitInsideCharacter, true, 'the split must fall inside a multibyte character');
    assert.equal(result.shim.firstPartConsumed, true, 'the first part must be read before the rest is written');
  }
}

function checkMalformed(result) {
  assert.equal(result.canceled, false, 'a malformed packet is not a cancellation');
  assert.equal(result.loaded, false, 'a malformed packet must not produce a result');
  assert.equal(result.raw.loads.length, 1, 'the malformed packet error must be reported for the step file');
  assert.equal(result.raw.loads[0].file, 'candidate.js');
  assert.match(result.raw.loads[0].error, /\S/, 'the malformed packet error must name what went wrong');
  assert.ok(result.shim, 'the packet shim must report what it delivered');
  assert.equal(result.shim.resultLines, 0, 'a malformed packet must not produce a result line');
}

function checkCanceled(result) {
  assert.equal(result.canceled, true, `the caller cancellation must be returned as the error, got ${JSON.stringify(result.error)}`);
  assert.equal(result.loaded, false, 'a canceled check must not report loaded');
}

if (require.main === module) {
  (async () => {
    const mode = process.argv[2];
    assert.ok(mode === 'good' || mode === 'bad');
    const fixture = JSON.parse(await fs.readFile('.kogen/intents/read-complete-step-check-input/observer-' + mode + '.json', 'utf8'));
    checkResult(fixture.result, fixture.expected, fixture.delivery);
    process.stdout.write('observer accepted\n');
  })().catch(() => { process.stdout.write('observer rejected\n'); process.exitCode = 1; });
} else {
  const { Given, Then, AfterAll } = require('@cucumber/cucumber');
  Given('read-complete-step-check-input: a step file with source', { timeout: -1 }, function (source) {
    this.packetSource = source;
  });
  Given('read-complete-step-check-input: the step texts', { timeout: -1 }, function (texts) {
    this.packetTexts = JSON.parse(texts);
  });
  Given('read-complete-step-check-input: the packet is delivered {word}', { timeout: -1 }, function (delivery) {
    this.packetDelivery = delivery;
  });
  Given('read-complete-step-check-input: the packet is never completed', { timeout: -1 }, function () {
    this.packetDelivery = 'held';
  });
  AfterAll({ timeout: -1 }, async function () {
    if (build) {
      await build.catch(() => {});
      await fs.rm(buildDir, { recursive: true, force: true });
    }
  });
  async function observe(world) {
    const output = await run(await driver(), [], JSON.stringify({ source: world.packetSource, texts: world.packetTexts, delivery: world.packetDelivery }));
    return JSON.parse(output);
  }
  Then('read-complete-step-check-input: RunStepScript returns loaded true and one result', { timeout: -1 }, async function (expected) {
    checkResult(await observe(this), JSON.parse(expected), this.packetDelivery);
  });
  Then('read-complete-step-check-input: RunStepScript returns loaded false with a load error for the step file', { timeout: -1 }, async function () {
    checkMalformed(await observe(this));
  });
  Then('read-complete-step-check-input: RunStepScript returns the cancellation of the caller', { timeout: -1 }, async function () {
    checkCanceled(await observe(this));
  });
}
