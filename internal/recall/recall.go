// Package recall stores the raw output of wrapped commands so a condensed
// view can be recalled in full. Entries live under the user's home directory,
// stay local forever and are never part of analytics.
package recall

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"tokensaver/internal/guard"
)

const (
	// MaxBytes bounds one stored output. Larger output is not stored.
	MaxBytes = 10 << 20
	// MaxEntries bounds the store; the oldest entry is evicted first.
	MaxEntries = 200
	// MaxAge bounds how long an entry is kept.
	MaxAge = 30 * 24 * time.Hour
	// OrphanGrace keeps incomplete writes of parallel runs alone.
	OrphanGrace = 5 * time.Minute
	// idBytes produce a twelve character identifier.
	idBytes = 6
	// IDLength is the number of characters in a recall hint identifier.
	IDLength = 2 * idBytes
)

// Entry describes one stored output. It holds the command for display only.
type Entry struct {
	ID       string    `json:"id"`
	Command  []string  `json:"command"`
	Dir      string    `json:"dir"`
	Exit     int       `json:"exit"`
	Created  time.Time `json:"created"`
	Original int64     `json:"original_bytes"`
	Stored   int64     `json:"stored_bytes"`
}

// Store manages one recall directory.
type Store struct{ Dir string }

// DefaultDir is ~/.tokensaver/recall.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".tokensaver", "recall"), nil
}

func (s Store) check(create bool) error {
	if create {
		if err := os.MkdirAll(s.Dir, 0700); err != nil {
			return err
		}
	}
	info, err := os.Lstat(s.Dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("recall path is not a directory: %s", s.Dir)
	}
	// Raw command output and argv live here, so a directory any user can
	// list is tightened first; if that fails the store fails closed, the
	// same rule the cache store enforces.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		if err := os.Chmod(s.Dir, 0700); err != nil {
			return fmt.Errorf("use a private recall directory (0700): %s", s.Dir)
		}
	}
	return nil
}

func (s Store) jsonPath(id string) string { return filepath.Join(s.Dir, id+".json") }
func (s Store) dataPath(id string) string { return filepath.Join(s.Dir, id+".gz") }

var idPattern = func(b byte) bool { return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' }

func validID(id string) bool {
	if len(id) != IDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !idPattern(id[i]) {
			return false
		}
	}
	return true
}

// Save stores one output and returns its identifier. Output larger than
// MaxBytes is rejected with ErrTooLarge so the caller can skip the hint.
func (s Store) Save(e Entry, output []byte) (string, error) {
	if len(output) > MaxBytes {
		return "", ErrTooLarge
	}
	if err := s.check(true); err != nil {
		return "", err
	}
	var raw [idBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw[:])
	e.ID, e.Created = id, time.Now()
	e.Original = int64(len(output))
	output = redactBody(output)
	// A replacement can be longer than a short secret, and Load rejects an
	// entry above the limit.
	if len(output) > MaxBytes {
		return "", ErrTooLarge
	}
	e.Stored = int64(len(output))
	e.Command = redactArgs(e.Command)

	// Publish the data first and the record last, so a complete record means
	// a complete entry. Parallel runs of the same command each keep their own.
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(output); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.Dir, ".recall-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), s.dataPath(id)); err != nil {
		return "", err
	}
	data, err := json.Marshal(e)
	if err == nil {
		err = writePrivate(s.jsonPath(id), data)
	}
	if err != nil {
		os.Remove(s.dataPath(id))
		return "", err
	}
	s.evict()
	return id, nil
}

