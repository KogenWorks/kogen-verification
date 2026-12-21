'use strict';

// Steps of acceptance-scenarios-report-time. Nothing runs when this file is loaded.
// The first driver step builds the verify test binary once per run with the Go driver at the
// end of this file overlaid as verify/scenario_time_acceptance_test.go; each scenario runs that
// binary for one case and writes the logged events and Pass JSON to a report file.
//
// Run directly (`node <this file> good|bad`), the file checks its observer against known-good
// and known-bad reports.

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'acceptance-scenarios-report-time: ';
const TEST = 'TestAcceptanceScenarioTimeDriver';

const observe = {
  scenariosMS(report, expected) {
    const results = report.events.filter((e) => e.event === 'command_result' && e.name === 'acceptance');
    assert.equal(results.length, 1, `case ${report.case}: expected 1 acceptance command_result, got ${results.length}`);
    const ev = results[0];
    assert.ok(Object.hasOwn(ev, 'scenarios_ms'), `case ${report.case}: acceptance command_result lacks scenarios_ms: ${JSON.stringify(ev)}`);
    assert.ok(Array.isArray(ev.scenarios_ms), `case ${report.case}: scenarios_ms is not an array: ${JSON.stringify(ev.scenarios_ms)}`);
    for (const entry of ev.scenarios_ms) {
      assert.ok(entry && typeof entry === 'object', `case ${report.case}: invalid scenarios_ms entry: ${JSON.stringify(entry)}`);
      assert.ok(entry.ms === null || (Number.isInteger(entry.ms) && entry.ms >= 0),
        `case ${report.case}: entry ${entry.name} ms must be nonnegative integer or null, got ${JSON.stringify(entry.ms)}`);
    }
    assert.deepEqual(ev.scenarios_ms, expected, `case ${report.case}: acceptance scenarios_ms mismatch`);
  },
  passUnchanged(report) {
    for (const key of ['scenarios_ms', 'limit_ms', 'item_wall_ms']) {
      assert.ok(!report.pass.includes(key), `case ${report.case}: Pass JSON must not contain ${key}: ${report.pass}`);
    }
  },
  timeoutAborted(report, cause, limitMS, minItemWallMS) {
    const aborted = report.events.filter((e) => e.event === 'pass_aborted');
    const passes = report.events.filter((e) => e.event === 'pass');
    assert.equal(aborted.length, 1, `case ${report.case}: expected 1 pass_aborted, got ${aborted.length}`);
    assert.equal(passes.length, 0, `case ${report.case}: expected 0 pass events, got ${passes.length}`);
    const ev = aborted[0];
    assert.equal(report.events[report.events.length - 1], ev, `case ${report.case}: pass_aborted must be the last event`);
    assert.equal(ev.cause, cause, `case ${report.case}: pass_aborted cause`);
    assert.ok(Object.hasOwn(ev, 'limit_ms') && Number.isInteger(ev.limit_ms), `case ${report.case}: pass_aborted lacks integer limit_ms: ${JSON.stringify(ev)}`);
    assert.equal(ev.limit_ms, limitMS, `case ${report.case}: pass_aborted limit_ms`);
    assert.ok(Object.hasOwn(ev, 'item_wall_ms') && Number.isInteger(ev.item_wall_ms), `case ${report.case}: pass_aborted lacks integer item_wall_ms: ${JSON.stringify(ev)}`);
    assert.ok(ev.item_wall_ms >= minItemWallMS, `case ${report.case}: pass_aborted item_wall_ms ${ev.item_wall_ms} < ${minItemWallMS}`);
  },
  passHasNoTimeoutFields(report) {
    const passes = report.events.filter((e) => e.event === 'pass');
    const aborted = report.events.filter((e) => e.event === 'pass_aborted');
    assert.equal(passes.length, 1, `case ${report.case}: expected 1 pass event, got ${passes.length}`);
    assert.equal(aborted.length, 0, `case ${report.case}: expected 0 pass_aborted events, got ${aborted.length}`);
    const ev = passes[0];
    assert.ok(!Object.hasOwn(ev, 'limit_ms'), `case ${report.case}: pass event must not have limit_ms: ${JSON.stringify(ev)}`);
    assert.ok(!Object.hasOwn(ev, 'item_wall_ms'), `case ${report.case}: pass event must not have item_wall_ms: ${JSON.stringify(ev)}`);
  },
};

