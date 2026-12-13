package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/KogenAI/kogen-verification/verify"
)

const (
	envDelivery = "STEP_PACKET_DELIVERY"
	envReport   = "STEP_PACKET_REPORT"
	envNode     = "STEP_PACKET_NODE"
	envReady    = "STEP_PACKET_READY"
	resultStart = "KOGEN_SELFCHECK_RESULT:"
)

type report struct {
	Delivery             string `json:"delivery"`
	ResultPrefixOK       bool   `json:"resultPrefixOK"`
	ResultPrefixHidden   bool   `json:"resultPrefixHidden"`
	ResultLines          int    `json:"resultLines"`
	SplitInsideCharacter bool   `json:"splitInsideCharacter"`
	FirstPartConsumed    bool   `json:"firstPartConsumed"`
}

func main() {
	var code int
	var err error
	if len(os.Args) > 1 && os.Args[1] == "-e" {
		code, err = shim()
	} else {
		err = drive()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func drive() error {
	var in struct {
		Source   string   `json:"source"`
		Texts    []string `json:"texts"`
		Delivery string   `json:"delivery"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "step-packet-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	project := filepath.Join(root, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(project, "candidate.js"), []byte(in.Source), 0600); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	realNode := os.Getenv("KOGEN_NODE")
	if realNode == "" {
		realNode = "node"
	}
	cucumber := os.Getenv("KOGEN_CUCUMBER")
	if cucumber == "" {
		if cucumber, err = filepath.Abs("testdata/tools/cucumber/node_modules"); err != nil {
			return err
		}
	}
	reportPath := filepath.Join(root, "report.json")
	ready := filepath.Join(root, "ready")
	env := append(os.Environ(),
		envDelivery+"="+in.Delivery,
		envReport+"="+reportPath,
		envNode+"="+realNode,
		envReady+"="+ready,
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if in.Delivery == "held" {
		if err := syscall.Mkfifo(ready, 0600); err != nil {
			return err
		}
		go func() {
			if f, err := os.OpenFile(ready, os.O_WRONLY, 0); err == nil {
				f.Close()
				cancel()
			}
		}()
	}
	raw, loaded, runErr := verify.RunStepScript(ctx, self, cucumber, project, env, []string{"candidate.js"}, in.Texts)
	out := struct {
		Raw      verify.StepRaw `json:"raw"`
		Loaded   bool           `json:"loaded"`
		Error    string         `json:"error"`
		Canceled bool           `json:"canceled"`
		Shim     *report        `json:"shim"`
	}{Raw: raw, Loaded: loaded, Canceled: errors.Is(runErr, context.Canceled)}
	if runErr != nil {
		out.Error = runErr.Error()
	}
	if data, err := os.ReadFile(reportPath); err == nil {
		out.Shim = new(report)
		if err := json.Unmarshal(data, out.Shim); err != nil {
			return err
		}
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func shim() (int, error) {
	packet, err := io.ReadAll(os.Stdin)
	if err != nil {
		return 0, err
	}
	var in struct {
		ResultPrefix string `json:"resultPrefix"`
	}
	if err := json.Unmarshal(packet, &in); err != nil {
		return 0, err
	}
	rep := report{
		Delivery:           os.Getenv(envDelivery),
		ResultPrefixOK:     strings.HasPrefix(in.ResultPrefix, resultStart) && len(in.ResultPrefix) > len(resultStart),
		ResultPrefixHidden: in.ResultPrefix != "",
	}
	for _, s := range append(os.Args[1:], os.Environ()...) {
		if in.ResultPrefix != "" && strings.Contains(s, in.ResultPrefix) {
			rep.ResultPrefixHidden = false
		}
	}
	first, rest := packet, []byte(nil)
	switch rep.Delivery {
	case "split":
		at := 0
		for i, b := range packet {
			if b >= 0x80 {
				at = i + 1
				break
			}
		}
		first, rest = packet[:at], packet[at:]
		rep.SplitInsideCharacter = len(rest) > 0 && rest[0]&0xC0 == 0x80
	case "malformed":
		first = []byte("not json")
	case "held":
		first = nil
	}

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	if _, err := stdinW.Write(first); err != nil {
		return 0, err
	}
	rfd := int(stdinR.Fd())
	if err := syscall.SetNonblock(rfd, true); err != nil {
		return 0, err
	}
	pid, err := syscall.ForkExec(os.Getenv(envNode), append([]string{os.Getenv(envNode)}, os.Args[1:]...), &syscall.ProcAttr{
		Env:   os.Environ(),
		Files: []uintptr{uintptr(rfd), stdoutW.Fd(), 2},
	})
	if err != nil {
		return 0, err
	}
	stdoutW.Close()
	type exit struct{ status syscall.WaitStatus }
	exited := make(chan exit, 1)
	go func() {
		var ws syscall.WaitStatus
		syscall.Wait4(pid, &ws, 0, nil)
		exited <- exit{ws}
	}()
	output := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(stdoutR)
		output <- data
	}()

	var done exit
	var finished bool
	switch rep.Delivery {
	case "held":
		f, err := os.OpenFile(os.Getenv(envReady), os.O_RDONLY, 0)
		if err != nil {
			return 0, err
		}
		f.Close()
	default:
		if rep.Delivery == "split" {
			rep.FirstPartConsumed = true
			for !finished {
				n, err := unread(rfd)
				if err != nil {
					return 0, err
				}
				if n == 0 {
					break
				}
				select {
				case done = <-exited:
					finished, rep.FirstPartConsumed = true, false
				default:
					runtime.Gosched()
				}
			}
		}
		if _, err := stdinW.Write(rest); err != nil {
			return 0, err
		}
		stdinW.Close()
	}
	if !finished {
		done = <-exited
	}
	data := <-output
	for _, line := range strings.Split(string(data), "\n") {
		if in.ResultPrefix != "" && strings.HasPrefix(line, in.ResultPrefix) {
			rep.ResultLines++
		}
	}
	encoded, err := json.Marshal(rep)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(os.Getenv(envReport), encoded, 0600); err != nil {
		return 0, err
	}
	if _, err := os.Stdout.Write(data); err != nil {
		return 0, err
	}
	runtime.KeepAlive(stdinR)
	if done.status.Exited() {
		return done.status.ExitStatus(), nil
	}
	return 1, nil
}

func unread(fd int) (int32, error) {
	request := uintptr(0x541b)
	if runtime.GOOS == "darwin" {
		request = 0x4004667f
	}
	var n int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&n))); errno != 0 {
		return 0, errno
	}
	return n, nil
}
