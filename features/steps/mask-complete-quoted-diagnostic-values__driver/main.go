package main

import (
	"fmt"
	"io"
	"os"

	"github.com/KogenAI/kogen-verification/verify"
)

func main() {
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Print(verify.NewRedactor(nil, "").Redact(string(in)))
}