// ---- observer controls ----

function goodReports() {
  return {
    timedPass: {
      case: 'timed-pass',
      pass: '{"n":1,"clean":true,"green":true}',
      events: [
        { event: 'command_result', name: 'acceptance', status: 0, output: '', wall_ms: 12, scenarios_ms: [
          { name: 'Add item', status: 'passed', ms: 2100 },
          { name: 'Remove item', status: 'passed', ms: 400 },
          { name: 'Empty cart', status: 'passed', ms: 9800 },
        ] },
        { event: 'pass', pass: 1, green: true, checks_wall_ms: 15 },
      ],
    },
    failedAndOutline: {
      case: 'failed-and-outline',
      pass: '{"n":1,"clean":true,"green":false}',
      events: [
        { event: 'command_result', name: 'acceptance', status: 1, output: '', wall_ms: 12, scenarios_ms: [
          { name: 'Apply coupon', status: 'failed', ms: 1250 },
          { name: 'Checkout as guest', status: 'passed', ms: 300 },
          { name: 'Checkout as member', status: 'passed', ms: 650 },
        ] },
        { event: 'pass', pass: 1, green: false, checks_wall_ms: 15 },
      ],
    },
    unfinishedAndUntimed: {
      case: 'unfinished-and-untimed',
      pass: '{"n":1,"clean":true,"green":false}',
      events: [
        { event: 'command_result', name: 'acceptance', status: 1, output: '', wall_ms: 12, scenarios_ms: [
          { name: 'First done', status: 'passed', ms: 500 },
          { name: 'No instants', status: 'passed', ms: null },
          { name: 'Never finishes', status: 'report_invalid', ms: null },
        ] },
        { event: 'pass', pass: 1, green: false, checks_wall_ms: 15 },
      ],
    },
    timeout: {
      case: 'timeout',
      pass: '{"n":0,"clean":false,"green":false}',
      events: [
        { event: 'command_result', name: 'acceptance', status: 0, output: '', wall_ms: 10, scenarios_ms: [] },
        { event: 'pass_aborted', pass: 1, cause: 'timeout', item: 'slow', completed: ['acceptance'], checks_wall_ms: 1020, limit_ms: 1000, item_wall_ms: 1005 },
      ],
    },
    noTimeout: {
      case: 'no-timeout',
      pass: '{"n":1,"clean":true,"green":true}',
      events: [
        { event: 'command_result', name: 'acceptance', status: 0, output: '', wall_ms: 10, scenarios_ms: [
          { name: 'Add item', status: 'passed', ms: 100 },
        ] },
        { event: 'pass', pass: 1, green: true, checks_wall_ms: 15 },
      ],
    },
  };
}

function judge(x) {
  observe.scenariosMS(x.timedPass, [
    { name: 'Add item', status: 'passed', ms: 2100 },
    { name: 'Remove item', status: 'passed', ms: 400 },
    { name: 'Empty cart', status: 'passed', ms: 9800 },
  ]);
  observe.passUnchanged(x.timedPass);
  observe.scenariosMS(x.failedAndOutline, [
    { name: 'Apply coupon', status: 'failed', ms: 1250 },
    { name: 'Checkout as guest', status: 'passed', ms: 300 },
    { name: 'Checkout as member', status: 'passed', ms: 650 },
  ]);
  observe.scenariosMS(x.unfinishedAndUntimed, [
    { name: 'First done', status: 'passed', ms: 500 },
    { name: 'No instants', status: 'passed', ms: null },
    { name: 'Never finishes', status: 'report_invalid', ms: null },
  ]);
  observe.timeoutAborted(x.timeout, 'timeout', 1000, 1000);
  observe.scenariosMS(x.noTimeout, [{ name: 'Add item', status: 'passed', ms: 100 }]);
  observe.passHasNoTimeoutFields(x.noTimeout);
}

