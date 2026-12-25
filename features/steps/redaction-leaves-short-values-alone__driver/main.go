package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/KogenAI/kogen-verification/verify"
)

func main() {
	var in struct {
		Env  []string `json:"env"`
		Home string   `json:"home"`
		Text string   `json:"text"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Print(verify.NewRedactor(in.Env, in.Home).Redact(in.Text))
}
