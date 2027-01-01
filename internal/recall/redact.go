package recall

import (
	"bytes"
	"strings"
	"tokensaver/internal/lazyre"
)

// Redaction runs line by line and never adds or removes a line, so --head,
// --tail and --grep address the same lines as in the raw output. A line with
// no credential shape is stored byte-for-byte.

const redacted = "[redacted]"

// tokenAlt is the alternation of credential shapes tokensaver recognizes:
// API keys, tokens and JWTs.
const tokenAlt = `sk-[A-Za-z0-9_-]{16,}` +
	`|(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}` +
	`|github_pat_[A-Za-z0-9_]{20,}` +
	`|AKIA[0-9A-Z]{16}` +
	`|xox[baprs]-[A-Za-z0-9-]{10,}` +
	`|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`

var (
	wholeToken = lazyre.New(`^(?:` + tokenAlt + `)$`)
	// kvToken matches a KEY=value pair whose value is a credential.
	kvToken = lazyre.New(`([A-Za-z0-9_.-]+=)(` + tokenAlt + `)`)
	// bareToken matches a credential standing alone in text.
	bareToken = lazyre.New(`\b(` + tokenAlt + `)\b`)
	// urlPassword matches the password position of a URL's userinfo: it runs
	// to the last @ before the path. After its first @, a quote or angle
	// bracket ends it, so a later email address is left alone.
	urlPassword = lazyre.New("(://[^:/?#\\s\"'`\\[]*:)([^/\\s@]*(?:@[^/\\s@\"'`<>]*)*)@")
	// portThenText is a port number followed by what cannot continue a host.
	// A password can look the same, see portNotPassword.
	portThenText = lazyre.New("^[0-9]{1,5}([?#\"'`<>])")

	// authHeader matches a credential header name up to the start of its
	// value, in wire, JSON, env and Go map forms.
	authHeader = lazyre.New(`(?i)(proxy-authorization|authorization|x-api-key)(?:\\?["'])?[ \t]*[:=][ \t]*\[?(?:\\?["'])?`)

	pemBegin = lazyre.New(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	pemEnd   = lazyre.New(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	// pemLong finds the base64 body at the end of a line, whatever prefix a
	// logger or grep put before it.
	pemLong   = lazyre.New(`(?:^|[\s:>|"'+-])([A-Za-z0-9+/]{16,}={0,2})(?:\\[rn])*["',+ \t\r]*$`)
	pemShort  = lazyre.New(`^[ \t]*([A-Za-z0-9+/]+={0,2})[ \t\r]*$`)
	pemHeader = lazyre.New(`^[ \t]*(?:(?:Proc-Type|DEK-Info|Version|Comment):.*)?\r?$`)

	memberAccess = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)+$`)
)

// secretSuffixes end the name of a key whose value is a credential. A suffix
// match keeps max_tokens, token_count and password_file out.
var secretSuffixes = []string{
	"password", "passwd", "passphrase", "_pwd", "-pwd", "secret", "token",
	"apikey", "api_key", "api-key", "accesskey", "access_key", "access-key",
	"secretkey", "secret_key", "secret-key", "secret_key_base",
	"privatekey", "private_key", "private-key", "credential", "credentials",
}

// keywords are values that describe a secret field without holding one.
var keywords = map[string]bool{
	"nil": true, "null": true, "none": true, "true": true, "false": true,
	"undefined": true, "string": true, "str": true, "int": true, "bool": true,
	"required": true, "optional": true, "missing": true, "invalid": true,
	"empty": true, "expired": true, "incorrect": true, "mismatch": true,
}

var authSchemes = map[string]bool{
	"basic": true, "bearer": true, "token": true, "digest": true, "apikey": true,
	"api-key": true, "negotiate": true, "ntlm": true, "oauth": true, "jwt": true,
	"hoba": true, "mutual": true, "vapid": true, "aws4-hmac-sha256": true,
	"sso-key": true, "splunk": true, "bot": true, "key": true,
}

func secretName(k string) bool {
	k = strings.ToLower(k)
	for _, s := range secretSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}

// scanOverlap is how much scanned text a Scanner repeats before the next
// chunk, so that a private key block split between chunks is still seen. It
// is several times the size of a 4096-bit RSA key.
const scanOverlap = 16 << 10

// maxLine is how much of an unterminated line a Scanner holds before scanning
// it in pieces.
const maxLine = 4 * scanOverlap

// Scanner reports whether redaction would change a stream, holding only a
// bounded window of it. The zero value is ready to use.
type Scanner struct {
	buf   []byte
	found bool
}

// Write scans the complete lines received so far. It never fails.
func (s *Scanner) Write(p []byte) (int, error) {
	// A large write is taken in pieces, which bounds the buffer.
	for rest := p; len(rest) > 0 && !s.found; {
		n := min(len(rest), maxLine)
		s.add(rest[:n])
		rest = rest[n:]
	}
	return len(p), nil
}

func (s *Scanner) add(p []byte) {
	s.buf = append(s.buf, p...)
	end := bytes.LastIndexByte(s.buf, '\n') + 1
	if len(s.buf)-end >= maxLine {
		end = len(s.buf) // one very long line is scanned in pieces
	}
	if end == 0 {
		return
	}
	s.scan(s.buf[:end])
	from := max(0, end-scanOverlap)
	if n := bytes.IndexByte(s.buf[from:end], '\n'); from > 0 && n >= 0 && from+n+1 < end {
		from += n + 1 // start the window on a line boundary
	}
	s.buf = s.buf[:copy(s.buf, s.buf[from:])]
}

// Found scans what is left and reports whether any of the stream holds a
// credential.
func (s *Scanner) Found() bool {
	s.scan(s.buf)
	return s.found
}

func (s *Scanner) scan(b []byte) {
	s.found = s.found || !bytes.Equal(redactBody(b), b)
}

// VolatileLines reports one-based rows to leave out of an opt-in line
// index. Keep complete marked blocks out, including an unterminated tail.
// No redacted value is a substitute for the current output.
func VolatileLines(data []byte) ([]int, bool) {
	var skip []int
	// Feed the scanner in bulk. A write per row would repeatedly scan
	// its overlap window for thousands of short rows.
	kept := make([]byte, 0, len(data))
	var end []byte
	n := 0
	for line := range bytes.SplitAfterSeq(data, []byte{'\n'}) {
		if len(line) == 0 {
			break
		}
		n++
		if len(line) >= maxLine {
			return nil, false
		}
		// Treat even a quoted marker as the start of a possible block.
		// Only a matching standalone end can resume indexing.
		if bytes.Contains(line, []byte("-----BEGIN ")) {
			begin := pemBegin.FindIndex(line)
			if end != nil || begin == nil || bytes.Count(line, []byte("-----BEGIN ")) != 1 {
				return nil, false
			}
			end = bytes.Replace(line[begin[0]:begin[1]], []byte("BEGIN "), []byte("END "), 1)
		}
		if end != nil || bytes.Contains(line, []byte("-----END ")) || !bytes.Equal(line, redactBody(line)) {
			if bytes.Contains(line, []byte("-----END ")) {
				if !bytes.Equal(bytes.TrimSpace(line), end) {
					return nil, false
				}
				end = nil
			}
			skip = append(skip, n)
			if len(skip) > 2048 {
				return nil, false
			}
			continue
		}
		kept = append(kept, line...)
	}
	var scanner Scanner
	scanner.Write(kept)
	return skip, !scanner.Found() && (n == 0 || len(skip) < n)
}

// SensitiveArgs reports whether storing the command would require redaction.
func SensitiveArgs(argv []string) bool {
	for i, value := range redactArgs(argv) {
		if value != argv[i] {
			return true
		}
	}
	return false
}

// redactArgs applies the body rules to every argument and also covers the
// forms only argv has: "--password x" and a value containing spaces.
func redactArgs(argv []string) []string {
	out := make([]string, len(argv))
	hide := false
	for i, a := range argv {
		switch k, v, eq := strings.Cut(a, "="); {
		case hide && !strings.HasPrefix(a, "-"):
			out[i] = redacted
		case looksLikeToken(a):
			out[i] = redacted
		case eq && v != "" && !placeholder(v) && (looksLikeToken(v) || secretName(k) && !strings.ContainsAny(k, " \t:")):
			out[i] = k + "=" + redacted
		default:
			out[i] = string(redactBody([]byte(a)))
		}
		hide = strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && secretName(a)
	}
	return out
}

// looksLikeToken reports whether s matches one of the credential shapes.
func looksLikeToken(s string) bool {
	return wholeToken.MatchString(strings.Trim(s, `"'`))
}

// redactBody replaces credential values: private key blocks, credential
// headers, values of secret-named keys, URL passwords and known token shapes.
func redactBody(b []byte) []byte {
	// An ASCII-lowered copy keeps the offsets and lets cheap substring tests
	// skip the rules on almost every line.
	low := make([]byte, len(b))
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		low[i] = c
	}
	out := make([]byte, 0, len(b))
	inKey, ended, hidden := false, false, false
	lastEnd := bytes.LastIndex(b, []byte("-----END "))
	for start := 0; start < len(b); {
		end := len(b)
		if n := bytes.IndexByte(b[start:], '\n'); n >= 0 {
			end = start + n
		}
		line, lower := b[start:end], low[start:end]
		if inKey {
			switch {
			case bytes.Contains(line, []byte("-----END ")) && pemEnd.Match(line):
				inKey = false
			default:
				m := pemLong.FindSubmatchIndex(line)
				if m == nil && hidden {
					m = pemShort.FindSubmatchIndex(line)
				}
				if m != nil {
					line = splice(line, m[2], m[3])
					hidden = true
				} else if !ended && !pemHeader.Match(line) {
					// An unterminated block ends at the first line that is
					// not key material, such as source naming the marker.
					inKey = false
				}
			}
		}
		if bytes.Contains(line, []byte("-----BEGIN ")) {
			if m := pemBegin.FindIndex(line); m != nil {
				if e := pemEnd.FindIndex(line[m[1]:]); e != nil {
					if e[0] > 0 {
						line = splice(line, m[1], m[1]+e[0])
					}
				} else {
					inKey, ended, hidden = true, lastEnd > start, false
				}
			}
		}
		// The lowered copy no longer lines up with a rewritten line, so it
		// only selects the rules; each rule reads the line itself.
		out = append(out, redactLine(line, lower)...)
		if end < len(b) {
			out = append(out, '\n')
		}
		start = end + 1
	}
	return out
}

