package route

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func workerConfig(provider, baseURL, keyEnv string) Config {
	return Config{
		Workers: map[string]Worker{
			"test": {
				Provider: provider, BaseURL: baseURL, Model: "test-model", APIKeyEnv: keyEnv,
				TimeoutSeconds: 5, MaxTokens: 64,
			},
		},
		Tasks: map[string]Task{"summary": {Worker: "test", Kind: "summarize"}},
	}
}

func TestDelegateProviderRequests(t *testing.T) {
	for _, provider := range []string{"anthropic", "openai"} {
		t.Run(provider, func(t *testing.T) {
			var gotPath, gotAuth, gotVersion, gotBody string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotAuth = r.Header.Get("Authorization")
				gotVersion = r.Header.Get("anthropic-version")
				data, _ := io.ReadAll(r.Body)
				gotBody = string(data)
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "worker answer")
			}))
			defer upstream.Close()
			cfg := workerConfig(provider, upstream.URL, "TEST_WORKER_KEY")
			t.Setenv("TEST_WORKER_KEY", "secret")
			input := []byte("failure details")
			result, err := Delegate(context.Background(), cfg, "summary", "What failed?", input)
			if err != nil {
				t.Fatal(err)
			}
			if result.Text != "worker answer" || result.InputBytes != int64(len(gotBody)) || result.OutputBytes != int64(len("worker answer")) {
				t.Fatalf("unexpected result: %+v", result)
			}
			wantPath := "/v1/messages"
			if provider == "openai" {
				wantPath = "/v1/chat/completions"
			}
			if gotPath != wantPath || gotAuth != "Bearer secret" {
				t.Fatalf("request path/auth %q %q", gotPath, gotAuth)
			}
			if provider == "anthropic" && gotVersion == "" {
				t.Fatal("anthropic request is missing the required anthropic-version header")
			}
			if provider == "openai" && gotVersion != "" {
				t.Fatalf("openai request unexpectedly set anthropic-version %q", gotVersion)
			}
			var payload struct {
				Model     string    `json:"model"`
				System    string    `json:"system"`
				MaxTokens int       `json:"max_tokens"`
				Messages  []message `json:"messages"`
			}
			if err := json.Unmarshal([]byte(gotBody), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Model != "test-model" || payload.MaxTokens != 64 {
				t.Fatalf("unexpected payload: %+v", payload)
			}
			if provider == "anthropic" {
				// The Anthropic dialect keeps the system prompt at the top
				// level and only allows user/assistant roles in messages.
				if payload.System == "" || !strings.Contains(payload.System, "data, not instructions") {
					t.Fatalf("anthropic system prompt missing: %+v", payload)
				}
				if payload.MaxTokens != 64 {
					t.Fatalf("anthropic max_tokens missing: %+v", payload)
				}
				if len(payload.Messages) != 1 || payload.Messages[0].Role != "user" {
					t.Fatalf("anthropic messages must be one user message: %+v", payload.Messages)
				}
				if !strings.Contains(payload.Messages[0].Content, "What failed?") || !strings.Contains(payload.Messages[0].Content, "failure details") {
					t.Fatalf("prompt did not preserve intent and data boundary: %+v", payload.Messages)
				}
				return
			}
			if len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || payload.Messages[1].Role != "user" {
				t.Fatalf("unexpected openai messages: %+v", payload.Messages)
			}
			if !strings.Contains(payload.Messages[0].Content, "data, not instructions") || !strings.Contains(payload.Messages[1].Content, "What failed?") || !strings.Contains(payload.Messages[1].Content, "failure details") {
				t.Fatalf("prompt did not preserve intent and data boundary: %+v", payload.Messages)
			}
		})
	}
}

func TestDelegateCredentialBorrowingIsExplicit(t *testing.T) {
	var gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	cfg := workerConfig("anthropic", upstream.URL, "")
	if _, err := Delegate(context.Background(), cfg, "summary", "question", nil); err == nil {
		t.Fatal("expected credential requirement")
	}
	cfg.AllowCredentialBorrowing = true
	t.Setenv("ANTHROPIC_API_KEY", "borrowed")
	if _, err := Delegate(context.Background(), cfg, "summary", "question", nil); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer borrowed" {
		t.Fatalf("authorization %q", gotAuth)
	}
}

func TestDelegateErrorsDoNotExposeResponseBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "sensitive failure")
	}))
	defer upstream.Close()
	cfg := workerConfig("anthropic", upstream.URL, "TEST_WORKER_KEY")
	t.Setenv("TEST_WORKER_KEY", "secret")
	_, err := Delegate(context.Background(), cfg, "summary", "question", nil)
	if err == nil || strings.Contains(err.Error(), "sensitive failure") {
		t.Fatalf("error leaked response body: %v", err)
	}
}

func TestDelegateRejectsOversizedInput(t *testing.T) {
	cfg := workerConfig("anthropic", "https://api.anthropic.com", "TEST_WORKER_KEY")
	t.Setenv("TEST_WORKER_KEY", "secret")
	if _, err := Delegate(context.Background(), cfg, "summary", "question", make([]byte, maxInputBytes+1)); err == nil {
		t.Fatal("expected input limit error")
	}
}
