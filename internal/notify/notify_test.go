package notify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSendPostsALoopbackEvent(t *testing.T) {
	var got Event
	var token, contentType, agent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token = r.Header.Get("Authorization")
		contentType = r.Header.Get("Content-Type")
		agent = r.Header.Get("User-Agent")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv(URLEnv, server.URL)
	t.Setenv(TokenEnv, "test-token")
	root := filepath.Join(t.TempDir(), "demo")
	if err := Send(root, Event{Event: "note", Notes: 3, Text: "remember this"}); err != nil {
		t.Fatal(err)
	}
	if got.Event != "note" || got.Notes != 3 || got.Text != "remember this" {
		t.Fatalf("event = %+v", got)
	}
	if got.Project != "demo" {
		t.Fatalf("project = %q; the payload must not contain the full path", got.Project)
	}
	if got.At.IsZero() {
		t.Fatal("event has no timestamp")
	}
	if token != "Bearer test-token" {
		t.Fatalf("authorization = %q", token)
	}
	if contentType != "application/json" {
		t.Fatalf("content type = %q", contentType)
	}
	if !strings.HasPrefix(agent, "lore/") {
		t.Fatalf("user agent = %q", agent)
	}
}

func TestSendIsANoOpWithoutAURL(t *testing.T) {
	t.Setenv(URLEnv, "")
	if err := Send(t.TempDir(), Event{Event: "sync"}); err != nil {
		t.Fatal(err)
	}
}

func TestSendRefusesANonLoopbackEndpointByDefault(t *testing.T) {
	t.Setenv(URLEnv, "http://example.com/hook")
	t.Setenv(AllowRemoteEnv, "")
	err := Send(t.TempDir(), Event{Event: "sync"})
	if err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("error = %v", err)
	}
}

func TestSendRejectsABadScheme(t *testing.T) {
	t.Setenv(URLEnv, "ftp://127.0.0.1/hook")
	if err := Send(t.TempDir(), Event{Event: "sync"}); err == nil || !strings.Contains(err.Error(), "http") {
		t.Fatalf("error = %v", err)
	}
}

func TestSendDoesNotFollowARedirect(t *testing.T) {
	targetHits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			targetHits++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Redirect(w, r, "/target", http.StatusFound)
	}))
	defer server.Close()
	t.Setenv(URLEnv, server.URL)
	if err := Send(t.TempDir(), Event{Event: "sync"}); err == nil {
		t.Fatal("a redirect must be reported, not followed")
	}
	if targetHits != 0 {
		t.Fatalf("redirect target received %d requests", targetHits)
	}
}

func TestSendReportsANon2xxResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer server.Close()
	t.Setenv(URLEnv, server.URL)
	err := Send(t.TempDir(), Event{Event: "sync"})
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("error = %v", err)
	}
}