func splice(line []byte, from, to int) []byte {
	out := append([]byte(nil), line[:from]...)
	out = append(out, redacted...)
	return append(out, line[to:]...)
}

func containsAny(line []byte, subs ...string) bool {
	for _, s := range subs {
		if bytes.Contains(line, []byte(s)) {
			return true
		}
	}
	return false
}

func redactLine(line, lower []byte) []byte {
	if containsAny(lower, "authorization", "x-api-key") {
		line = redactHeaders(line)
	}
	if containsAny(lower, "pass", "secret", "token", "key", "pwd", "credential") {
		line = redactAssignments(line)
	}
	if containsAny(lower, "://") {
		line = redactURLs(line)
	}
	if containsAny(lower, "sk-", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "akia", "xox", "eyj") {
		line = kvToken.ReplaceAll(line, []byte("${1}"+redacted))
		line = bareToken.ReplaceAll(line, []byte(redacted))
	}
	return line
}

// redactURLs hides the password of every URL on the line.
func redactURLs(line []byte) []byte {
	matches := urlPassword.FindAllSubmatchIndex(line, -1)
	// Right to left, so earlier offsets stay valid.
	for i := len(matches) - 1; i >= 0; i-- {
		from, to := matches[i][4], matches[i][5]
		if to > from && !portNotPassword(line, matches[i][0], from, to) {
			line = splice(line, from, to)
		}
	}
	return line
}

