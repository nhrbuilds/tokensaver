package run

import (
	"bytes"
	"math/rand"
	"testing"
)

// Arbitrary text encodings and control bytes must survive the runner's
// lossless path byte for byte and never panic.
func TestCorrectnessRunnerEncodingRoundTrip(t *testing.T) {
	payloads := []struct {
		name string
		unit []byte
	}{
		{"invalid-utf8", []byte("bad \xff\xfe\xfd utf8\n")},
		{"bom", []byte("\xef\xbb\xbfbom line\n")},
		{"combining-marks", []byte("e\u0301\u0302 A\u030a n\u0303\n")},
		{"cjk", []byte("\u6f22\u5b57 \u65e5\u672c\u8a9e \ud55c\uad6d\uc5b4\n")},
		{"emoji", []byte("\U0001f642 \U0001f375 \U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466\n")},
		{"crlf", []byte("one\r\ntwo\r\n")},
		{"lone-cr", []byte("a\rb\rc\r")},
		{"nul", []byte("a\x00b\x00c\n")},
		{"ansi", []byte("\x1b[31mred\x1b[0m\n")},
	}
	for _, p := range payloads {
		t.Run(p.name, func(t *testing.T) {
			data := bytes.Repeat(p.unit, 8)
			if len(data) <= rawThreshold {
				data = bytes.Repeat(p.unit, rawThreshold/len(p.unit)+2)
			}
			o, out, _ := testOptions(t)
			s, err := o.Replay([]string{"ls"}, data, 0)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.Bytes(), data) {
				t.Fatalf("runner changed bytes: got %d want %d", out.Len(), len(data))
			}
			if s.Original != int64(len(data)) || s.Returned != int64(len(data)) || s.Stored || s.Filter != "generic" {
				t.Fatalf("summary %+v", s)
			}
			if s.Evidence.Truncated || !s.Evidence.Complete || !s.Evidence.Exact {
				t.Fatalf("lossless evidence %+v", s.Evidence)
			}
		})
	}
}

func TestCorrectnessRunnerRandomBytesRoundTrip(t *testing.T) {
	o, out, _ := testOptions(t)
	rng := rand.New(rand.NewSource(314159))
	for iter := 0; iter < 30; iter++ {
		data := make([]byte, rawThreshold+1+rng.Intn(2000))
		for i := range data {
			data[i] = byte(rng.Intn(256))
		}
		out.Reset()
		s, err := o.Replay([]string{"ls"}, data, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), data) {
			t.Fatalf("iter %d: runner changed random bytes", iter)
		}
		if s.Evidence.Exact != true || s.Evidence.Truncated {
			t.Fatalf("iter %d: evidence %+v", iter, s.Evidence)
		}
	}
}
