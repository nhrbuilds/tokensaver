package server

import (
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
)

// Compare scalars by type, with no string to number conversion. Use exact
// decimals for numbers and preserve both spellings in the reply. The caller
// passes only previously validated JSON scalars.
func equalSettings(left, right string) (bool, error) {
	if left == right {
		return true, nil
	}
	if left[0] == '"' && right[0] == '"' {
		var a, b string
		if json.Unmarshal([]byte(left), &a) != nil || json.Unmarshal([]byte(right), &b) != nil {
			return false, errors.New("invalid string value")
		}
		return a == b, nil
	}
	number := func(s string) bool { return s[0] == '-' || (s[0] >= '0' && s[0] <= '9') }
	if !number(left) || !number(right) {
		return false, nil
	}
	// Bound conversions before constructing a power of ten. Returning an
	// error is preferable to guessing about extreme exponents.
	parse := func(s string) (*big.Rat, bool) {
		if len(s) > 1024 {
			return nil, false
		}
		if i := strings.IndexAny(s, "Ee"); i >= 0 {
			exp, err := strconv.Atoi(s[i+1:])
			if err != nil || exp < -4096 || exp > 4096 {
				return nil, false
			}
		}
		return new(big.Rat).SetString(s)
	}
	a, ok := parse(left)
	b, valid := parse(right)
	if !ok || !valid {
		return false, errors.New("numeric comparison exceeds precision limits, request values separately")
	}
	return a.Cmp(b) == 0, nil
}

func settingsReply(values []string, pairs []bool) (string, error) {
	var out strings.Builder
	out.WriteByte('[')
	for i := 0; i < len(values); i++ {
		if i > 0 {
			out.WriteByte(',')
		}
		if !pairs[i] {
			out.WriteString(values[i])
			continue
		}
		left, right := values[i], values[i+1]
		equal, err := equalSettings(left, right)
		if err != nil {
			return "", err
		}
		out.WriteString("{\"equal\":")
		out.WriteString(strconv.FormatBool(equal))
		out.WriteString(",\"left\":")
		out.WriteString(left)
		out.WriteString(",\"right\":")
		out.WriteString(right)
		out.WriteByte('}')
		i++
	}
	out.WriteString("]\n")
	return out.String(), nil
}
