// Package cache stores rendered results and opt-in inspection metadata. A record is published atomically.
package cache

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"tokensaver/internal/lazyre"
)

type Store struct {
	Dir string
	TTL time.Duration
}

type Record struct {
	Text     string
	Original int64
	Created  time.Time
	Key      string
}

func Key(parts ...any) string {
	data, err := json.Marshal(parts)
	if err != nil {
		panic(err)
	} // internal keys contain only JSON values
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (s Store) Check(create bool) error {
	if create {
		if err := os.MkdirAll(s.Dir, 0700); err != nil {
			return err
		}
	}
	info, err := os.Lstat(s.Dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return fmt.Errorf("use a private cache directory (0700): %s", s.Dir)
	}
	return nil
}

func (s Store) path(key string) string { return filepath.Join(s.Dir, "tokensaver-v1-"+key+".json") }
func (s Store) read(key string) (Record, error) {
	var r Record
	path := s.path(key)
	info, err := os.Lstat(path)
	if err != nil {
		return r, err
	}
	if !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return r, errors.New("unexpected cache file")
	}
	f, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return r, err
	}
	if json.Unmarshal(data, &r) != nil || r.Key != key || r.Created.IsZero() {
		return Record{}, errors.New("invalid cache record")
	}
	return r, nil
}

func (s Store) Get(key string) (Record, bool) {
	if runtime.GOOS == "windows" {
		windowsFiles.RLock()
		defer windowsFiles.RUnlock()
	}
	if s.Check(false) != nil {
		return Record{}, false
	}
	r, err := s.read(key)
	age := time.Since(r.Created)
	return r, err == nil && age >= 0 && age < s.TTL
}

// Windows does not allow replacement while another goroutine has the
// destination open. Serialize publication with reads on that platform.
var windowsFiles sync.RWMutex

func (s Store) Put(key string, r Record) error {
	if runtime.GOOS == "windows" {
		windowsFiles.Lock()
		defer windowsFiles.Unlock()
	}
	if err := s.Check(true); err != nil {
		return err
	}
	if _, err := s.read(key); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(s.Dir, ".tokensaver-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	r.Created = time.Now()
	r.Key = key
	err = json.NewEncoder(f).Encode(r)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), s.path(key))
}

var filename = lazyre.New(`^tokensaver-v1-([0-9a-f]{64})\.json$`)

// Scan ignores unrelated files, directories, symlinks and malformed records.
func (s Store) Scan(clear bool) (count int, size int64, err error) {
	if runtime.GOOS == "windows" {
		windowsFiles.Lock()
		defer windowsFiles.Unlock()
	}
	if err = s.Check(false); errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	} else if err != nil {
		return
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		m := filename.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if _, readErr := s.read(m[1]); readErr != nil {
			continue
		}
		info, statErr := e.Info()
		if statErr != nil {
			return count, size, statErr
		}
		if clear {
			if err = os.Remove(s.path(m[1])); err != nil {
				return
			}
		}
		count++
		size += info.Size()
	}
	return
}
