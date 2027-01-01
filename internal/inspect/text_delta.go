package inspect

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// DeltaBase validates the wire tag and returns its line index revision.
func DeltaBase(since string) (string, bool) {
	return parseBase(since, "delta")
}

func parseBase(since, prefix string) (string, bool) {
	if since == prefix {
		return "", true
	}
	tag, ok := strings.CutPrefix(since, prefix+":")
	if !ok || len(tag) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(tag)
	if err != nil || len(raw) != sha256.Size {
		return "", false
	}
	return hex.EncodeToString(raw), true
}

// TextDelta compares a complete fresh rendering with a caller-retained one.
// Only line digests are stored. A missing or invalid base forces a full reply.
func TextDelta(text, since, scope string, store cache.Store, limits condense.Limits) (string, error) {
	base, ok := DeltaBase(since)
	if !ok {
		return "", errors.New("expected delta or a returned delta tag")
	}
	return indexedReply(text, base, "delta", scope, store, limits)
}

// LineBase is separate from DeltaBase. A tag for a partially indexed
// stream must never be interpreted as a revision of every output byte.
func LineBase(since string) (string, bool) {
	return parseBase(since, "lines")
}

// LineDelta compares raw command output, excluding volatile rows from
// both the persisted index and the reuse decision. They always travel
// verbatim in the new response even if their positions did not change.
func LineDelta(text, since, scope string, store cache.Store) (string, error) {
	base, ok := LineBase(since)
	if !ok || strings.IndexByte(text, 0) >= 0 {
		return "", errors.New("invalid lines request or binary output")
	}
	return indexedReply(text, base, "lines", scope, store, condense.Limits{Chars: 262144, Lines: 10000})
}

func indexedReply(text, base, mode, scope string, store cache.Store, limits condense.Limits) (string, error) {
	if !utf8.ValidString(text) {
		return "", errors.New("delta requires UTF-8 text")
	}
	if !fits(text, limits) || strings.Count(text, "\n") > 65535 {
		return "", ErrBudget
	}
	lines := split(text)
	size := len(text)
	var ids []digest
	var suffix string
	if mode == "lines" {
		var err error
		ids, suffix, size, err = rawIndex(text, lines)
		if err != nil {
			return "", err
		}
	} else {
		ids = lineDigests(lines)
	}
	current := revision(ids)
	raw, _ := hex.DecodeString(current)
	tag := mode + ":" + base64.RawURLEncoding.EncodeToString(raw)
	// Retain a single index per selector. Concurrent requests can displace
	// the base, but cannot substitute another revision for it.
	key := cache.Key("text-"+mode+"-v1", scope)
	end := suffix + "\n"
	reply := tag + " full" + end + text
	if mode == "lines" {
		if body, ok := prefixBlocks(text); ok && strings.Count(body, "\n")+1 < limits.Lines {
			reply = tag + " blocks" + end + body
		}
	}
	if base != "" {
		if old, found := previousLines(store, key, base); found {
			if base == current && suffix == "" {
				reply = mode + " unchanged\n"
			} else {
				// Use distinct sentinels for omitted old and new rows.
				// Neither can match a retained digest. exactChanges then
				// requires every volatile row to be a literal insertion.
				if mode == "lines" {
					for i, id := range old {
						if id == (digest{}) {
							old[i] = digest{1}
						}
					}
				}
				verifiedChanges(old, ids, lines, func(edits []Edit) {
					data, err := encodeEdits(edits)
					if err != nil {
						return
					}
					patch := tag + " edits" + end + data
					if fits(patch, limits) && (len(patch) < len(reply) || !fits(reply, limits)) {
						reply = patch
					}
					if mode == "lines" {
						if grouped, ok := groupedEdits(edits); ok {
							candidate := tag + " grouped" + end + grouped
							if fits(candidate, limits) && (len(candidate) < len(reply) || !fits(reply, limits)) {
								reply = candidate
							}
						}
					}
				})
			}
		}
	}
	if !fits(reply, limits) {
		return "", ErrBudget
	}
	if err := storeLines(store, key, ids, size); err != nil {
		return "", err
	}
	return reply, nil
}

// Keep one-based coordinates from the old rendering. The tuples omit repeated
// field names, and source operators such as < and & need no HTML escaping.
func encodeEdits(edits []Edit) (string, error) {
	tuples := make([][3]any, len(edits))
	for i, e := range edits {
		tuples[i] = [3]any{e.At, e.Delete, e.Insert}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tuples); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
