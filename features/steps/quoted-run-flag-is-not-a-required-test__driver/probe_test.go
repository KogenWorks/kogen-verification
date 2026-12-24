//go:build quotedrunflagprobe

package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// TestQuotedRunFlagProbe reports what the named-test analysis says about one failed step,
// given its failure message and the test ids its step arguments name.
func TestQuotedRunFlagProbe(t *testing.T) {
	var in struct {
		Message string
		Names   []string
	}
	if err := json.Unmarshal([]byte(os.Getenv("QUOTED_RUN_FLAG_INPUT")), &in); err != nil {
		t.Fatal(err)
	}
	var args []any
	for _, name := range in.Names {
		args = append(args, jmap{"group": jmap{"value": `"` + name + `"`}})
	}
	tc := jmap{"testSteps": []any{jmap{"id": "s", "stepMatchArgumentsLists": []any{jmap{"stepMatchArguments": args}}}}}
	block, unwritten := missingNamedTests(tc, []stepResult{{step: "s", result: jmap{"status": "FAILED", "message": in.Message}}}, nil)
	out, err := json.Marshal(map[string]any{"block": block, "unwritten": unwritten})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("QUOTED_RUN_FLAG_RESULT=" + string(out))
}
