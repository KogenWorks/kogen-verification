const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const fsSync = require('node:fs');
const path = require('node:path');
const { execFile } = require('node:child_process');
const { promisify } = require('node:util');
const { Given, Then } = require('@cucumber/cucumber');

const execFileAsync = promisify(execFile);
const WORLD_KEY = 'living-spec-checked-by-every-build';

const EXPECTED_FEATURES = [
  'spec/features/passes-and-scheduling.feature',
  'spec/features/accounting-and-diagnostics.feature',
  'spec/features/readiness-probes-and-prereqs.feature',
];

const EXPECTED_PROSE = [
  'passes-and-scheduling.md',
  'accounting-and-diagnostics.md',
  'readiness-probes-and-prereqs.md',
];

async function runCommand(cmd, args, cwd) {
  try {
    const { stdout, stderr } = await execFileAsync(cmd, args, {
      cwd,
      encoding: 'utf8',
      maxBuffer: 10 * 1024 * 1024,
    });
    return { code: 0, stdout: stdout || '', stderr: stderr || '' };
  } catch (err) {
    return {
      code: typeof err.code === 'number' ? err.code : 1,
      stdout: err.stdout || '',
      stderr: err.stderr || err.message || '',
    };
  }
}

Given('living-spec-checked-by-every-build: the repository checkout is ready', async function () {
  const cwd = process.cwd();
  await fs.access(path.join(cwd, '.kogen', 'project.yaml'), fsSync.constants.R_OK);
  await fs.access(path.join(cwd, 'go.mod'), fsSync.constants.R_OK);
  this[WORLD_KEY] = { cwd };
});

Then(
  'living-spec-checked-by-every-build: the living spec script {string} is executable, the three feature files hold {int} scenarios, and running it succeeds',
  async function (scriptRel, expectedCount) {
    const cwd = (this[WORLD_KEY] && this[WORLD_KEY].cwd) || process.cwd();
    const scriptPath = path.join(cwd, scriptRel);

    await fs.access(scriptPath, fsSync.constants.X_OK);

    const featuresDir = path.join(cwd, 'spec', 'features');
    const dirEntries = await fs.readdir(featuresDir);
    const featureFiles = dirEntries.filter((name) => name.endsWith('.feature')).sort();

    let totalScenarios = 0;
    for (const rel of EXPECTED_FEATURES) {
      const fullPath = path.join(cwd, rel);
      const body = await fs.readFile(fullPath, 'utf8');
      const matches = body.match(/^  Scenario:/gm) || [];
      assert.equal(
        matches.length,
        7,
        `expected 7 scenarios in ${rel}, got ${matches.length}`,
      );
      totalScenarios += matches.length;
    }

    let allFeatureScenarios = 0;
    for (const name of featureFiles) {
      const body = await fs.readFile(path.join(featuresDir, name), 'utf8');
      allFeatureScenarios += (body.match(/^  Scenario:/gm) || []).length;
    }
    assert.equal(
      allFeatureScenarios,
      expectedCount,
      `expected ${expectedCount} total scenarios across spec/features/*.feature, got ${allFeatureScenarios}`,
    );
    assert.equal(
      totalScenarios,
      expectedCount,
      `expected ${expectedCount} scenarios across the three required feature files, got ${totalScenarios}`,
    );

    const res = await runCommand('sh', [scriptRel], cwd);
    assert.equal(
      res.code,
      0,
      `expected "sh ${scriptRel}" to exit 0, got ${res.code}\nstdout:\n${res.stdout}\nstderr:\n${res.stderr}`,
    );
    const combined = `${res.stdout}\n${res.stderr}`;
    assert.ok(
      !combined.includes('[no test files]') && !combined.includes('NO TESTS RAN'),
      `expected "sh ${scriptRel}" to run real tests, got:\n${combined}`,
    );
  },
);

Then(
  'living-spec-checked-by-every-build: {string} documents why no separate Quint model is run',
  async function (readmeRel) {
    const cwd = (this[WORLD_KEY] && this[WORLD_KEY].cwd) || process.cwd();
    const body = await fs.readFile(path.join(cwd, readmeRel), 'utf8');
    assert.ok(body.includes('Quint'), `expected ${readmeRel} to mention Quint`);
    assert.ok(
      body.includes('kogen-verification'),
      `expected ${readmeRel} to mention kogen-verification`,
    );
    assert.ok(
      body.includes('sh spec/check.sh'),
      `expected ${readmeRel} to mention sh spec/check.sh`,
    );
  },
);

Then(
  'living-spec-checked-by-every-build: the three prose topic files exist under {string}',
  async function (proseDirRel) {
    const cwd = (this[WORLD_KEY] && this[WORLD_KEY].cwd) || process.cwd();
    for (const filename of EXPECTED_PROSE) {
      const fullPath = path.join(cwd, proseDirRel, filename);
      const stat = await fs.stat(fullPath);
      assert.ok(stat.isFile(), `expected ${fullPath} to be a regular file`);
      assert.ok(stat.size > 0, `expected ${fullPath} to be non-empty`);
    }
  },
);

Then(
  'living-spec-checked-by-every-build: {string} exists, is gofmt-formatted, and passes go vet',
  async function (testFileRel) {
    const cwd = (this[WORLD_KEY] && this[WORLD_KEY].cwd) || process.cwd();
    const stat = await fs.stat(path.join(cwd, testFileRel));
    assert.ok(stat.isFile(), `expected ${testFileRel} to be a regular file`);

    const fmtRes = await runCommand('gofmt', ['-l', testFileRel], cwd);
    assert.equal(
      fmtRes.code,
      0,
      `gofmt -l ${testFileRel} failed with ${fmtRes.code}: ${fmtRes.stderr}`,
    );
    assert.equal(
      fmtRes.stdout.trim(),
      '',
      `expected ${testFileRel} to be gofmt-formatted, unformatted: ${fmtRes.stdout.trim()}`,
    );

    const vetRes = await runCommand('go', ['vet', './spec'], cwd);
    assert.equal(
      vetRes.code,
      0,
      `expected "go vet ./spec" to exit 0, got ${vetRes.code}\nstdout:\n${vetRes.stdout}\nstderr:\n${vetRes.stderr}`,
    );
  },
);

Then(
  'living-spec-checked-by-every-build: {string} registers the {string} check running {string}',
  async function (configRel, checkName, checkRun) {
    const cwd = (this[WORLD_KEY] && this[WORLD_KEY].cwd) || process.cwd();
    const content = await fs.readFile(path.join(cwd, configRel), 'utf8');
    const lines = content.split('\n');
    const goTestRunIdx = lines.findIndex(
      (line) => line === "      run: 'GOFLAGS=-trimpath go test ./...'",
    );
    assert.ok(
      goTestRunIdx !== -1,
      `expected ${configRel} to retain go-test run line`,
    );
    assert.equal(
      lines[goTestRunIdx + 1],
      `    - name: ${checkName}`,
      `expected "- name: ${checkName}" directly after go-test run line, got ${JSON.stringify(lines[goTestRunIdx + 1])}`,
    );
    assert.equal(
      lines[goTestRunIdx + 2],
      `      run: '${checkRun}'`,
      `expected "run: '${checkRun}'" directly after "- name: ${checkName}", got ${JSON.stringify(lines[goTestRunIdx + 2])}`,
    );
  },
);
