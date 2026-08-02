package main

import (
	"fmt"
	"os"

	"trading-analyze/internal/cli"
	"trading-analyze/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		if hasHelpFlag(os.Args[1:]) {
			cfg = config.Config{}
		} else {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := cli.NewRoot(cfg).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func hasHelpFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}
