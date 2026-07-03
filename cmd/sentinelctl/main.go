package main

import (
	"fmt"
	"os"

	"github.com/example/sentinel/cmd/sentinelctl/cmd"
)

func main() {
	if err := cmd.NewSentinelctlCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
