package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/config"
	"lore/internal/engine"
	"lore/internal/fsutil"
)

func TestDashboardAttachesAndServesMemory(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()

	page, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	home, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK || !strings.Contains(string(home), "<title>Lore</title>") {
		t.Fatalf("dashboard home = %d %q", page.StatusCode, home)
	}

	status := getJSON(t, server.URL+"/api/status")
	if status["attached"] != false {
		t.Fatalf("new dashboard is attached: %v", status)
	}

	attach := postJSON(t, server.URL+"/api/project", map[string]string{"path": root})
	if attach["ok"] != true {
		t.Fatalf("attach failed: %v", attach)
	}
	status = getJSON(t, server.URL+"/api/status")
	if status["attached"] != true || status["project"] != root {
		t.Fatalf("status after attach: %v", status)
	}

	// A sync that loses the lock must say so and keep the last good snapshot
	// instead of reporting a successful zero.
	lock, err := fsutil.Acquire(filepath.Join(root, ".lore", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	skipped := postJSON(t, server.URL+"/api/sync", map[string]string{})
	if skipped["skipped"] != true || skipped["error"] == nil {
		t.Fatalf("a locked sync was reported as success: %v", skipped)
	}
	lock.Release()

	file := getJSON(t, server.URL+"/api/file?name=wiki.md")
	text, _ := file["text"].(string)
	if !strings.Contains(text, "## Recent sessions") {
		t.Fatalf("wiki.md not served: %v", file)
	}
	for _, asset := range []string{"/styles.css", "/app.js"} {
		response, err := http.Get(server.URL + asset)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s was not served from the embedded dashboard: %d", asset, response.StatusCode)
		}
	}
	bad, err := http.Get(server.URL + "/api/file?name=../secret")
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusNotFound {
		t.Fatalf("path outside the bank got status %d", bad.StatusCode)
	}

	note := postJSON(t, server.URL+"/api/note", map[string]string{"text": "Keep the dashboard loopback only"})
	if note["ok"] != true || note["added"] != true {
		t.Fatalf("note failed: %v", note)
	}
	file = getJSON(t, server.URL+"/api/file?name=wiki.md")
	if text, _ := file["text"].(string); !strings.Contains(text, "Keep the dashboard loopback only") {
		t.Fatal("note did not reach wiki.md")
	}

	if code := postCode(t, server.URL+"/api/handoff", map[string]string{"summary": "bad card", "card": "http://example.com"}); code != http.StatusBadRequest {
		t.Fatalf("invalid card got %d", code)
	}
	handoff := postJSON(t, server.URL+"/api/handoff", map[string]string{
		"summary": "The dashboard can record a handoff",
		"next":    "Run the release gate",
		"avoid":   "Do not restyle the dashboard",
		"card":    "https://boardhydra.com/app/board?card=abc",
	})
	if handoff["ok"] != true {
		t.Fatalf("handoff failed: %v", handoff)
	}
	status = getJSON(t, server.URL+"/api/status")
	statusBody, ok := status["status"].(map[string]any)
	if !ok {
		t.Fatalf("status payload has no status object: %v", status)
	}
	if latest, _ := statusBody["handoff"].(string); latest != "The dashboard can record a handoff" {
		t.Fatalf("handoff did not reach status: %v", status)
	}
	if card, _ := statusBody["handoffCard"].(string); card != "https://boardhydra.com/app/board?card=abc" {
		t.Fatalf("card link did not reach status: %v", status)
	}
	mobile := getJSON(t, server.URL+"/api/mobile")
	if mobile["attached"] != true || mobile["name"] == "" {
		t.Fatalf("mobile payload = %v", mobile)
	}
	if _, ok := mobile["root"]; ok {
		t.Fatal("mobile payload exposed the project root")
	}
	if _, ok := mobile["project"]; ok {
		t.Fatal("mobile payload exposed the project path")
	}
	mobileHandoff, _ := mobile["handoff"].(map[string]any)
	if mobileHandoff == nil || mobileHandoff["summary"] != "The dashboard can record a handoff" {
		t.Fatalf("mobile handoff = %v", mobile["handoff"])
	}
	if mobileHandoff["card"] != "https://boardhydra.com/app/board?card=abc" {
		t.Fatalf("mobile card = %v", mobileHandoff["card"])
	}
	page, pageErr := http.Get(server.URL + "/mobile")
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK || !strings.Contains(string(body), "Read-only") {
		t.Fatalf("mobile page status = %d, body = %s", page.StatusCode, body)
	}
	file = getJSON(t, server.URL+"/api/file?name=wiki.md")
	if text, _ := file["text"].(string); !strings.Contains(text, "Run the release gate") || !strings.Contains(text, "Do not restyle the dashboard") || !strings.Contains(text, "Card: <https://boardhydra.com/app/board?card=abc>") {
		t.Fatal("handoff did not reach wiki.md")
	}

	// The API must cap an overlong summary instead of writing it whole into
	// the committed bank. The dashboard's textarea also has a maxlength, but
	// this protects direct API callers.
	longSummary := strings.Repeat("overlong ", 60)
	handoff = postJSON(t, server.URL+"/api/handoff", map[string]string{"summary": longSummary})
	if handoff["ok"] != true {
		t.Fatalf("overlong handoff failed: %v", handoff)
	}
	status = getJSON(t, server.URL+"/api/status")
	statusBody, ok = status["status"].(map[string]any)
	if !ok {
		t.Fatalf("status payload has no status object after overlong handoff: %v", status)
	}
	latest, _ := statusBody["handoff"].(string)
	if len([]rune(latest)) != 400 {
		t.Fatalf("overlong summary length = %d, want 400", len([]rune(latest)))
	}

	browse := getJSON(t, server.URL+"/api/browse?path="+root)
	entries, _ := browse["entries"].([]any)
	if len(entries) < 2 {
		t.Fatalf("browse returned %v", browse)
	}

	postJSON(t, server.URL+"/api/detach", map[string]string{})
	status = getJSON(t, server.URL+"/api/status")
	if status["attached"] != false {
		t.Fatalf("detach left the project attached: %v", status)
	}
	if projects, _ := status["projects"].([]any); len(projects) != 1 {
		t.Fatalf("detach dropped the project from the list: %v", status["projects"])
	}
}

func TestHealthOfReportsActionableChecks(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	base := engine.Status{
		Agents:    true,
		Wiki:      true,
		Index:     true,
		LastSync:  now.Add(-time.Hour),
		HandoffAt: now.Add(-48 * time.Hour),
	}
	if got := healthOf(base, 0, "", now, false); got.Level != "ok" || got.Summary != "Memory is current" {
		t.Fatalf("healthy project = %+v", got)
	}
	conflicted := healthOf(base, 2, "", now, false)
	if conflicted.Level != "warn" || !strings.Contains(strings.Join(conflicted.Details, " "), "2 preserved block") {
		t.Fatalf("conflicts = %+v", conflicted)
	}
	failed := healthOf(base, 0, "sync.lock is held", now, false)
	if failed.Level != "bad" || !strings.Contains(strings.Join(failed.Details, " "), "Sync failed") {
		t.Fatalf("failed sync = %+v", failed)
	}
	stale := base
	stale.LastSync = now.Add(-72 * time.Hour)
	stale.HandoffAt = now.Add(-20 * 24 * time.Hour)
	stale.CloudOnly = 2
	stale.Issues = []string{"codex store is unreadable"}
	got := healthOf(stale, 1, "", now, false)
	if got.Level != "bad" {
		t.Fatalf("unreadable store = %+v", got)
	}
	joined := strings.Join(got.Details, " ")
	for _, want := range []string{"Could not read", "3 days ago", "20 days old", "2 Cloud chat"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("health is missing %q: %s", want, joined)
		}
	}
	suppressed := healthOf(stale, 1, "", now, true)
	if strings.Contains(strings.Join(suppressed.Details, " "), "Cloud chat") {
		t.Fatalf("a suppressed Cloud notice was still reported: %+v", suppressed)
	}
	missing := base
	missing.Wiki = false
	if got := healthOf(missing, 0, "", now, false); got.Level != "warn" || !strings.Contains(strings.Join(got.Details, " "), "wiki.md") {
		t.Fatalf("missing wiki = %+v", got)
	}
	preserved := base
	preserved.Conflicts = []string{"wiki.md was edited outside Lore; the previous block was saved to .lore/conflicts/wiki.md.x.md"}
	got = healthOf(preserved, 1, "", now, false)
	if got.Level != "warn" || strings.Contains(strings.Join(got.Details, " "), "Could not read") {
		t.Fatalf("a preserved block was treated as unreadable: %+v", got)
	}
	if len(got.Details) != 1 {
		t.Fatalf("a preserved block was counted twice: %+v", got.Details)
	}
}