// portNotPassword reports that line[from:to], the apparent password of the URL
// whose "://" is at sep, is a port followed by other text, as in
// http://host:80?to=a@b. u:12#abc@h reads both ways, so only positive evidence
// of a port keeps it: a query with a "=", a fragment after a host that looks
// like one, or the delimiter that closes the one opened before the URL.
func portNotPassword(line []byte, sep, from, to int) bool {
	m := portThenText.FindSubmatchIndex(line[from:to])
	if m == nil {
		return false
	}
	name := line[sep+len("://") : from-1]
	hostLike := string(name) == "localhost" || bytes.IndexByte(name, '.') >= 0
	switch c := line[from+m[2]]; c {
	case '?':
		return hostLike || bytes.IndexByte(line[from:to], '=') >= 0
	case '#':
		return hostLike
	default:
		k := sep
		for k > 0 && isKeyByte(line[k-1]) || k > 0 && line[k-1] == '+' {
			k--
		}
		if k == 0 {
			return false
		}
		switch open := line[k-1]; c {
		case '>':
			return open == '<'
		case '<':
			return open == '>'
		default:
			return open == c
		}
	}
}

// placeholder reports a value that stands for a secret: a variable reference,
// a template, a mask or an earlier redaction.
func placeholder(v string) bool {
	return v == "" || strings.ContainsRune("$<{[*%&(|>#", rune(v[0])) ||
		strings.Trim(v, "*xX.") == ""
}