func writePrivate(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// ErrTooLarge reports output that the store keeps no copy of.
var ErrTooLarge = errors.New("output exceeds the recall size limit")

// Load returns the stored entry and its raw output.
func (s Store) Load(id string) (Entry, []byte, error) {
	var e Entry
	if !validID(id) {
		return e, nil, errors.New("invalid recall id")
	}
	data, err := os.ReadFile(s.jsonPath(id))
	if err != nil {
		return e, nil, err
	}
	if err := json.Unmarshal(data, &e); err != nil || e.ID != id {
		return e, nil, errors.New("invalid recall record")
	}
	f, err := os.Open(s.dataPath(id))
	if err != nil {
		return e, nil, err
	}
	defer f.Close()
	// An incompressible payload may grow slightly in the gzip container.
	// Bound both the container and the decompressed payload.
	zr, err := gzip.NewReader(io.LimitReader(f, MaxBytes+(64<<10)))
	if err != nil {
		return e, nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, MaxBytes+1))
	if err != nil {
		return e, nil, err
	}
	if len(out) > MaxBytes || int64(len(out)) != e.Stored || e.Original < 0 || e.Original > MaxBytes {
		return e, nil, errors.New("recall entry does not match its record")
	}
	return e, out, nil
}

// List returns every stored entry, oldest first. Incomplete orphan writes are
// pruned only after OrphanGrace, so parallel runs cannot erase each other.
func (s Store) List() ([]Entry, error) {
	if err := s.check(false); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var out []Entry
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !validID(id) {
			continue
		}
		data, err := os.ReadFile(s.jsonPath(id))
		if err != nil {
			// The record may still be being written; grace handles the rest.
			continue
		}
		var e Entry
		if json.Unmarshal(data, &e) != nil || e.ID != id {
			if info, statErr := file.Info(); statErr == nil && now.Sub(info.ModTime()) > OrphanGrace {
				os.Remove(s.jsonPath(id))
				os.Remove(s.dataPath(id))
			}
			continue
		}
		if _, err := os.Stat(s.dataPath(id)); err != nil {
			if info, statErr := file.Info(); statErr == nil && now.Sub(info.ModTime()) > OrphanGrace {
				os.Remove(s.jsonPath(id))
			}
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

// evict removes entries beyond MaxEntries or MaxAge.
func (s Store) evict() {
	list, err := s.List()
	if err != nil {
		return
	}
	now := time.Now()
	for _, e := range list {
		if now.Sub(e.Created) > MaxAge {
			s.remove(e.ID)
		}
	}
	if len(list) <= MaxEntries {
		return
	}
	kept := 0
	for i := len(list) - 1; i >= 0; i-- {
		if now.Sub(list[i].Created) > MaxAge {
			continue
		}
		kept++
		if kept > MaxEntries {
			s.remove(list[i].ID)
		}
	}
}

func (s Store) remove(id string) error {
	// Keep metadata available for retry if payload removal fails.
	for _, path := range []string{s.dataPath(id), s.jsonPath(id)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Clear removes every complete entry and returns how many were removed.
func (s Store) Clear() (int, error) {
	list, err := s.List()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range list {
		if removeErr := s.remove(e.ID); removeErr != nil {
			err = errors.Join(err, removeErr)
		} else {
			removed++
		}
	}
	return removed, err
}

// CutNote is the one-line hint appended to condensed output. It names how
// much the condensing removed, so the reader can judge whether recalling is
// worth another step: whole lines when the cut removed lines, bytes
// otherwise. Both surfaces that print the hint, the run command and the MCP
// shell op, share it here.
func CutNote(raw, out []byte) string {
	if bytes.HasPrefix(out, []byte(guard.PathsHeader)) && guard.SamePaths(raw, out) {
		return fmt.Sprintf("… %d paths: tokensaver recall ", bytes.Count(raw, []byte("\n")))
	}
	if bytes.HasPrefix(out, []byte(guard.SearchHeader)) && guard.SameSearch(raw, out) {
		return fmt.Sprintf("… %d matches: tokensaver recall ", bytes.Count(raw, []byte("\n")))
	}
	if lines := bytes.Count(raw, []byte("\n")) - bytes.Count(out, []byte("\n")); lines > 0 {
		return fmt.Sprintf("… %d more lines: tokensaver recall ", lines)
	}
	return fmt.Sprintf("… %d bytes cut: tokensaver recall ", len(raw)-len(out))
}
