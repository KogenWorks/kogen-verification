const { When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');

const execFileAsync = promisify(execFile);
const WORLD_KEY = 'verify-refuse-committed-intents';
const DRIVER_PKG = './features/steps/verify-refuse-committed-intents__driver';

let driverPromise;
let driverDir;

function ensureDriver() {
  if (!driverPromise) {
    driverDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-vri-bin-'));
    process.on('exit', () => {
      try {
        fs.rmSync(driverDir, { recursive: true, force: true });
      } catch {}
    });
    const bin = path.join(driverDir, 'driver');
    driverPromise = execFileAsync('go', ['build', '-o', bin, DRIVER_PKG]).then(() => bin);
  }
  return driverPromise;
}

When('verify-refuse-committed-intents: I run Verify on mode {string}', async function (mode) {
  const bin = await ensureDriver();
  const { stdout } = await execFileAsync(bin, [mode]);
  this[WORLD_KEY] = JSON.parse(stdout);
});

Then('verify-refuse-committed-intents: Verify fails and reports {string}', function (expectedPath) {
  const result = this[WORLD_KEY];
  assert.ok(result, 'expected Verify result from prior step');
  assert.equal(result.green, false, `expected Verify to fail for ${expectedPath}, got green=true`);
  assert.ok(
    typeof result.output === 'string' && result.output.includes(expectedPath),
    `expected Verify failure output to name ${expectedPath}, got: ${JSON.stringify(result.output)}`
  );
});

Then('verify-refuse-committed-intents: Verify passes', function () {
  const result = this[WORLD_KEY];
  assert.ok(result, 'expected Verify result from prior step');
  assert.equal(
    result.green,
    true,
    `expected Verify to pass, got failing=${JSON.stringify(result.failing)} output=${JSON.stringify(result.output)}`
  );
});
