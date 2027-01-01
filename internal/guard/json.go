package guard

import (
	"bytes"
	"encoding/json"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// ValidJSON rejects malformed Unicode in JSON before a client silently
// repairs data. Keep actual replacement characters and escaped backslashes.
func ValidJSON(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	return bytes.IndexByte(raw, '\\') < 0 || pairedSurrogates(raw)
}

// encoding/json silently replaces lone UTF-16 surrogates with U+FFFD.
// Check escapes in the already syntax-checked JSON so a literal U+FFFD
// in source or a proposal can round-trip without allowing silent repairs.
func pairedSurrogates(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue // includes an escaped backslash
		}
		code, _ := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		i += 4
		if !utf16.IsSurrogate(rune(code)) {
			continue
		}
		if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
			return false
		}
		low, _ := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if utf16.DecodeRune(rune(code), rune(low)) == utf8.RuneError {
			return false
		}
		i += 6
	}
	return true
}
