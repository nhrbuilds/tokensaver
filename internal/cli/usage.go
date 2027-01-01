package cli

import (
	"errors"
	"flag"
	"log"
	"path/filepath"

	"tokensaver/internal/registry"
)

// UsageExit is the exit status for an unknown command, flag or argument.
const UsageExit = 2

// usageError is a command-line mistake. printed means the flag package has
// already written the message and the command's flags to stderr.
type usageError struct {
	err     error
	printed bool
}

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// usagef reports a command-line mistake that has not been printed yet.
func usagef(err error) error { return &usageError{err: err} }

// parseFlags parses args and marks parse errors as already reported:
// ContinueOnError flag sets print the problem and their usage themselves.
func parseFlags(f *flag.FlagSet, args []string) error {
	err := f.Parse(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return &usageError{err: err, printed: true}
}

// genericActions are the commands that share the serve flag set in Run.
var genericActions = map[string]bool{
	"serve": true, "start": true, "doctor": true, "read": true, "filter": true,
	"cache stats": true, "cache clear": true,
}

// warnBroadRoot keeps existing agent profiles working while pointing out a
// root that shares more than one project. New registrations refuse it.
func warnBroadRoot(root string) {
	path, err := filepath.Abs(root)
	if err != nil {
		return
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if broad, _ := registry.BroadRoot(path); broad {
		log.Printf("warning: --root %s is a filesystem root, home, temporary or parent directory and may share unrelated files; use a project folder", path)
	}
}