func TestSettingsSuppressCloudWarnings(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	defer engine.SetSuppressCloudWarnings(false)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()
	if attach := postJSON(t, server.URL+"/api/project", map[string]string{"path": root}); attach["ok"] != true {
		t.Fatalf("attach failed: %v", attach)
	}

	saved := postJSON(t, server.URL+"/api/settings", map[string]any{"suppressCloudWarnings": true})
	if saved["ok"] != true {
		t.Fatalf("settings save failed: %v", saved)
	}
	status := getJSON(t, server.URL+"/api/status")
	settings, _ := status["settings"].(map[string]any)
	if settings["suppressCloudWarnings"] != true {
		t.Fatalf("status does not report the saved setting: %v", status)
	}
	if !config.Load().SuppressCloudWarnings || !engine.SuppressCloudWarnings() {
		t.Fatal("the preference was not persisted or applied")
	}

	if saved := postJSON(t, server.URL+"/api/settings", map[string]any{"suppressCloudWarnings": false}); saved["ok"] != true {
		t.Fatalf("settings reset failed: %v", saved)
	}
	if config.Load().SuppressCloudWarnings || engine.SuppressCloudWarnings() {
		t.Fatal("turning the preference off did not persist")
	}
}

func TestDashboardReviewsPreservedBlocks(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()
	if attach := postJSON(t, server.URL+"/api/project", map[string]string{"path": root}); attach["ok"] != true {
		t.Fatalf("attach failed: %v", attach)
	}

	dir := filepath.Join(root, ".lore", "conflicts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "wiki.md.20261201-120000.md"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("# preserved block\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	list := getJSON(t, server.URL+"/api/conflicts")
	entries, _ := list["conflicts"].([]any)
	if len(entries) != 1 {
		t.Fatalf("conflicts = %v", list)
	}
	entry, _ := entries[0].(map[string]any)
	if entry["name"] != name || !strings.Contains(entry["text"].(string), "preserved block") {
		t.Fatalf("conflict entry = %v", entry)
	}

	if rejected := postJSON(t, server.URL+"/api/conflicts", map[string]any{"name": "../wiki.md.20261201-120000.md"}); rejected["error"] == nil {
		t.Fatalf("a path outside .lore/conflicts was accepted: %v", rejected)
	}

	prompt := getJSON(t, server.URL+"/api/conflicts?prompt="+url.QueryEscape(name))
	if prompt["target"] != "wiki.md" || !strings.Contains(prompt["prompt"].(string), "preserved block") {
		t.Fatalf("prompt = %v", prompt)
	}
	if rejected := getJSON(t, server.URL+"/api/conflicts?prompt="+url.QueryEscape("../wiki.md")); rejected["error"] == nil {
		t.Fatalf("a path outside .lore/conflicts produced a prompt: %v", rejected)
	}
	dismissed := postJSON(t, server.URL+"/api/conflicts", map[string]any{"name": name})
	if dismissed["ok"] != true {
		t.Fatalf("dismiss failed: %v", dismissed)
	}
	if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
		t.Fatalf("the preserved block was not removed: %v", err)
	}
	count, _ := dismissed["status"].(map[string]any)["status"].(map[string]any)["conflictCount"].(float64)
	if count != 0 {
		t.Fatalf("status still reports %v conflicts", count)
	}
}