function controls(bad) {
  judge(goodReports());
  if (!bad) return;
  const mutations = [
    (x) => { delete x.timedPass.events[0].scenarios_ms; },
    (x) => { x.timedPass.events[0].scenarios_ms.reverse(); },
    (x) => { x.timedPass.events[0].scenarios_ms[0].ms = 2000; },
    (x) => { x.timedPass.events[0].scenarios_ms[0].ms = -1; },
    (x) => { x.timedPass.pass = '{"scenarios_ms":[]}'; },
    (x) => { x.failedAndOutline.events[0].scenarios_ms.shift(); },
    (x) => { x.failedAndOutline.events[0].scenarios_ms.pop(); },
    (x) => { x.failedAndOutline.events[0].scenarios_ms[0].status = 'passed'; },
    (x) => { x.unfinishedAndUntimed.events[0].scenarios_ms[1].ms = 0; },
    (x) => { x.unfinishedAndUntimed.events[0].scenarios_ms[2].ms = 0; },
    (x) => { delete x.timeout.events[1].limit_ms; },
    (x) => { x.timeout.events[1].limit_ms = 500; },
    (x) => { delete x.timeout.events[1].item_wall_ms; },
    (x) => { x.timeout.events[1].item_wall_ms = 999; },
    (x) => { x.timeout.events[1].item_wall_ms = 1005.5; },
    (x) => { x.timeout.events[1].cause = 'cancelled'; },
    (x) => { x.noTimeout.events[1].limit_ms = 0; },
    (x) => { x.noTimeout.events[1].item_wall_ms = 0; },
  ];
  const accepted = [];
  for (const mutate of mutations) {
    const altered = goodReports();
    mutate(altered);
    try {
      judge(altered);
      accepted.push(String(mutate));
    } catch (error) {
      if (!(error instanceof assert.AssertionError)) throw error;
    }
  }
  if (accepted.length > 0) throw new Error(`the observer accepted known-bad reports:\n${accepted.join('\n')}`);
  throw new Error('known-bad reports rejected');
}

