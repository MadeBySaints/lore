package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lore/internal/notify"
)

func TestRememberSendsOneNoteEvent(t *testing.T) {
	root := demoProject(t)
	var mu sync.Mutex
	var events []notify.Event
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event notify.Event
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Errorf("decode: %v", err)
		}
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv(notify.URLEnv, server.URL)

	result, added, err := Remember(root, "The board links the current card.", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !added || result.WebhookError != "" {
		t.Fatalf("added = %v, webhook error = %q", added, result.WebhookError)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("got %d events, want one note event: %+v", len(events), events)
	}
	event := events[0]
	if event.Event != "note" || event.Text != "The board links the current card." {
		t.Fatalf("event = %+v", event)
	}
	if event.Project != filepath.Base(root) {
		t.Fatalf("project = %q; want base name", event.Project)
	}
}

func TestWebhookFailureDoesNotFailTheWrite(t *testing.T) {
	root := demoProject(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv(notify.URLEnv, server.URL)

	result, added, err := Remember(root, "This note survives a dead receiver.", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !added {
		t.Fatal("note was not added")
	}
	if result.WebhookError == "" {
		t.Fatal("a failed delivery must be reported on the result")
	}
}
