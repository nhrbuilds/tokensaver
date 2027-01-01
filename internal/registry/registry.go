// Package registry is the data layer for tokensaver's project registrations:
// which directories are shared, under which loopback address, and with which
// private token. It knows nothing about MCP servers or the tray; those live
// in the server and tray packages and consume these records.
package registry

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tokensaver/internal/cache"
)

// DefaultPort is the loopback port shared by start, the tray and bridges.
const DefaultPort = 8765

// Endpoint identifies one registered project: its root, the loopback address
// serving it, and the private token required to call it.
type Endpoint struct {
	Root    string
	Address string
	Token   string
}

// URL is the MCP endpoint of the project.
func (e Endpoint) URL() string { return "http://" + e.Address + "/mcp" }

// Registry is one registration store on disk.
type Registry struct {
	dir, address string
}

// ProjectRegistry opens the store used by the shared tray.
func ProjectRegistry(port int) (Registry, error) {
	return NewRegistry("projects", port)
}

// NewRegistry opens the store for one namespace and port.
func NewRegistry(namespace string, port int) (Registry, error) {
	if port < 1 || port > 65535 {
		return Registry{}, errors.New("port must be 1-65535")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Registry{}, err
	}
	store := cache.Store{Dir: filepath.Join(home, ".tokensaver", namespace, fmt.Sprint(port))}
	if err := store.Check(true); err != nil {
		return Registry{}, err
	}
	return Registry{store.Dir, fmt.Sprintf("127.0.0.1:%d", port)}, nil
}

// Address is the loopback address projects are served on.
func (r Registry) Address() string { return r.address }

