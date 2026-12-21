package verify

import (
	"bytes"
	"encoding/json"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/KogenAI/kogen-loop/sys"
)

// acceptanceExitGrace is how long an acceptance command may stay alive after its report holds
// a complete testRunFinished record. It is contracted only by focused tests, never by
// configuration.
var acceptanceExitGrace = 10 * time.Second

// acceptanceLeftAlive is the first feedback line of an acceptance command ended after its
// report finished.
const acceptanceLeftAlive = "acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver"

// reportFinished reports whether the file holds a testRunFinished record and every non-empty
// line of it is a complete JSON message object.
func reportFinished(path string) bool {
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	finished := false
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var msg map[string]json.RawMessage
		if json.Unmarshal(line, &msg) != nil || msg == nil {
			return false
		}
		if raw, ok := msg["testRunFinished"]; ok {
			var fin map[string]any
			if json.Unmarshal(raw, &fin) == nil && fin != nil {
				finished = true
			}
		}
	}
	return finished
}

// reportStop watches the report of one acceptance command and ends the command's process group
// when the command is still alive acceptanceExitGrace after the report finished.
type reportStop struct {
	fired atomic.Bool
	once  sync.Once
	done  chan struct{}
	exit  chan struct{}
}

// watchReport starts the watcher for a command started on s after the session had the groups in
// before. Call end once the command has returned.
func watchReport(s *sys.Session, before map[int]bool, report string, l Logger) *reportStop {
	w := &reportStop{done: make(chan struct{}), exit: make(chan struct{})}
	grace := acceptanceExitGrace
	go func() {
		defer close(w.exit)
		tick := time.NewTicker(max(5*time.Millisecond, min(50*time.Millisecond, grace/4)))
		defer tick.Stop()
		var since time.Time
		for {
			select {
			case <-w.done:
				return
			case <-tick.C:
			}
			if !reportFinished(report) {
				since = time.Time{}
				continue
			}
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) < grace {
				continue
			}
			pgid := 0
			for _, g := range s.Groups() {
				if !before[g] {
					pgid = g
					break
				}
			}
			if pgid == 0 {
				continue
			}
			select {
			case <-w.done:
				return
			default:
			}
			if syscall.Kill(-pgid, syscall.SIGKILL) != nil {
				return
			}
			w.fired.Store(true)
			logEvent(l, map[string]any{"event": "acceptance_report_complete", "grace_ms": grace.Milliseconds()})
			return
		}
	}()
	return w
}

// end stops the watcher and reports whether it ended the command.
func (w *reportStop) end() bool {
	if w == nil {
		return false
	}
	w.once.Do(func() { close(w.done) })
	<-w.exit
	return w.fired.Load()
}