func TestDashboardReportsCorruptStateAsBadHealth(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	if _, err := dashboard.Attach(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".lore", "state.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	status := dashboard.snapshot()
	if status.Health.Level != "bad" || !strings.Contains(status.Health.Summary, "cannot be read") {
		t.Fatalf("corrupt state health = %+v", status.Health)
	}
	if len(status.Health.Details) == 0 || !strings.Contains(status.Health.Details[0], "state.json") {
		t.Fatalf("corrupt state details = %+v", status.Health.Details)
	}
}

func TestSelectingAWatchedProjectDoesNotRewriteMemory(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()
	if _, err := dashboard.Attach(root); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(root, "index.md")
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	response := postJSON(t, server.URL+"/api/project", map[string]string{"path": root})
	if response["ok"] != true {
		t.Fatalf("select failed: %v", response)
	}
	after, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("selecting an already-watched project rewrote index.md")
	}
	if conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md")); len(conflicts) != 0 {
		t.Fatalf("selecting a project created conflicts: %v", conflicts)
	}
}

func TestResumeWatchesRememberedProjects(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	t.Setenv("LORE_GEMINI_DIR", filepath.Join(t.TempDir(), "gemini"))

	first := t.TempDir()
	second := t.TempDir()
	for _, root := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := engine.Install(root, filepath.Join(root, "lore")); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Load()
	cfg.Remember(first, "First")
	cfg.Remember(second, "Second")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	dashboard.Resume()
	status := dashboard.snapshot()
	if status.Attached {
		t.Fatal("resume should not choose an active project")
	}
	if status.WatchingCount != 2 {
		t.Fatalf("watching = %d, want 2", status.WatchingCount)
	}
	watched := 0
	for _, entry := range status.Portfolio {
		if entry.Watching {
			watched++
		}
	}
	if watched != 2 {
		t.Fatalf("portfolio watching = %d, want 2: %+v", watched, status.Portfolio)
	}
}