// Read loads one registration by project id.
func (r Registry) Read(id string) (Endpoint, error) {
	if len(id) != 64 {
		return Endpoint{}, errors.New("invalid project id")
	}
	if _, err := hex.DecodeString(id); err != nil {
		return Endpoint{}, err
	}
	path := filepath.Join(r.dir, id+".project")
	info, err := os.Lstat(path)
	if err != nil {
		return Endpoint{}, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 32 || info.Size() > 65536 {
		return Endpoint{}, errors.New("invalid project record")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Endpoint{}, err
	}
	if len(data) <= 32 || cache.Key(string(data[32:])) != id {
		return Endpoint{}, errors.New("project record mismatch")
	}
	return Endpoint{string(data[32:]), r.address, id + "." + hex.EncodeToString(data[:32])}, nil
}

// Add publishes a complete key and root together. Concurrent registrations
// share the winner.
func (r Registry) Add(root string) (Endpoint, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Endpoint{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Endpoint{}, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Endpoint{}, err
	}
	dir.Close()
	id := cache.Key(root)
	if e, err := r.Read(id); !errors.Is(err, os.ErrNotExist) {
		return e, err
	}
	// Existing registrations stay usable; only new broad ones are refused.
	if broad, err := BroadRoot(root); err != nil {
		return Endpoint{}, err
	} else if broad {
		return Endpoint{}, fmt.Errorf("%w: %s", ErrBroadRoot, root)
	}
	tmp, err := os.CreateTemp(r.dir, ".register-")
	if err != nil {
		return Endpoint{}, err
	}
	defer os.Remove(tmp.Name())
	var secret [32]byte
	rand.Read(secret[:])
	_, err = tmp.Write(append(secret[:], root...))
	if err = errors.Join(err, tmp.Close()); err != nil {
		return Endpoint{}, err
	}
	if err = os.Link(tmp.Name(), filepath.Join(r.dir, id+".project")); err != nil && !errors.Is(err, os.ErrExist) {
		return Endpoint{}, err
	}
	return r.Read(id)
}

// List returns every registered project.
func (r Registry) List() ([]Endpoint, error) {
	files, err := os.ReadDir(r.dir)
	if err != nil {
		return nil, err
	}
	var out []Endpoint
	for _, file := range files {
		if id, ok := strings.CutSuffix(file.Name(), ".project"); ok {
			e, err := r.Read(id)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
	}
	return out, nil
}

// Remove revokes one project: the registration is deleted and a marker keeps
// automatic bridges from undoing the explicit revocation on restart.
func (r Registry) Remove(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return r.revoke(cache.Key(path))
}

// RevokeRoot revokes the registration recorded for exactly root, as listed
// by Grants. It works for moved or deleted folders and never follows links,
// so a replacement at the same path cannot redirect the revocation.
func (r Registry) RevokeRoot(root string) error {
	id := cache.Key(root)
	e, err := r.Read(id)
	if err != nil {
		return err
	}
	if e.Root != root {
		return errors.New("project record mismatch")
	}
	return r.revoke(id)
}

func (r Registry) revoke(id string) error {
	if _, err := r.Read(id); err != nil {
		return err
	}
	marker, err := os.OpenFile(filepath.Join(r.dir, id+".revoked"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err = marker.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	return os.Remove(filepath.Join(r.dir, id+".project"))
}

// Discard deletes a temporary registration the caller created itself,
// without recording a revocation. Never use it for a user's folder.
func (r Registry) Discard(root string) error {
	id := cache.Key(root)
	err := os.Remove(filepath.Join(r.dir, id+".project"))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if markerErr := os.Remove(filepath.Join(r.dir, id+".revoked")); !errors.Is(markerErr, os.ErrNotExist) {
		err = errors.Join(err, markerErr)
	}
	return err
}

// Grant is one folder the shared server may serve. It never carries the
// registration token.
type Grant struct {
	Root string
	// Missing means the folder no longer exists at Root. The grant stays
	// until it is revoked.
	Missing bool
}

// Grants lists registrations sorted by root. Unlike List, an unreadable or
// corrupt record is counted in invalid instead of hiding every other grant.
func (r Registry) Grants() (grants []Grant, invalid int, err error) {
	files, err := os.ReadDir(r.dir)
	if err != nil {
		return nil, 0, err
	}
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".project")
		if !ok {
			continue
		}
		e, err := r.Read(id)
		if err != nil {
			invalid++
			continue
		}
		info, statErr := os.Stat(e.Root)
		grants = append(grants, Grant{Root: e.Root, Missing: statErr != nil || !info.IsDir()})
	}
	slices.SortFunc(grants, func(a, b Grant) int { return strings.Compare(a.Root, b.Root) })
	return grants, invalid, nil
}

// ErrBroadRoot reports a registration that would share too much: the
// directory is a filesystem root, the home directory, the temp directory,
// or a parent of the home directory.
var ErrBroadRoot = errors.New("choose a specific project folder to avoid sharing unrelated files")

// BroadRoot reports whether a resolved absolute directory is too broad to
// share as a project: a volume root, the home directory or one of its
// parents, or the system temporary directory itself. Desktop, the tray,
// start and bridges all use this one rule.
func BroadRoot(path string) (bool, error) {
	path = filepath.Clean(path)
	if filepath.Dir(path) == path {
		return true, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	if rel, err := filepath.Rel(path, filepath.Clean(home)); err == nil && filepath.IsLocal(rel) {
		return true, nil
	}
	tmp := filepath.Clean(os.TempDir())
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = real
	}
	return path == tmp, nil
}

// BridgeProject resolves the project a bridge should connect to, registering
// it automatically when auto is set.
func (r Registry) BridgeProject(root string, auto bool) (Endpoint, error) {
	path, err := filepath.Abs(root)
	if err != nil {
		return Endpoint{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Endpoint{}, err
	}
	id := cache.Key(path)
	if auto {
		if broad, err := BroadRoot(path); err != nil {
			return Endpoint{}, err
		} else if broad {
			return Endpoint{}, ErrBroadRoot
		}
	}
	e, err := r.Read(id)
	if err == nil {
		return e, nil
	}
	if !auto || !errors.Is(err, os.ErrNotExist) {
		return Endpoint{}, fmt.Errorf("project not registered; use bridge --auto for a client workspace or tokensaver projects add DIR: %w", err)
	}
	if _, err := os.Lstat(filepath.Join(r.dir, id+".revoked")); !errors.Is(err, os.ErrNotExist) {
		return Endpoint{}, errors.New("automatic access was revoked; use tokensaver projects add DIR")
	}
	return r.Add(path)
}
