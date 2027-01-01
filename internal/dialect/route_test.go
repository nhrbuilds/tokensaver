package dialect

import (
	"strings"
	"testing"
)

func TestReplaceModelPreservesOtherBytes(t *testing.T) {
	for _, provider := range []string{"anthropic", "openai"} {
		input := "{\n  \"model\": \"old-model\",\n  \"messages\": [],\n  \"cache_control\": {\"type\":\"ephemeral\"}\n}"
		got, err := ReplaceModel(provider, []byte(input), "new-model")
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(input, `"old-model"`, `"new-model"`, 1)
		if string(got) != want {
			t.Fatalf("provider %s got %s want %s", provider, got, want)
		}
	}
}

func TestReplaceModelRejectsUnsafeRequests(t *testing.T) {
	for _, input := range []string{`{"messages":[]}`, `{"model":`, `{"model":42}`} {
		if _, err := ReplaceModel("anthropic", []byte(input), "new-model"); err == nil {
			t.Fatalf("expected error for %s", input)
		}
	}
	if _, err := ReplaceModel("anthropic", []byte(`{"model":"old"}`), ""); err == nil {
		t.Fatal("expected empty model error")
	}
}
