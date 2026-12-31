const { When, Then } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');

const execFileAsync = promisify(execFile);
const SLUG = 'kogen-verification-scope-committed-intents';

let driverPromise;

function ensureDriver() {
  if (!driverPromise) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-scope-intents-'));
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
    const bin = path.join(dir, 'driver');
    driverPromise = execFileAsync('go', ['build', '-o', bin, `./features/steps/${SLUG}__driver`]).then(() => bin);
  }
  return driverPromise;
}

When(`${SLUG}: I run Verify on {string}`, { timeout: 180000 }, async function (checkout) {
  const { stdout } = await execFileAsync(await ensureDriver(), [checkout]);
  this[SLUG] = JSON.parse(stdout);
});

Then(`${SLUG}: Verify refuses exactly {string}`, function (refused) {
  const { green, failing, output } = this[SLUG];
  assert.equal(green, false, `Verify passed, want ${refused} refused`);
  assert.deepEqual(failing, ['committed-intents']);
  assert.deepEqual(output.split('\n').map((line) => line.split(':')[0]), [refused]);
});

Then(`${SLUG}: Verify passes`, function () {
  const { green, failing, output } = this[SLUG];
  assert.equal(green, true, `Verify failed: failing=${JSON.stringify(failing)} output=${output}`);
});
