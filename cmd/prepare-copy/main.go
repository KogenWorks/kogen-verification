package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/KogenAI/kogen-verification/verify"
)

type setupList []string

func (s *setupList) String() string {
	return strings.Join(*s, ", ")
}

func (s *setupList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, env []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("prepare-copy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", "", "repository path")
	commit := fs.String("commit", "", "commit reference")
	into := fs.String("into", "", "new folder path")
	var setups setupList
	fs.Var(&setups, "setup", "setup command (may repeat)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *repo == "" || *commit == "" || *into == "" {
		fmt.Fprintln(stderr, "prepare-copy: --repo, --commit, and --into are required")
		return 2
	}
	opts := verify.PrepareOptionsFromEnv(env)
	opts.Repo = *repo
	opts.Commit = *commit
	opts.Into = *into
	opts.Setup = setups
	opts.Env = env
	res, err := verify.PrepareCopy(ctx, opts)
	if err != nil {
		fmt.Fprintf(stderr, "prepare-copy: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, res.Line())
	return 0
}