if (require.main === module) {
  const bad = process.argv[2] === 'bad';
  try {
    controls(bad);
    console.log('good controls accepted');
  } catch (error) {
    if (bad && error.message === 'known-bad reports rejected') {
      console.log('bad controls rejected');
      process.exitCode = 1;
    } else {
      console.error(error);
      process.exitCode = 2;
    }
  }
} else {
  const { AfterAll, When, Then } = require('@cucumber/cucumber');

  let tmp;
  let prebuilt;

  const scratch = () => {
    if (!tmp) tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'scenariotime-'));
    return tmp;
  };

  const run = (file, args, options) => new Promise((resolve) => {
    execFile(file, args, { encoding: 'utf8', maxBuffer: 16 * 1024 * 1024, ...options }, (error, stdout, stderr) => {
      const code = !error ? 0 : (typeof error.code === 'number' ? error.code : null);
      resolve({ code, error, stdout, stderr });
    });
  });

  const testBinary = () => {
    if (!prebuilt) {
      prebuilt = (async () => {
        const root = process.cwd();
        const source = fs.readFileSync(__filename, 'utf8');
        const start = source.indexOf('\n/* DRIVER\n');
        const end = source.lastIndexOf('\nDRIVER */');
        assert.ok(start >= 0 && end > start, `the Go driver block is missing from ${__filename}`);
        const driver = path.join(scratch(), 'driver_test.go');
        fs.writeFileSync(driver, source.slice(start + '\n/* DRIVER\n'.length, end) + '\n');
        const overlay = path.join(scratch(), 'overlay.json');
        fs.writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(root, 'verify', 'scenario_time_acceptance_test.go')]: driver } }));
        const bin = path.join(scratch(), 'verify.test');
        const args = ['test', '-c', '-o', bin, '-overlay', overlay, './verify'];
        const r = await run('go', args, { cwd: root, env: { ...process.env, GOFLAGS: '' }, timeout: 85 * 1000 });
        assert.equal(r.code, 0, `go ${args.join(' ')} (in ${root}, with ${TEST} added from ${__filename}) failed: ${r.error ? r.error.message : ''}\n${r.stdout}${r.stderr}`);
        return bin;
      })();
    }
    return prebuilt;
  };

  AfterAll(function () {
    if (tmp) fs.rmSync(tmp, { recursive: true, force: true });
  });

  When(P + 'the timing driver runs the {string} case', { timeout: 115 * 1000 }, async function (name) {
    const bin = await testBinary();
    const result = path.join(scratch(), `report-${process.hrtime.bigint()}.json`);
    const args = ['-test.run', `^${TEST}$`, '-test.count=1', '-test.v', '-test.timeout=25s'];
    const shown = `${bin} ${args.join(' ')} (the verify test binary built with ${TEST} from ${__filename}, run in verify, case ${name})`;
    const r = await run(bin, args, { cwd: path.join(process.cwd(), 'verify'), env: { ...process.env, SCENARIOTIME_CASE: name, SCENARIOTIME_REPORT: result }, timeout: 28 * 1000 });
    assert.ok(r.code === 0 && fs.existsSync(result),
      `${shown}: ${TEST} wrote no report (absent, skipped, ran zero times or failed; exit ${r.code}): ${r.error ? r.error.message : ''}\n${r.stdout}${r.stderr}`);
    this.acceptanceScenarioTime = JSON.parse(fs.readFileSync(result, 'utf8'));
    fs.rmSync(result, { force: true });
  });

  Then(P + 'the acceptance command_result has scenarios_ms:', function (text) {
    observe.scenariosMS(this.acceptanceScenarioTime, JSON.parse(text));
  });

  Then(P + 'the Pass JSON contains none of scenarios_ms, limit_ms or item_wall_ms', function () {
    observe.passUnchanged(this.acceptanceScenarioTime);
  });

  Then(P + 'the pass_aborted event has cause {string}, limit_ms {int} and item_wall_ms at least {int}', function (cause, limitMS, minWall) {
    observe.timeoutAborted(this.acceptanceScenarioTime, cause, limitMS, minWall);
  });

  Then(P + 'the pass event has neither limit_ms nor item_wall_ms', function () {
    observe.passHasNoTimeoutFields(this.acceptanceScenarioTime);
  });
}

