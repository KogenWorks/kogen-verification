'use strict';
const { Then } = require('@cucumber/cucumber');
const { spawn } = require('node:child_process');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');

// The failure message carries only the probe's output, never the command: its run flag
// would be read as a test this scenario requires.
const slug = 'named-test-gate-run-prefix';

function goTest(args) {
  return new Promise((resolve, reject) => {
    const child = spawn('go', args);
    let output = '';
    child.stdout.on('data', d => { output += d; });
    child.stderr.on('data', d => { output += d; });
    child.on('error', reject);
    child.on('close', () => resolve(output));
  });
}

Then(slug + ': the selector probe passes in package verify', { timeout: 115000 }, async function () {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), slug + '-'));
  try {
    const probe = path.join(dir, 'probe_test.go');
    const overlay = path.join(dir, 'overlay.json');
    await fs.copyFile(path.resolve('features/steps/' + slug + '__driver/probe_test.go.txt'), probe);
    await fs.writeFile(overlay, JSON.stringify({ Replace: { [path.resolve('verify/named_selector_probe_test.go')]: probe } }));
    const output = await goTest(['test', '-v', '-count=1', '-overlay=' + overlay, '-run', '^TestNamedSelectorProbe$', './verify']);
    if (!/^--- PASS: TestNamedSelectorProbe /m.test(output)) {
      throw new Error('TestNamedSelectorProbe in ./verify has no --- PASS line:\n' + output);
    }
  } finally {
    await fs.rm(dir, { recursive: true, force: true });
  }
});
