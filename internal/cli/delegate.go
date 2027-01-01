package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/route"
)

const maxDelegateInputBytes = 8 << 20

func delegateCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver delegate", flag.ContinueOnError)
	task := f.String("task", "", "configured worker task")
	question := f.String("question", "", "question for the worker")
	inputPath := f.String("input", "", "input file, - for stdin, or omitted for stdin")
	configPath := f.String("config", "", "user route configuration file")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected delegate argument")
	}
	if *task == "" {
		return errors.New("--task is required")
	}
	cfg, err := route.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	input, err := readDelegateInput(*inputPath)
	if err != nil {
		return err
	}
	start := time.Now()
	result, delegateErr := route.Delegate(context.Background(), cfg, *task, *question, input)
	original := int64(len(input))
	if delegateErr == nil {
		original = result.InputBytes
	}
	if root, err := os.Getwd(); err == nil {
		analytics.Record(root, analytics.Event{
			Tool:       "delegate",
			Original:   original,
			Returned:   int64(len(result.Text)),
			Comparable: false, // Worker input and output are separate paid model traffic.
			Filter:     "worker:" + *task,
			Failed:     delegateErr != nil,
		}, start)
	}
	if delegateErr != nil {
		return delegateErr
	}
	_, err = fmt.Print(result.Text)
	return err
}

func readDelegateInput(path string) ([]byte, error) {
	if path == "" || path == "-" {
		info, err := os.Stdin.Stat()
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			return nil, errors.New("provide --input or pipe input")
		}
		return readDelegateBytes(os.Stdin)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(cwd, path)
		if err != nil {
			return nil, err
		}
	}
	path = filepath.Clean(path)
	if path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
		return nil, errors.New("input must stay inside the working directory")
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxDelegateInputBytes {
		return nil, errors.New("input must be a regular file within the size limit")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readDelegateBytes(f)
}

func readDelegateBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxDelegateInputBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDelegateInputBytes {
		return nil, errors.New("input is too large")
	}
	return data, nil
}
