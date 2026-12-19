package provider

import (
	"context"
	"io"
	"net/http"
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

func TestModelListLocalOnly(t *testing.T) {
	if _, err := Models(context.Background(), OpenAI, "https://example.invalid/v1", true); err == nil {
		t.Fatal("allowed remote lookup in local mode")
	}
}
