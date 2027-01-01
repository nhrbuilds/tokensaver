package cli

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
)

// Main runs the CLI and maps usage and child errors to process exit codes.
func Main() {
	log.SetFlags(0)
	err := Run(os.Args[1:])
	if err == nil {
		return
	}
	// A child's exit code passes through silently; anything else reports.
	var exit *ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.Code)
	}
	if errors.Is(err, flag.ErrHelp) || errors.Is(err, context.Canceled) {
		return
	}
	var usage *usageError
	if errors.As(err, &usage) {
		if !usage.printed {
			log.Print(err)
		}
		os.Exit(UsageExit)
	}
	log.Fatal(err)
}
