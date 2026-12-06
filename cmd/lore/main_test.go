package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestActivateDashboardSwitchesTheRunningProject(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/project" {
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		got = body["path"]
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	root := `C:\work\demo`
	if err := activateDashboard(server.URL, root); err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("dashboard was switched to %q, want %q", got, root)
	}
}

func TestActivateDashboardReportsServerRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not a project folder", http.StatusBadRequest)
	}))
	defer server.Close()

	err := activateDashboard(server.URL, `C:\missing`)
	if err == nil || !strings.Contains(err.Error(), "not a project folder") {
		t.Fatalf("refusal = %v", err)
	}
}

func TestSplitRememberArgsAcceptsFlagsAnywhere(t *testing.T) {
	project, words, jsonOut := splitRememberArgs([]string{"A decision", "--project", `C:\work`, "--json"})
	if project != `C:\work` {
		t.Fatalf("project = %q", project)
	}
	if strings.Join(words, " ") != "A decision" {
		t.Fatalf("words = %v", words)
	}
	if !jsonOut {
		t.Fatal("--json was dropped")
	}
	project, words, jsonOut = splitRememberArgs([]string{"--project=C:/work", "Other", "decision"})
	if project != "C:/work" || strings.Join(words, " ") != "Other decision" || jsonOut {
		t.Fatalf("got %q %v %v", project, words, jsonOut)
	}
}
