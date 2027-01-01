package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"tokensaver/internal/registry"
)

// AccessGrant is one folder the shared server can serve to agents. The
// registration token never leaves Go.
type AccessGrant struct {
	Root    string `json:"root"`
	Name    string `json:"name"`
	Missing bool   `json:"missing"`
}

// AccessList describes the shared server's folder grants. Invalid counts
// unreadable records that TokenSaver ignores.
type AccessList struct {
	Grants  []AccessGrant `json:"grants"`
	Invalid int           `json:"invalid"`
}

// Replaced in tests.
var accessRegistry = func() (registry.Registry, error) { return registry.ProjectRegistry(registry.DefaultPort) }

// isSample reports a temporary registration owned by an active connection
// test. It is not a user grant and disappears when the test ends.
func isSample(root string) bool {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	return err == nil && filepath.Dir(root) == tmp && strings.HasPrefix(filepath.Base(root), samplePrefix)
}

// TrayAccess lists folders registered with the shared server, either by an
// agent's workspace or with tokensaver projects add.
func (a *App) TrayAccess() (AccessList, error) {
	out := AccessList{Grants: []AccessGrant{}}
	if !a.SupportsTray() {
		return out, nil
	}
	r, err := accessRegistry()
	if err != nil {
		return out, err
	}
	grants, invalid, err := r.Grants()
	if err != nil {
		return out, err
	}
	out.Invalid = invalid
	for _, g := range grants {
		if isSample(g.Root) {
			continue
		}
		out.Grants = append(out.Grants, AccessGrant{Root: g.Root, Name: filepath.Base(g.Root), Missing: g.Missing})
	}
	return out, nil
}

// RevokeAccess removes one listed grant. Only TokenSaver's registration is
// removed. Folder contents, agent settings and analytics are unchanged.
// Automatic workspace access stays off for the folder until it is added
// again with tokensaver projects add.
func (a *App) RevokeAccess(root string) error {
	if !a.SupportsTray() {
		return errors.New("the shared server is not available on this platform")
	}
	if !filepath.IsAbs(root) || strings.ContainsAny(root, "\r\n") {
		return errors.New("choose a folder from the access list")
	}
	r, err := accessRegistry()
	if err != nil {
		return err
	}
	if err := r.RevokeRoot(root); errors.Is(err, os.ErrNotExist) {
		return errors.New("this folder no longer has access. Refresh the list")
	} else if err != nil {
		return err
	}
	return nil
}
