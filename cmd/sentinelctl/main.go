package main

import (
	"fmt"
	"os"

	"github.com/saraganabavank/sentinel/cmd/sentinelctl/cmd"
)

func main() {
	if err := cmd.NewSentinelctlCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
