package cli

import (
	"flag"
	"fmt"
	"strings"

	"tokensaver/internal/registry"
)

func projectsCommand(args []string) error {
	action := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	f := flag.NewFlagSet("tokensaver projects", flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver projects [list | add DIR | remove DIR] [--port PORT] (put flags before DIR)")
		f.PrintDefaults()
	}
	port := f.Int("port", registry.DefaultPort, "tray server port")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	r, err := registry.ProjectRegistry(*port)
	if err != nil {
		return err
	}
	if action == "add" && f.NArg() == 1 {
		e, err := r.Add(f.Arg(0))
		if err != nil {
			return err
		}
		fmt.Println(e.Root)
		return nil
	}
	if action == "remove" && f.NArg() == 1 {
		return r.Remove(f.Arg(0))
	}
	if action != "list" || f.NArg() != 0 {
		return usagef(fmt.Errorf("invalid projects command or arguments for %q. Run tokensaver projects --help.", action))
	}
	entries, err := r.List()
	if err != nil {
		return err
	}
	for _, e := range entries {
		fmt.Println(e.Root)
	}
	return nil
}
