'use strict';
// Compares what the driver observed in each pass with the rows of the scenario's Then table.
const assert = require('node:assert/strict');

const modelFile = { intent: 'model.qnt', alpha: 'alpha.qnt', beta: 'beta.qnt' };
const list = text => (text || '').split(',').map(s => s.trim()).filter(Boolean).sort();

// Whether a log event carries the number of an earlier pass in one of its values.
function names(value, pass) {
  if (value === pass) return true;
  if (typeof value === 'string') return value === String(pass) || new RegExp(`\\bpass\\s*#?${pass}\\b`, 'i').test(value);
  if (value && typeof value === 'object') return Object.values(value).some(v => names(v, pass));
  return false;
}

function check(observed, rows) {
  assert.equal(observed.length, rows.length, `passes: got ${observed.length}, want ${rows.length}`);
  rows.forEach((row, i) => {
    const got = observed[i];
    const at = `row ${i + 1}, pass ${row.pass}`;
    assert.equal(got.pass, Number(row.pass), `${at}: pass number`);
    if (row.passed === 'interrupted') {
      assert.match(got.error, /context canceled/, `${at}: the pass was not interrupted`);
    } else {
      assert.equal(got.error, '', `${at}: the pass failed to run`);
      assert.deepEqual([...got.passed].sort(), list(row.passed), `${at}: models reported passed`);
      assert.deepEqual([...got.failed].sort(), list(row.failed), `${at}: models reported failed`);
    }
    assert.deepEqual([...got.starts].sort(), list(row['Quint starts for']), `${at}: models Quint was started for`);
    const from = new Map(list(row['reused from']).map(s => s.split(' ')).map(([model, pass]) => [model, Number(pass)]));
    for (const [model, file] of Object.entries(modelFile)) {
      const events = got.reuse.filter(e => JSON.stringify(e).includes(file));
      if (!from.has(model)) {
        assert.equal(events.length, 0, `${at}: ${model} must not be logged as reused, got ${JSON.stringify(events)}`);
        continue;
      }
      assert.ok(events.length > 0, `${at}: no log event says that the result of ${model} was reused`);
      for (const e of events) {
        assert.ok(names(e, from.get(model)), `${at}: the reuse log of ${model} does not name pass ${from.get(model)}: ${JSON.stringify(e)}`);
      }
    }
  });
}

module.exports = { check };

// Observer controls: `good` must be accepted and `bad`, which names the wrong source pass,
// must be rejected.
if (require.main === module) {
  const row = { pass: '57', 'Quint starts for': 'beta', passed: 'alpha, beta', failed: '', 'reused from': 'alpha 41' };
  const seen = from => [{ pass: 57, starts: ['beta'], passed: ['beta', 'alpha'], failed: [], error: '', reuse: [{ event: 'model_reused', model: 'specs/alpha.qnt', from_pass: from, pass: 57 }] }];
  const sample = { good: seen(41), bad: seen(57) }[process.argv[2]];
  assert.ok(sample, 'name the sample: good or bad');
  try {
    check(sample, [row]);
    console.log('accepted');
  } catch {
    console.log('rejected');
    process.exitCode = 1;
  }
}
