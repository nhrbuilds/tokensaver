package inspect

import (
	"context"
	"errors"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

func TestSettingValues(t *testing.T) {
	limits := condense.Limits{Chars: 200, Lines: 2}
	for _, tc := range []struct{ ext, raw, pointer, want string }{
		{"json", "{\"a/\": [9007199254740993]}", "/a~1/0", "9007199254740993"},
		{"json", "{\"key\":1.02100e-32}", "/key", "1.02100e-32"},
		{"json", "{\"key\":null}", "/key", "null"},
		{"yaml", "colors: [blue, false, null]\n", "/colors/1", "false"},
		{"yml", "a: '0123'", "/a", "\"0123\""},
		{"yml", "a: 1.25", "/a", "1.25"},
		{"yml", "a: null", "/a", "null"},
		{"yml", "a: |\n  one\n  two\n", "/a", "\"one\\ntwo\\n\""},
		{"toml", "[[m]]\nx=0x10\n[[m]]\nx=3\n", "/m/0/x", "16"},
		{"toml", "m=[{x=false},{x=true}]", "/m/1/x", "true"},
		{"toml", "'x~'=[1,2,'a']", "/x~0/2", "\"a\""},
		{"ini", "[cache]\r\n; skip\r\nttl = 0017\r\n", "/cache/ttl", "\"0017\""},
		{"ini", "[a]\nname=🎵 = yes \n", "/a/name", "\"🎵 = yes\""},
		{"ini", "[a]\nname=\n", "/a/name", "\"\""},
	} {
		got, err := SettingValues(t.Context(), "a."+tc.ext, []byte(tc.raw), []string{tc.pointer}, limits)
		if err != nil || len(got) != 1 || got[0] != tc.want {
			t.Errorf("%+v gave %q %v", tc, got, err)
		}
	}
}

func TestSettingValuesRejectAmbiguity(t *testing.T) {
	limits := condense.Limits{Chars: 80, Lines: 3}
	for _, tc := range []struct{ ext, raw, pointer string }{
		{"json", "{\"a\":{},\"b\":1}", "/a"},
		{"json", "{\"a\":[1]}", "/a"},
		{"json", "{\"a\":1,\"\\u0061\":2}", "/a"},
		{"json", "{\"a\":\"\\u202e\"}", "/a"},
		{"json", "{\"a\":\"\\ud800\"}", "/a"},
		{"toml", "a=1.25", "/a"},
		{"toml", "a=1979-05-27", "/a"},
		{"toml", "a=[true]", "/a/00"},
		{"toml", "a=1\na=2", "/a"},
		{"yaml", "a: 0123", "/a"},
		{"yaml", "a: 2024-03-01", "/a"},
		{"yaml", "a: false\na: true", "/a"},
		{"yaml", "a: true\n---\nb: 1", "/a"},
		{"yaml", "a: {b: true}", "/a"},
		{"yaml", "a: &a hi\nb: *a", "/b"},
		{"yaml", "a: [blue]", "/a/00"},
		{"ini", "[cache]\nttl=12\nTTL=other", "/cache/ttl"},
		{"ini", "[cache]\nttl=12\n[CACHE]\ny=1", "/cache/ttl"},
		{"ini", "[cache]\nttl=ok\n continuation", "/cache/ttl"},
		{"ini", "[cache]\nttl=12 ;comment", "/cache/ttl"},
		{"ini", "[cache]\nttl=%(timeout)s", "/cache/ttl"},
		{"ini", "[cache]\nttl=\"12\"", "/cache/ttl"},
		{"ini", "[DEFAULT]\nttl=12", "/DEFAULT/ttl"},
		{"ini", "[cache]\nttl=1", "/cache/TTL"},
		{"ini", "[cache]\nttl=1", "/cache/~2"},
		{"xml", "<a>1</a>", "/a"},
	} {
		if got, err := SettingValues(t.Context(), "a."+tc.ext, []byte(tc.raw), []string{tc.pointer}, limits); err == nil || got != nil {
			t.Errorf("%+v gave %q %v", tc, got, err)
		}
	}
	if _, err := SettingValues(t.Context(), "a.toml", []byte("a=1\n#"+strings.Repeat("x", 512<<10)), []string{"/a"}, limits); err == nil {
		t.Fatal("oversized document")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SettingValues(ctx, "a.ini", nil, []string{"/a"}, limits); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