func TestDashboardWatchesEveryAttachedProject(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))
	t.Setenv("LORE_GEMINI_DIR", filepath.Join(t.TempDir(), "gemini"))

	first := t.TempDir()
	second := t.TempDir()
	for _, root := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dashboard := New()
	defer dashboard.Close()
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()

	if _, err := dashboard.Attach(first); err != nil {
		t.Fatal(err)
	}
	if _, err := dashboard.Attach(second); err != nil {
		t.Fatal(err)
	}
	status := getJSON(t, server.URL+"/api/status")
	if status["watchingCount"] != float64(2) || status["watching"] != true {
		t.Fatalf("watching after two attaches: %v", status)
	}
	portfolio, _ := status["portfolio"].([]any)
	if len(portfolio) != 2 {
		t.Fatalf("portfolio = %v", status["portfolio"])
	}
	active := 0
	for _, item := range portfolio {
		entry, _ := item.(map[string]any)
		if entry["active"] == true {
			active++
		}
		if entry["watching"] != true {
			t.Fatalf("attached project is not watched: %v", entry)
		}
	}
	if active != 1 {
		t.Fatalf("active projects = %d, want 1", active)
	}

	postJSON(t, server.URL+"/api/detach", map[string]string{})
	status = getJSON(t, server.URL+"/api/status")
	if status["attached"] != false || status["watchingCount"] != float64(1) || status["watching"] != true {
		t.Fatalf("detaching the active project stopped the others: %v", status)
	}
	portfolio, _ = status["portfolio"].([]any)
	watched := 0
	for _, item := range portfolio {
		entry, _ := item.(map[string]any)
		if entry["watching"] == true {
			watched++
		}
	}
	if watched != 1 {
		t.Fatalf("watched after detach = %d, want 1: %v", watched, portfolio)
	}
}

func TestHandoffAPIReportsInvalidAndFailedWrites(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	t.Setenv("LORE_NO_SPAWN", "1")
	t.Setenv("LORE_CLAUDE_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("LORE_CODEX_DIR", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("LORE_FREEBUFF_DIR", filepath.Join(t.TempDir(), "freebuff"))

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()

	if code := postCode(t, server.URL+"/api/handoff", map[string]string{"summary": " "}); code != http.StatusBadRequest {
		t.Fatalf("empty handoff got %d", code)
	}
	if code := postCode(t, server.URL+"/api/handoff", map[string]string{"summary": "A real summary"}); code != http.StatusConflict {
		t.Fatalf("detached handoff got %d", code)
	}

	if _, err := dashboard.Attach(root); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(root, ".lore", "state.json")
	if err := os.WriteFile(statePath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := postCode(t, server.URL+"/api/handoff", map[string]string{"summary": "A real summary"}); code != http.StatusInternalServerError {
		t.Fatalf("failed handoff write got %d", code)
	}
	if code := postCode(t, server.URL+"/api/note", map[string]string{"text": "A note"}); code != http.StatusInternalServerError {
		t.Fatalf("failed note write got %d", code)
	}
	if code := postCode(t, server.URL+"/api/sync", map[string]string{}); code != http.StatusInternalServerError {
		t.Fatalf("failed sync got %d", code)
	}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/handoff", strings.NewReader(`{"summary":"A real summary"}`))
	request.Host = "127.0.0.1"
	request.Header.Set("Origin", "https://evil.example")
	recorder := httptest.NewRecorder()
	dashboard.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin handoff got %d", recorder.Code)
	}
}

func TestMobileHealthHidesTheProjectRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "demo")
	health := healthPayload{
		Level:   "warn",
		Summary: "one issue",
		Details: []string{"Could not read: " + filepath.Join(root, ".aider.chat.history.md")},
	}
	got := mobileHealth(health, root)
	if strings.Contains(got.Details[0], root) || !strings.Contains(got.Details[0], "<project>") {
		t.Fatalf("mobile health detail = %q", got.Details[0])
	}
	if health.Details[0] == got.Details[0] {
		t.Fatal("mobileHealth mutated the caller's health details")
	}
}

func TestMobileOmitsAnUnsetLastSync(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashboard := New()
	defer dashboard.Close()
	dashboard.root = root
	server := httptest.NewServer(dashboard.Handler())
	defer server.Close()
	payload := getJSON(t, server.URL+"/api/mobile")
	if _, ok := payload["lastSync"]; ok {
		t.Fatalf("an unsynced project reported lastSync: %v", payload["lastSync"])
	}
}

func TestCrossOriginWritesAreRefused(t *testing.T) {
	t.Setenv("LORE_CONFIG_DIR", t.TempDir())
	dashboard := New()
	defer dashboard.Close()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/project", strings.NewReader(`{"path":"."}`))
	request.Host = "127.0.0.1"
	request.Header.Set("Origin", "https://evil.example")
	recorder := httptest.NewRecorder()
	dashboard.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST got %d", recorder.Code)
	}
}

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var value map[string]any
	if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func postCode(t *testing.T, url string, body any) int {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(url, "application/json", strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	return response.StatusCode
}

func postJSON(t *testing.T, url string, body any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(url, "application/json", strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var value map[string]any
	if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
