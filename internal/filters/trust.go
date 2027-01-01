package filters

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tokensaver/internal/cache"
)

// Trust records the project filter files the user has accepted. A project
// filter can hide failing output from an agent, so it is ignored until its
// exact content has been granted here.
type Trust struct {
	// Dir is the private trust directory. The zero value disables project filters.
	Dir string
}

// Record is one grant.
type Record struct {
	Dir     string    `json:"dir"`
	Hash    string    `json:"hash"`
	Created time.Time `json:"created"`
}

// DefaultTrustDir is ~/.tokensaver/trust.
func DefaultTrustDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".tokensaver", "trust"), nil
}

// Enabled reports whether a trust directory is configured.
func (t Trust) Enabled() bool { return t.Dir != "" }

func (t Trust) path(dir string) string { return filepath.Join(t.Dir, cache.Key(dir)+".json") }

// Granted reports whether this exact file content was accepted for dir.
func (t Trust) Granted(dir string, data []byte) bool {
	if !t.Enabled() {
		return false
	}
	abs, err := resolveDir(dir)
	if err != nil {
		return false
	}
	rec, err := t.read(abs)
	return err == nil && rec.Dir == abs && rec.Hash == hashBytes(data)
}

// Grant records the current content of a project's filter file.
func (t Trust) Grant(dir string, data []byte) (Record, error) {
	var rec Record
	if !t.Enabled() {
		return rec, errors.New("trust store unavailable")
	}
	abs, err := resolveDir(dir)
	if err != nil {
		return rec, err
	}
	if err := (cache.Store{Dir: t.Dir}).Check(true); err != nil {
		return rec, err
	}
	rec = Record{Dir: abs, Hash: hashBytes(data), Created: time.Now()}
	blob, err := json.Marshal(rec)
	if err != nil {
		return rec, err
	}
	tmp, err := os.CreateTemp(t.Dir, ".trust-")
	if err != nil {
		return rec, err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(blob, '\n')); err == nil {
		err = tmp.Close()
	}
	if err != nil {
		return rec, err
	}
	if err = os.Rename(tmp.Name(), t.path(abs)); err != nil {
		return rec, err
	}
	return rec, nil
}

// Revoke removes a grant.
func (t Trust) Revoke(dir string) error {
	if !t.Enabled() {
		return errors.New("trust store unavailable")
	}
	abs, err := resolveDir(dir)
	if err != nil {
		return err
	}
	if err := os.Remove(t.path(abs)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is not trusted", abs)
		}
		return err
	}
	return nil
}

// List returns every grant, ordered by directory.
func (t Trust) List() ([]Record, error) {
	if !t.Enabled() {
		return nil, errors.New("trust store unavailable")
	}
	if err := (cache.Store{Dir: t.Dir}).Check(false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	files, err := os.ReadDir(t.Dir)
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, f := range files {
		name := f.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		rec, err := t.readFile(filepath.Join(t.Dir, name))
		if err != nil {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, nil
}

func (t Trust) read(dir string) (Record, error) { return t.readFile(t.path(dir)) }

func (t Trust) readFile(path string) (Record, error) {
	var rec Record
	info, err := os.Lstat(path)
	if err != nil {
		return rec, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return rec, errors.New("unexpected trust record")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, err
	}
	if rec.Dir == "" || len(rec.Hash) != 64 || rec.Created.IsZero() {
		return rec, errors.New("invalid trust record")
	}
	return rec, nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// resolveDir returns the canonical absolute form used in records.
func resolveDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}
