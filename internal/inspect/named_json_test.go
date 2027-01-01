package inspect

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestIncludeNamedJSONKeys(t *testing.T) {
	raw := []byte(`{"service":{"port":8080,"nested":1},"service.port":2,"debug":true,"Debug":false,"deb":3,"\u0061/b~c":4,"~1":5}`)
	for _, test := range []struct {
		name        string
		words, want []string
	}{
		{"no names", nil, []string{"/service/port"}},
		{"dotted only", []string{"service.port", "nested"}, []string{"/service/port"}},
		{"ordinary key", []string{"service.port", "and", "debug", "debug"}, []string{"/service/port", "/debug"}},
		{"explicit parent", []string{"service.port", "service"}, []string{"/service/port", "/service"}},
		{"escape", []string{"a/b~c", "~1"}, []string{"/service/port", "/a~1b~0c", "/~01"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := IncludeNamedJSONKeys(t.Context(), raw, []string{"/service/port", "/service/port"}, test.words)
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("got %q, %v, want %q", got, err, test.want)
			}
			for _, pointer := range got {
				if _, err := SelectJSON(t.Context(), raw, []string{pointer}, budget); err != nil {
					t.Fatalf("%q: %v", pointer, err)
				}
			}
		})
	}
}

func TestIncludeNamedJSONKeysPreservesSelectionErrors(t *testing.T) {
	raw := []byte(`{"service":{},"debug":true,"debug":false}`)
	got, err := IncludeNamedJSONKeys(t.Context(), raw, []string{"/service/port", "/service"}, []string{"service", "debug"})
	if err != nil || !slices.Equal(got, []string{"/service/port", "/service", "/debug"}) {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, pointer := range []string{"/service/port", "/debug"} {
		if _, err := SelectJSON(t.Context(), raw, []string{pointer}, budget); err == nil {
			t.Fatalf("accepted missing or ambiguous pointer %q", pointer)
		}
	}
}

func TestIncludeNamedJSONKeysLimits(t *testing.T) {
	raw := []byte(`{"debug":true}`)
	pointers := []string{"/a", "/b", "/c", "/d", "/e", "/f", "/g", "/h"}
	if got, err := IncludeNamedJSONKeys(t.Context(), raw, pointers, []string{"debug"}); err == nil || got != nil {
		t.Fatalf("accepted ninth pointer: %q, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := IncludeNamedJSONKeys(ctx, raw, pointers, nil); !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("canceled request: %q, %v", got, err)
	}
}
