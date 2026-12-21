package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEndpointToken(t *testing.T) {
	t.Setenv("TOOLAZY_API_KEY", "")
	const dummy = "dummy-token-for-test"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+dummy {
			t.Error("missing token")
		}
		http.Error(w, "invalid credential: "+dummy, 401)
	}))
	defer s.Close()
	previous := SavedToken
	defer func() { SavedToken = previous }()
	SavedToken = func(address string) (string, error) {
		if address == s.URL+"/v1" {
			return dummy, nil
		}
		return "", nil
	}
	chat, err := New(OpenAI, s.URL+"/v1/", "example", "", new(int))
	if err != nil {
		t.Fatal(err)
	}
	_, err = chat.(*openAIChat).server.post(context.Background(), map[string]any{})
	if err == nil || strings.Contains(err.Error(), dummy) {
		t.Error("expected redacted error")
	}
	for _, base := range []string{s.URL + "/other", OpenAIURL} {
		other, err := New(OpenAI, base, "example", "", new(int))
		if err != nil || other.(*openAIChat).server.header.Get("Authorization") != "" {
			t.Error("token crossed endpoints")
		}
	}
	for _, base := range []string{"http://example.org", "https://name:pass@example.org", "https://example.org?key=dummy", "https://example.org#token"} {
		if TokenAddress(base) != "" {
			t.Error("accepted unsafe endpoint")
		}
	}
}