// secretLooking separates a credential from a word of prose or an identifier.
func secretLooking(v string) bool {
	return len(v) >= 6 && strings.ContainsAny(v, "0123456789!@#$%^+=/~") &&
		strings.Trim(v, "0123456789") != "" && !strings.Contains(v, "://") &&
		!strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "./") &&
		!strings.HasPrefix(v, "../") && !strings.HasPrefix(v, "~/")
}

// redactHeaders hides the credential of Authorization, Proxy-Authorization
// and x-api-key values, keeping the header name and scheme.
func redactHeaders(line []byte) []byte {
	matches := authHeader.FindAllSubmatchIndex(line, -1)
	// Right to left, so earlier offsets stay valid.
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		from := m[1]
		to := len(line)
		if n := bytes.IndexAny(line[from:], "\"'`]\r"); n >= 0 {
			to = from + n
		}
		if to > from && line[to-1] == '\\' {
			to--
		}
		words := strings.Fields(string(line[from:to]))
		if len(words) == 0 || placeholder(words[0]) {
			continue
		}
		first := strings.TrimRight(words[0], ",;")
		apiKey := strings.EqualFold(string(line[m[2]:m[3]]), "x-api-key")
		scheme := strings.ToLower(first)
		switch {
		case len(words) > 1 && (scheme == "digest" || scheme == "aws4-hmac-sha256"):
			// Signatures spread over several quoted parameters.
			from += bytes.Index(line[from:], []byte(first)) + len(first) + 1
			to = len(bytes.TrimRight(line, "\r'"))
		case len(words) == 1:
			if len(first) < 4 || keywords[strings.ToLower(first)] ||
				!apiKey && !secretLooking(first) && len(first) < 16 {
				continue
			}
		case authSchemes[scheme]:
			cred := words[1]
			if placeholder(cred) || strings.EqualFold(cred, "token") ||
				len(words) > 2 && !secretLooking(cred) && len(cred) < 20 && !strings.Contains(cred, "=") {
				continue
			}
			from += bytes.Index(line[from:to], []byte(first)) + len(first)
			for from < to && (line[from] == ' ' || line[from] == '\t') {
				from++
			}
			if n := bytes.IndexAny(line[from:to], " \t,;"); n >= 0 {
				to = from + n
			}
		default:
			if len(words) != 2 || !secretLooking(words[1]) || !secretLooking(first) && strings.HasSuffix(first, ":") {
				continue
			}
			from += bytes.Index(line[from:to], []byte(words[1]))
			to = from + len(words[1])
		}
		if len(words) == 1 {
			from += bytes.Index(line[from:to], []byte(first))
			to = from + len(first)
		}
		line = splice(line, from, to)
	}
	return line
}

