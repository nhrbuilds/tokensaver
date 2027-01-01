package inspect

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// Edits use one-based coordinates in the original file. Apply from last to first.
type Edit struct {
	At     int    `json:"at"`
	Delete int    `json:"delete"`
	Insert string `json:"insert"`
}
type Snapshot struct {
	Revision  string  `json:"revision"`
	Base      string  `json:"base,omitempty"`
	Full      *string `json:"full,omitempty"`
	Unchanged bool    `json:"unchanged,omitempty"`
	Edits     []Edit  `json:"edits,omitempty"`
}

type digest = [sha256.Size]byte

func split(s string) []string {
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// The revision authenticates the complete ordered list of line digests.
// Store only digests, including each line's original terminator.
func revision(ids []digest) string {
	h := sha256.New()
	for _, id := range ids {
		h.Write(id[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func ReadSnapshot(ctx context.Context, root *os.Root, path, since string, store cache.Store, limits condense.Limits) (string, error) {
	return MeasuredSnapshot(ctx, root, path, since, store, limits, nil)
}

// MeasuredSnapshot reports the original size from the same read as the revision.
func MeasuredSnapshot(ctx context.Context, root *os.Root, path, since string, store cache.Store, limits condense.Limits, size *int64) (string, error) {
	if since != "" {
		if raw, e := hex.DecodeString(since); e != nil || len(raw) != sha256.Size || since != strings.ToLower(since) {
			return "", errors.New("since must be a lowercase 64-digit revision")
		}
	}
	data, err := ReadSource(ctx, root, path)
	if err != nil {
		return "", err
	}
	if size != nil {
		*size = int64(len(data))
	}
	text := string(data)
	if strings.Count(text, "\n") > 65535 {
		return "", errors.New("snapshot limit is 65535 newlines")
	}
	lines := split(text)
	ids := lineDigests(lines)
	current := revision(ids)
	key := func(id string) string { return cache.Key("snapshot-v1", root.Name(), path, id) }
	var encoded string
	// Compare complete, budget-valid wire representations. In particular,
	// a shorter edit list can still contain too many inserted lines.
	consider := func(s Snapshot) {
		if s.Full != nil && len(lines) > limits.Lines {
			return
		}
		count := 0
		for _, e := range s.Edits {
			count += strings.Count(e.Insert, "\n")
			if !strings.HasSuffix(e.Insert, "\n") {
				count++
			}
			if count > limits.Lines {
				return
			}
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(s); err != nil {
			return
		}
		candidate := strings.TrimSuffix(buf.String(), "\n")
		if (encoded == "" || len(candidate) < len(encoded)) && fits(candidate, limits) {
			encoded = candidate
		}
	}
	if since == current {
		consider(Snapshot{Revision: current, Unchanged: true})
	} else {
		if since != "" {
			if old, ok := previousLines(store, key(since), since); ok {
				verifiedChanges(old, ids, lines, func(edits []Edit) {
					consider(Snapshot{Revision: current, Base: since, Edits: edits})
				})
			}
		}
		if encoded == "" || len(text) < len(encoded) {
			consider(Snapshot{Revision: current, Full: &text})
		}
	}
	if encoded == "" {
		return "", ErrBudget
	}
	if err := storeLines(store, key(current), ids, len(data)); err != nil {
		return "", err
	}
	return encoded, nil
}

func lineDigests(lines []string) []digest {
	ids := make([]digest, len(lines))
	for i, line := range lines {
		ids[i] = sha256.Sum256([]byte(line))
	}
	return ids
}

func verifiedChanges(old, ids []digest, lines []string, consider func([]Edit)) {
	try := func(edits []Edit) {
		if len(edits) > 0 && exactChanges(old, ids, lines, edits) {
			consider(edits)
		}
	}
	greedy := changes(old, ids, lines)
	try(greedy)
	for _, e := range greedy {
		if e.Delete > 1 || strings.Count(strings.TrimSuffix(e.Insert, "\n"), "\n") > 0 {
			try(shortChanges(old, ids, lines))
			break
		}
	}
}

func storeLines(store cache.Store, key string, ids []digest, size int) error {
	raw := make([]byte, 0, len(ids)*sha256.Size)
	for _, id := range ids {
		raw = append(raw, id[:]...)
	}
	return store.Put(key, cache.Record{Text: base64.StdEncoding.EncodeToString(raw), Original: int64(size)})
}

// previousLines accepts only a complete line index matching the user's base.
func previousLines(store cache.Store, key, since string) ([]digest, bool) {
	record, ok := store.Get(key)
	if !ok || len(record.Text) > base64.StdEncoding.EncodedLen(65536*sha256.Size) {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(record.Text)
	if err != nil || len(raw)%sha256.Size != 0 {
		return nil, false
	}
	old := make([]digest, len(raw)/sha256.Size)
	for i := range old {
		copy(old[i][:], raw[i*sha256.Size:])
	}
	return old, revision(old) == since
}

// Locate equal lines monotonically. Ambiguous repetitions can enlarge a
// replacement but never remove a change. No quadratic edit matrix is needed.
func changes(old, now []digest, lines []string) []Edit {
	endOld, endNew := len(old), len(now)
	for endOld > 0 && endNew > 0 && old[endOld-1] == now[endNew-1] {
		endOld--
		endNew--
	}
	pos := map[digest]int{}
	for i, d := range old[:endOld] {
		if _, ok := pos[d]; ok {
			pos[d] = -1
		} else {
			pos[d] = i
		}
	}
	var edits []Edit
	a, b := 0, 0
	emit := func(i, j int) {
		if a != i || b != j {
			edits = append(edits, Edit{a + 1, i - a, strings.Join(lines[b:j], "")})
		}
		a, b = i+1, j+1
	}
	for j, d := range now[:endNew] {
		if a < endOld && old[a] == d {
			emit(a, j)
			continue
		}
		if i, ok := pos[d]; ok && i >= a {
			emit(i, j)
		}
	}
	emit(endOld, endNew)
	return edits
}
