package main

import (
	"fmt"
	"os"

	"github.com/KogenAI/kogen-verification/verify"
)

func main() {
	if err := verify.SeedIgnored(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