func isKeyByte(c byte) bool {
	return c == '_' || c == '-' || c == '.' ||
		'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// redactAssignments hides the value of secret-named keys written with =, :,
// := or =>, including JSON and YAML forms. It scans for separators, which is
// much faster than a regular expression with a variable-length key.
func redactAssignments(line []byte) []byte {
	for i := 0; i < len(line); i++ {
		sep := line[i]
		if sep != '=' && sep != ':' {
			continue
		}
		width := 1
		if i+1 < len(line) {
			switch next := line[i+1]; {
			case sep == ':' && next == '=', sep == '=' && next == '>':
				width = 2
			case next == '=' || next == ':' || next == '~':
				i++ // a comparison or a path operator
				continue
			}
		}
		k := i
		for k > 0 && (line[k-1] == ' ' || line[k-1] == '\t') {
			k--
		}
		spaced := k != i
		if k > 0 && (line[k-1] == '"' || line[k-1] == '\'') {
			k--
			if k > 0 && line[k-1] == '\\' {
				k--
			}
		}
		keyEnd := k
		for k > 0 && isKeyByte(line[k-1]) {
			k--
		}
		key := string(line[k:keyEnd])
		if !secretName(key) {
			continue
		}
		from := i + width
		for from < len(line) && (line[from] == ' ' || line[from] == '\t') {
			from, spaced = from+1, true
		}
		from, to := valueSpan(line, k, key, from, string(line[i:i+width]), spaced)
		if to > from {
			line = splice(line, from, to)
			i = from + len(redacted) - 1
		}
	}
	return line
}

// valueSpan returns the bytes of the value to hide, or an empty span.
func valueSpan(line []byte, keyStart int, key string, from int, sep string, spaced bool) (int, int) {
	rest := string(line[from:])
	quote := ""
	for _, q := range []string{`\"`, `\'`, `"`, `'`, "`"} {
		if strings.HasPrefix(rest, q) {
			quote = q
			break
		}
	}
	if quote != "" {
		from += len(quote)
		rest = rest[len(quote):]
		n := strings.Index(rest, quote)
		for n > 0 && len(quote) == 1 && rest[n-1] == '\\' {
			next := strings.Index(rest[n+1:], quote)
			if next < 0 {
				n = -1
				break
			}
			n += next + 1
		}
		if n >= 0 {
			rest = rest[:n]
		}
		// A leading space or operator means the quote closed an earlier
		// string, as in "token: " + value.
		if placeholder(rest) || strings.ContainsRune(" \t+,);:", rune(rest[0])) ||
			strings.HasPrefix(rest, "-----BEGIN") && n < 0 ||
			strings.IndexFunc(rest, func(r rune) bool { return isKeyByte(byte(r)) && r != '.' && r != '-' && r != '_' }) < 0 {
			return 0, 0
		}
		return from, from + len(rest)
	}
	// An unquoted value after := is an expression in source code.
	if sep == ":=" {
		return 0, 0
	}
	stop := " \t\r\"'`"
	if keyStart > 0 && (line[keyStart-1] == '?' || line[keyStart-1] == '&') {
		stop += "&"
	}
	v := rest
	if n := strings.IndexAny(v, stop); n >= 0 {
		v = v[:n]
	}
	if n := strings.IndexByte(v, ';'); n >= 0 && strings.Contains(v[n:], "=") {
		v = v[:n] // the next field of a connection string
	}
	v = strings.TrimRight(v, ",;)}]")
	if placeholder(v) || strings.ContainsAny(v, "([") || keywords[strings.ToLower(v)] ||
		memberAccess.MatchString(v) || secretName(v) && strings.HasSuffix(strings.ToLower(key), strings.ToLower(v)) ||
		len(v) < 4 && strings.Trim(v, "0123456789") == "" {
		return 0, 0
	}
	if sep == ":" || spaced {
		// Code, YAML and logs: the value must be the last thing on the line.
		tail := strings.TrimLeft(rest[len(v):], " \t\r,;}]")
		if tail != "" && tail[0] != '#' {
			return 0, 0
		}
		lead := strings.TrimLeft(string(line[:keyStart]), " \t-{\"'")
		field := lead == "" || lead == "export "
		k := strings.ToLower(key)
		named := key == strings.ToUpper(key) || strings.HasSuffix(k, "password") || strings.HasSuffix(k, "passwd")
		if !(field && named) && !secretLooking(v) {
			return 0, 0
		}
	}
	return from, from + len(v)
}
