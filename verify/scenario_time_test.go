package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
)

func testTS(sec, nanos int64) obj {
	return obj{"seconds": sec, "nanos": nanos}
}

func testCaseMsgs(feature string, s project.Scenario, astScenario, astSteps []string, prefix, startedID, status string, startTS, finishTS obj, unfinished bool) []obj {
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
				res["message"] = "failed in test"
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

func requireAcceptanceCommandResult(t *testing.T, log *memLog) map[string]any {
	t.Helper()
	for _, e := range log.named("command_result") {
		if e["name"] == "acceptance" {
			return e
		}
	}
	t.Fatalf("got no acceptance command_result in %v", log.events)
	return nil
}

func TestAcceptanceScenariosMS(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T, p *proj, fp string)
		want  string
	}{
		{
			name: "report_order_retries_missing_timestamps_skew_and_sub_ms_boundary",
			setup: func(t *testing.T, p *proj, fp string) {
				featureText := "Feature: Edge\n" +
					"  Scenario: Retried\n    Then it retries\n" +
					"  Scenario: No start ts\n    Then no start\n" +
					"  Scenario: No finish ts\n    Then no finish\n" +
					"  Scenario: Skew\n    Then skew\n" +
					"  Scenario: Zero\n    Then zero\n" +
					"  Scenario: Cross second\n    Then cross\n" +
					"  Scenario: Unfinished\n    Then never ends\n"
				p.write(fp, featureText)
				p.commit("edge feature")
				expected, err := project.ParseGherkin(featureText)
				if err != nil {
					t.Fatal(err)
				}
				var sets []astIDs
				for i, s := range expected {
					sets = append(sets, makeASTIDs(s, i+1, "ed"))
				}
				events := []obj{documentMessage(fp, expected, sets)}
				// Non-alphabetical started IDs verify report order, and a retried attempt is skipped.
				events = append(events,
					obj{"pickle": obj{"id": "ed-0-pickle", "uri": fp, "name": expected[0].Name, "astNodeIds": []any{sets[0].scenario}, "steps": []any{obj{"id": "ed-0-ps", "astNodeIds": []any{sets[0].steps[0]}, "text": expected[0].Steps[0].Text}}}},
					obj{"testCase": obj{"id": "ed-0-case", "pickleId": "ed-0-pickle", "testSteps": []any{obj{"id": "ed-0-ts", "pickleStepId": "ed-0-ps"}}}},
					obj{"testCaseStarted": obj{"id": "s-retry-z", "testCaseId": "ed-0-case", "timestamp": testTS(100, 0)}},
					obj{"testStepFinished": obj{"testCaseStartedId": "s-retry-z", "testStepId": "ed-0-ts", "testStepResult": obj{"status": "FAILED", "message": "transient"}}},
					obj{"testCaseFinished": obj{"testCaseStartedId": "s-retry-z", "willBeRetried": true, "timestamp": testTS(101, 0)}},
					obj{"testCaseStarted": obj{"id": "s-retry-a", "testCaseId": "ed-0-case", "timestamp": testTS(102, 0)}},
					obj{"testStepFinished": obj{"testCaseStartedId": "s-retry-a", "testStepId": "ed-0-ts", "testStepResult": obj{"status": "PASSED"}}},
					obj{"testCaseFinished": obj{"testCaseStartedId": "s-retry-a", "willBeRetried": false, "timestamp": testTS(102, 350_000_000)}},
				)
				events = append(events, testCaseMsgs(fp, expected[1], []string{sets[1].scenario}, sets[1].steps, "ed-1", "s-m", "PASSED", nil, testTS(200, 500_000_000), false)...)
				events = append(events, testCaseMsgs(fp, expected[2], []string{sets[2].scenario}, sets[2].steps, "ed-2", "s-b", "PASSED", testTS(201, 0), nil, false)...)
				events = append(events, testCaseMsgs(fp, expected[3], []string{sets[3].scenario}, sets[3].steps, "ed-3", "s-y", "PASSED", testTS(300, 500_000_000), testTS(300, 200_000_000), false)...)
				events = append(events, testCaseMsgs(fp, expected[4], []string{sets[4].scenario}, sets[4].steps, "ed-4", "s-c", "PASSED", testTS(400, 0), testTS(400, 0), false)...)
				events = append(events, testCaseMsgs(fp, expected[5], []string{sets[5].scenario}, sets[5].steps, "ed-5", "s-d", "PASSED", testTS(1000, 999_999_000), testTS(1001, 1_000), false)...)
				events = append(events, testCaseMsgs(fp, expected[6], []string{sets[6].scenario}, sets[6].steps, "ed-6", "s-e", "PASSED", testTS(1002, 0), nil, true)...)
				rp := writeReport(t, p.Aux, "edge.ndjson", events)
				p.Config.Acceptance.Run = fmt.Sprintf(`cp '%s' "$KOGEN_ACCEPTANCE_REPORT"; exit 1`, rp)
			},
			want: `[{"ms":350,"name":"Retried","status":"passed"},{"ms":null,"name":"No start ts","status":"passed"},{"ms":null,"name":"No finish ts","status":"passed"},{"ms":0,"name":"Skew","status":"passed"},{"ms":0,"name":"Zero","status":"passed"},{"ms":0,"name":"Cross second","status":"passed"},{"ms":null,"name":"Unfinished","status":"report_invalid"}]`,
		},
		{
			name: "missing_report",
			setup: func(t *testing.T, p *proj, _ string) {
				p.Config.Acceptance.Run = "exit 1"
			},
			want: `[]`,
		},
		{
			name: "invalid_json_report",
			setup: func(t *testing.T, p *proj, _ string) {
				p.Config.Acceptance.Run = `echo '{not-json' > "$KOGEN_ACCEPTANCE_REPORT"; exit 1`
			},
			want: `[]`,
		},
		{
			name: "empty_report",
			setup: func(t *testing.T, p *proj, _ string) {
				p.Config.Acceptance.Run = `: > "$KOGEN_ACCEPTANCE_REPORT"; exit 1`
			},
			want: `[]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newProj(t)
			tc.setup(t, p, project.FeaturePath(fixtureSlug))
			s, _ := p.session()
			log := &memLog{}
			in := p.input(1)
			in.Log = log
			pass, err := Verify(context.Background(), s, in)
			if err != nil {
				t.Fatal(err)
			}
			res := requireAcceptanceCommandResult(t, log)
			gotBytes, err := json.Marshal(res["scenarios_ms"])
			if err != nil {
				t.Fatal(err)
			}
			if string(gotBytes) != tc.want {
				t.Fatalf("scenarios_ms = %s, want %s", gotBytes, tc.want)
			}
			passBytes, err := json.Marshal(pass)
			if err != nil {
				t.Fatal(err)
			}
			if string(passBytes) == "" {
				t.Fatal("empty pass json")
			}
			for _, k := range []string{"scenarios_ms", "limit_ms", "item_wall_ms"} {
				var m map[string]any
				if err := json.Unmarshal(passBytes, &m); err != nil {
					t.Fatal(err)
				}
				if _, exists := m[k]; exists {
					t.Fatalf("Pass JSON must not contain %s: %s", k, passBytes)
				}
			}
		})
	}
}

// expiringContext is a context whose deadline passes when expire is called, so a test can put
// the deadline inside a step however long the work before that step takes.
type expiringContext struct {
	context.Context
	deadline time.Time // set before done is closed, read only after
	done     chan struct{}
}

func (c *expiringContext) expire() {
	c.deadline = time.Now()
	close(c.done)
}

func (c *expiringContext) Done() <-chan struct{} { return c.done }

func (c *expiringContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (c *expiringContext) Deadline() (time.Time, bool) {
	if c.Err() == nil {
		return time.Time{}, false
	}
	return c.deadline, true
}

func TestPassAbortedTimeoutFields(t *testing.T) {
	t.Run("step_timeout", func(t *testing.T) {
		p := newProj(t)
		p.Config.Acceptance.Run = "sleep 5"
		a := NewAttempt(p.Root, fixtureSlug, nil)
		a.timeout = 300 * time.Millisecond
		ctx := a.Into(context.Background())
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.Log = log
		_, err := Verify(ctx, s, in)
		var stepTO *stepTimeout
		if !errors.As(err, &stepTO) {
			t.Fatalf("err = %v, want *stepTimeout", err)
		}
		ab := requireAborted(t, log, "timeout")
		eq(t, "limit_ms", ab["limit_ms"], any(int64(300)))
		eq(t, "item_wall_ms", ab["item_wall_ms"], any(stepTO.step.DurationMS))
		if ab["item_wall_ms"].(int64) < 300 {
			t.Fatalf("item_wall_ms = %d, want >= 300", ab["item_wall_ms"].(int64))
		}
	})

	t.Run("context_deadline_during_check", func(t *testing.T) {
		p := newProj(t)
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		started := p.trace("started")
		in.Stage = &Stage{ID: "s1", Checks: []string{"touch '" + started + "'; sleep 5"}}
		in.Log = log
		ctx := &expiringContext{Context: context.Background(), done: make(chan struct{})}
		go func() {
			for !isRegular(started) {
				select {
				case <-t.Context().Done():
					return
				case <-time.After(10 * time.Millisecond):
				}
			}
			// Some of the check's time passes first, so that limit_ms is not zero.
			time.Sleep(10 * time.Millisecond)
			ctx.expire()
		}()
		_, err := Verify(ctx, s, in)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		ab := requireAborted(t, log, "timeout")
		eq(t, "item", ab["item"], any("stage-s1-1"))
		limitMS := ab["limit_ms"].(int64)
		wallMS := ab["item_wall_ms"].(int64)
		if limitMS <= 0 || wallMS < limitMS {
			t.Fatalf("got limit_ms=%d item_wall_ms=%d, want limit_ms > 0 and item_wall_ms >= limit_ms", limitMS, wallMS)
		}
	})

	t.Run("context_deadline_already_expired", func(t *testing.T) {
		p := newProj(t)
		p.Config.Checks = []project.Check{{Name: "fast", Run: "true"}}
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.Log = log
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-500*time.Millisecond))
		defer cancel()
		_, err := Verify(ctx, s, in)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		ab := requireAborted(t, log, "timeout")
		eq(t, "limit_ms", ab["limit_ms"], any(int64(0)))
		wallMS := ab["item_wall_ms"].(int64)
		if wallMS < 0 {
			t.Fatalf("item_wall_ms = %d, want >= 0", wallMS)
		}
		if ab["item"] == "" && wallMS != 0 {
			t.Fatalf("item is empty, got item_wall_ms = %d, want 0", wallMS)
		}
	})

	t.Run("pass_event_omits_timeout_fields", func(t *testing.T) {
		p := newProj(t)
		p.Config.Checks = []project.Check{{Name: "fast", Run: "true"}}
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.Log = log
		if _, err := Verify(context.Background(), s, in); err != nil {
			t.Fatal(err)
		}
		passes := log.named("pass")
		if len(passes) != 1 || len(log.named("pass_aborted")) != 0 {
			t.Fatalf("pass = %v, pass_aborted = %v", passes, log.named("pass_aborted"))
		}
		for _, k := range []string{"limit_ms", "item_wall_ms"} {
			if _, ok := passes[0][k]; ok {
				t.Fatalf("pass event must omit %s: %v", k, passes[0])
			}
		}
	})
}
