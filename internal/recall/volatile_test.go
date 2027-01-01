package recall

import (
	"slices"
	"strings"
	"testing"
)

func TestVolatileLines(t *testing.T) {
	begin, end := sampleKeyBegin+"\n", "-----END PRIVATE KEY-----\n"
	for _, tc := range []struct {
		text string
		want []int
	}{
		{"ok\n", nil},
		{"x\npassword=synthetic-test-value\nz\n", []int{2}},
		{"x\n" + begin + "anything\n\n" + end + "after", []int{2, 3, 4, 5}},
		{"ok\n" + begin + "tail1\ntail2", []int{2, 3, 4}},
		{"ok\nAuthorization: Bearer sample-placeholder-123\r\nafter", []int{2}},
	} {
		if got, ok := VolatileLines([]byte(tc.text)); !ok || !slices.Equal(got, tc.want) {
			t.Fatalf("got %v %t want %v", got, ok, tc.want)
		}
	}
	for _, data := range []string{
		"password=synthetic-test-value", "ok\n" + end, "ok\n" + begin + begin,
		"ok\n" + begin + "-----END RSA PRIVATE KEY-----\n", "ok\n" + strings.Repeat("x", maxLine),
		"ok\n" + begin + strings.Repeat("tail\n", 2048),
	} {
		if _, ok := VolatileLines([]byte(data)); ok {
			t.Fatal("unsafe input accepted")
		}
	}
}