/* DRIVER
package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
)

func tsObj(sec int64, ms int64) obj {
	return obj{"seconds": sec, "nanos": ms * 1_000_000}
}

func timedCaseMsgs(feature string, s project.Scenario, astScenario []string, astSteps []string, prefix, startedID, status string, startTS, finishTS obj, unfinished bool) []obj {
	pickleID, caseID := prefix+"-pickle", prefix+"-case"
	var pickleSteps, testSteps []any
	for i, st := range s.Steps {
		id := fmt.Sprintf("%s-pickle-step-%d", prefix, i+1)
		pickleSteps = append(pickleSteps, obj{"id": id, "astNodeIds": []any{astSteps[i]}, "text": st.Text})
		testSteps = append(testSteps, obj{"id": fmt.Sprintf("%s-test-step-%d", prefix, i+1), "pickleStepId": id})
	}
	astAny := make([]any, len(astScenario))
	for i, a := range astScenario {
		astAny[i] = a
	}
	events := []obj{
		{"pickle": obj{"id": pickleID, "uri": feature, "name": s.Name, "astNodeIds": astAny, "steps": pickleSteps}},
		{"testCase": obj{"id": caseID, "pickleId": pickleID, "testSteps": testSteps}},
	}
	started := obj{"id": startedID, "testCaseId": caseID}
	if startTS != nil {
		started["timestamp"] = startTS
	}
	events = append(events, obj{"testCaseStarted": started})
	if !unfinished {
		for _, ts := range testSteps {
			res := obj{"status": status}
			if status == "FAILED" {
				res["message"] = "failed in driver"
			}
			events = append(events, obj{"testStepFinished": obj{
				"testCaseStartedId": startedID,
				"testStepId":        ts.(obj)["id"],
				"testStepResult":    res,
			}})
		}
		fin := obj{"testCaseStartedId": startedID, "willBeRetried": false}
		if finishTS != nil {
			fin["timestamp"] = finishTS
		}
		events = append(events, obj{"testCaseFinished": fin})
	}
	return events
}

func TestAcceptanceScenarioTimeDriver(t *testing.T) {
	reportOut := os.Getenv("SCENARIOTIME_REPORT")
	if reportOut == "" || !filepath.IsAbs(reportOut) {
		t.Fatal("an absolute SCENARIOTIME_REPORT is required")
	}
	caseName := os.Getenv("SCENARIOTIME_CASE")
	p := newProj(t)
	featurePath := project.FeaturePath(fixtureSlug)
	log := &memLog{}
	ctx := context.Background()

	switch caseName {
	case "timed-pass":
		featureText := "Feature: Cart\n  Scenario: Add item\n    Then the item is added\n  Scenario: Remove item\n    Then the item is removed\n  Scenario: Empty cart\n    Then the cart is empty\n"
		p.write(featurePath, featureText)
		p.commit("timed-pass feature")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		var sets []astIDs
		for i, s := range expected {
			sets = append(sets, makeASTIDs(s, i+1, "tp"))
		}
		events := []obj{documentMessage(featurePath, expected, sets)}
		// Non-alphabetical started IDs ensure report order is verified, not sorted ID order.
		events = append(events, timedCaseMsgs(featurePath, expected[0], []string{sets[0].scenario}, sets[0].steps, "tp-1", "s-z", "PASSED", tsObj(1000, 0), tsObj(1002, 100), false)...)
		events = append(events, timedCaseMsgs(featurePath, expected[1], []string{sets[1].scenario}, sets[1].steps, "tp-2", "s-a", "PASSED", tsObj(1002, 100), tsObj(1002, 500), false)...)
		events = append(events, timedCaseMsgs(featurePath, expected[2], []string{sets[2].scenario}, sets[2].steps, "tp-3", "s-m", "PASSED", tsObj(1002, 500), tsObj(1012, 300), false)...)
		rp := writeReport(t, p.Aux, "timed-pass.ndjson", events)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp '%s' "$KOGEN_ACCEPTANCE_REPORT"`, rp)

	case "failed-and-outline":
		featureText := "Feature: Checkout\n  Scenario: Apply coupon\n    Then the coupon applies\n  Scenario Outline: Checkout as <role>\n    Then checkout succeeds for <role>\n    Examples:\n      | role |\n      | guest |\n      | member |\n"
		p.write(featurePath, featureText)
		p.commit("failed-and-outline feature")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		if len(expected) != 3 {
			t.Fatalf("expected 3 scenarios, got %d", len(expected))
		}
		doc := obj{"gherkinDocument": obj{"uri": featurePath, "feature": obj{"children": []any{
			obj{"scenario": obj{
				"id":       "sc-coupon",
				"location": obj{"line": expected[0].Line},
				"steps":    []any{obj{"id": "st-coupon", "location": obj{"line": expected[0].Steps[0].Line}, "keyword": expected[0].Steps[0].Keyword}},
				"examples": []any{},
			}},
			obj{"scenario": obj{
				"id":       "sc-outline",
				"location": obj{"line": expected[1].Outline.Line},
				"steps":    []any{obj{"id": "st-outline", "location": obj{"line": expected[1].Steps[0].Line}, "keyword": expected[1].Steps[0].Keyword}},
				"examples": []any{obj{"tableBody": []any{
					obj{"id": "row-guest", "location": obj{"line": expected[1].Line}},
					obj{"id": "row-member", "location": obj{"line": expected[2].Line}},
				}}},
			}},
		}}}}
		events := []obj{doc}
		events = append(events, timedCaseMsgs(featurePath, expected[0], []string{"sc-coupon"}, []string{"st-coupon"}, "fo-1", "s-1", "FAILED", tsObj(2000, 0), tsObj(2001, 250), false)...)
		events = append(events, timedCaseMsgs(featurePath, expected[1], []string{"sc-outline", "row-guest"}, []string{"st-outline"}, "fo-2", "s-2", "PASSED", tsObj(2001, 250), tsObj(2001, 550), false)...)
		events = append(events, timedCaseMsgs(featurePath, expected[2], []string{"sc-outline", "row-member"}, []string{"st-outline"}, "fo-3", "s-3", "PASSED", tsObj(2001, 550), tsObj(2002, 200), false)...)
		rp := writeReport(t, p.Aux, "failed-and-outline.ndjson", events)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp '%s' "$KOGEN_ACCEPTANCE_REPORT"; exit 1`, rp)

	case "unfinished-and-untimed":
		featureText := "Feature: Partial\n  Scenario: First done\n    Then step one passes\n  Scenario: No instants\n    Then step two passes\n  Scenario: Never finishes\n    Then step three hangs\n"
		p.write(featurePath, featureText)
		p.commit("unfinished-and-untimed feature")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		var sets []astIDs
		for i, s := range expected {
			sets = append(sets, makeASTIDs(s, i+1, "uu"))
		}
		events := []obj{documentMessage(featurePath, expected, sets)}
		events = append(events, timedCaseMsgs(featurePath, expected[0], []string{sets[0].scenario}, sets[0].steps, "uu-1", "s-1", "PASSED", tsObj(3000, 0), tsObj(3000, 500), false)...)
		events = append(events, timedCaseMsgs(featurePath, expected[1], []string{sets[1].scenario}, sets[1].steps, "uu-2", "s-2", "PASSED", nil, nil, false)...)
		events = append(events, timedCaseMsgs(featurePath, expected[2], []string{sets[2].scenario}, sets[2].steps, "uu-3", "s-3", "PASSED", tsObj(3001, 0), nil, true)...)
		rp := writeReport(t, p.Aux, "unfinished.ndjson", events)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp '%s' "$KOGEN_ACCEPTANCE_REPORT"; exit 1`, rp)

	case "timeout":
		p.Config.Checks = []project.Check{{Name: "slow", Run: "sleep 5"}}
		a := NewAttempt(p.Root, fixtureSlug, nil)
		a.timeout = 1000 * time.Millisecond
		ctx = a.Into(ctx)

	case "no-timeout":
		featureText := "Feature: Cart\n  Scenario: Add item\n    Then the item is added\n"
		p.write(featurePath, featureText)
		p.commit("no-timeout feature")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		var sets []astIDs
		for i, s := range expected {
			sets = append(sets, makeASTIDs(s, i+1, "nt"))
		}
		events := []obj{documentMessage(featurePath, expected, sets)}
		events = append(events, timedCaseMsgs(featurePath, expected[0], []string{sets[0].scenario}, sets[0].steps, "nt-1", "s-1", "PASSED", tsObj(4000, 0), tsObj(4000, 100), false)...)
		rp := writeReport(t, p.Aux, "no-timeout.ndjson", events)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp '%s' "$KOGEN_ACCEPTANCE_REPORT"`, rp)
		p.Config.Checks = []project.Check{{Name: "fast", Run: "true"}}

	default:
		t.Fatalf("unknown SCENARIOTIME_CASE %q", caseName)
	}

	s, _ := p.session()
	in := p.input(1)
	in.Log = log
	got, _ := Verify(ctx, s, in)
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	events := log.events
	if events == nil {
		events = []map[string]any{}
	}
	out, err := json.Marshal(map[string]any{"case": caseName, "events": events, "pass": string(b)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportOut, out, 0o600); err != nil {
		t.Fatal(err)
	}
}
DRIVER */
