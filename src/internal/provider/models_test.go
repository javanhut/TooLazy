package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type modelTransport func(*http.Request) (*http.Response, error)

func (f modelTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestModelList(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   []string
	}{
		{200, `{"data":[{"id":"z:latest"},{"id":"custom/a"},{"id":"z:latest"},{"id":"bad\nname"},{"id":" "}]}`, []string{"custom/a", "z:latest"}},
		{200, `{"data":[]}`, nil},
		{200, `not JSON`, nil},
		{404, `{"data":[{"id":"ignore"}]}`, nil},
	} {
		r := newRemote("https://example.invalid/v1/models", new(int))
		r.client.Transport = modelTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.Body != nil || req.URL.Path != "/v1/models" {
				t.Fatal("expected catalog lookup without a request body")
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		if got := r.listModels(context.Background()); !slices.Equal(got, tc.want) {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

// TestUnfitModels covers what Ollama lists but can't do the job.
func TestUnfitModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, map[string]string{
			"/v1/models": `{"data":[{"id":"good"},{"id":"voice"},{"id":"hears"},{"id":"chat"},{"id":"big:cloud"},{"id":"far"},{"id":"old"}]}`,
			"/api/tags": `{"models":[{"name":"good","capabilities":["tools","audio"]},{"name":"voice","capabilities":["speech"]},
				{"name":"hears","capabilities":["completion","tools","speech"]},{"name":"chat","capabilities":["completion"]},
				{"name":"big:cloud","capabilities":["tools"]},{"name":"far","remote_host":"https://x.test","capabilities":["tools"]},{"name":"old"}]}`,
		}[r.URL.Path])
	}))
	defer server.Close()
	for local, want := range map[bool][]string{true: {"good", "old"}, false: {"big:cloud", "far", "good", "old"}} {
		if got, err := Models(context.Background(), OpenAI, server.URL+"/v1", local); err != nil || !slices.Equal(got, want) {
			t.Errorf("local %v: got %q, %v", local, got, err)
		}
	}
}

func TestCheckKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("X-Api-Key") != "good" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	for key, want := range map[string]string{
		"good": "", "bad": "didn't accept", "sk-ant-oat01-x": "sign-in token", "two words": "isn't an API key", "a\nb": "isn't an API key",
	} {
		err := checkKey(context.Background(), server.URL, key)
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", key, err)
		}
	}
	server.Close()
	if err := checkKey(context.Background(), server.URL, "good"); err != nil {
		t.Errorf("no connection says nothing about the key: %v", err)
	}
}

func TestModelListLocalOnly(t *testing.T) {
	if _, err := Models(context.Background(), OpenAI, "https://example.invalid/v1", true); err == nil {
		t.Fatal("allowed remote lookup in local mode")
	}
}
