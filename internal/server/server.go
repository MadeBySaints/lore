// Package server is Lore's local desktop dashboard.
package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"lore/internal/bank"
	"lore/internal/config"
	"lore/internal/engine"
	"lore/internal/portfolio"
	"lore/internal/state"
)

// The dashboard and the mobile view are five files under web/ so the styling,
// the behaviour and the markup can change without touching Go. They are
// embedded in the binary.
//
//go:embed web
var webFS embed.FS

// Server holds the attached projects and one silent watcher per project.
type Server struct {
	mu       sync.Mutex
	cfg      *config.Config
	root     string
	last     engine.Result
	lastErr  string
	watchers map[string]chan struct{}
	results  map[string]engine.Result
	errors   map[string]string
}

// New creates a dashboard server and applies this user's display settings to
// the documents it generates.
func New() *Server {
	cfg := config.Load()
	engine.SetSuppressCloudWarnings(cfg.SuppressCloudWarnings)
	return &Server{
		cfg:      cfg,
		watchers: map[string]chan struct{}{},
		results:  map[string]engine.Result{},
		errors:   map[string]string{},
	}
}

// Attach installs the agent integrations, syncs, and starts watching.
func (s *Server) Attach(path string) (engine.InstallResult, error) {
	root, err := bank.Resolve(path)
	if err != nil {
		return engine.InstallResult{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return engine.InstallResult{}, err
	}
	result, err := engine.Install(root, exe)
	if err != nil {
		return result, err
	}

	s.mu.Lock()
	if s.watchers == nil {
		s.watchers = map[string]chan struct{}{}
		s.results = map[string]engine.Result{}
		s.errors = map[string]string{}
	}
	if _, running := s.watchers[root]; !running {
		stop := make(chan struct{})
		s.watchers[root] = stop
		go s.watch(root, stop)
	}
	s.root = root
	s.last = result.Result
	s.lastErr = ""
	s.results[root] = result.Result
	delete(s.errors, root)
	s.cfg.Remember(root, bank.Name(root))
	saveErr := s.cfg.Save()
	s.mu.Unlock()
	if saveErr != nil {
		return result, fmt.Errorf("project is watching but could not be remembered: %w", saveErr)
	}
	return result, nil
}

// Activate makes a folder active. A project the dashboard already knows is
// selected without reinstalling its integrations; only a new folder is
// attached. This keeps a sidebar click from rewriting an index or hook file.
func (s *Server) Activate(path string) error {
	root, err := bank.Resolve(path)
	if err != nil {
		return err
	}
	s.mu.Lock()
	projects := append([]config.Project{}, s.cfg.Projects...)
	_, watching := s.watchers[root]
	s.mu.Unlock()
	if watching {
		return s.Select(root)
	}
	for _, project := range projects {
		if resolved, err := bank.Resolve(project.Path); err == nil && resolved == root {
			if portfolio.Initialized(root) {
				return s.Select(root)
			}
			break
		}
	}
	_, err = s.Attach(root)
	return err
}

// Select makes an initialized project active and starts its watcher if one is
// not running. It installs nothing and writes no project file.
func (s *Server) Select(path string) error {
	root, err := bank.Resolve(path)
	if err != nil {
		return err
	}
	if !portfolio.Initialized(root) {
		return fmt.Errorf("%s has no memory yet; run lore init", root)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watchers == nil {
		s.watchers = map[string]chan struct{}{}
		s.results = map[string]engine.Result{}
		s.errors = map[string]string{}
	}
	if _, running := s.watchers[root]; !running {
		stop := make(chan struct{})
		s.watchers[root] = stop
		go s.watch(root, stop)
	}
	s.root = root
	s.lastErr = ""
	delete(s.errors, root)
	if result, ok := s.results[root]; ok {
		s.last = result
	} else {
		s.last = engine.Result{Root: root}
	}
	return nil
}

// Resume starts a watcher for every remembered project that still has memory.
// It is what makes a dashboard launch listen to the whole portfolio instead of
// only the folder given on the command line.
func (s *Server) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watchers == nil {
		s.watchers = map[string]chan struct{}{}
		s.results = map[string]engine.Result{}
		s.errors = map[string]string{}
	}
	for _, project := range s.cfg.Projects {
		root, err := bank.Resolve(project.Path)
		if err != nil || !portfolio.Initialized(root) {
			continue
		}
		if _, running := s.watchers[root]; running {
			continue
		}
		stop := make(chan struct{})
		s.watchers[root] = stop
		go s.watch(root, stop)
	}
}

// Detach stops watching the active project without touching its files. The
// other attached projects keep being watched.
func (s *Server) Detach() {
	s.mu.Lock()
	if s.root != "" {
		if stop, ok := s.watchers[s.root]; ok {
			close(stop)
			delete(s.watchers, s.root)
		}
		delete(s.results, s.root)
		delete(s.errors, s.root)
	}
	s.root = ""
	s.lastErr = ""
	s.mu.Unlock()
}

// Close stops every watcher.
func (s *Server) Close() {
	s.mu.Lock()
	for root, stop := range s.watchers {
		close(stop)
		delete(s.watchers, root)
	}
	s.mu.Unlock()
}

// watch keeps one project current. It only updates the shared snapshot while
// its own stop channel is still registered, so a detach or close cannot be
// overwritten by a sync that was already running.
func (s *Server) watch(root string, stop chan struct{}) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			result, err := engine.Sync(root, time.Now())
			s.mu.Lock()
			if _, running := s.watchers[root]; !running {
				s.mu.Unlock()
				return
			}
			switch {
			case err != nil:
				s.errors[root] = err.Error()
				if s.root == root {
					s.lastErr = err.Error()
				}
			case result.Skipped:
				// Another process is writing; keep the last good snapshot rather
				// than replacing it with a zero-value result.
			default:
				delete(s.errors, root)
				s.results[root] = result
				if s.root == root {
					s.lastErr = ""
					s.last = result
				}
			}
			s.mu.Unlock()
		}
	}
}

// projectStatus is one attached project in the dashboard's portfolio view.
type projectStatus struct {
	portfolio.Entry
	Watching  bool   `json:"watching"`
	Active    bool   `json:"active"`
	LastError string `json:"lastError,omitempty"`
}

// healthPayload is the small project-health indicator under the dashboard
// heading. Details are human sentences, not a score the user has to decode.
type healthPayload struct {
	Level   string   `json:"level"`
	Summary string   `json:"summary"`
	Details []string `json:"details,omitempty"`
}

type settingsPayload struct {
	SuppressCloudWarnings bool `json:"suppressCloudWarnings"`
}

type statusPayload struct {
	Project       string           `json:"project"`
	Attached      bool             `json:"attached"`
	Watching      bool             `json:"watching"`
	WatchingCount int              `json:"watchingCount"`
	LastError     string           `json:"lastError,omitempty"`
	Status        engine.Status    `json:"status"`
	Result        engine.Result    `json:"result"`
	Projects      []config.Project `json:"projects"`
	Portfolio     []projectStatus  `json:"portfolio"`
	Health        healthPayload    `json:"health"`
	Settings      settingsPayload  `json:"settings"`
}

// healthOf checks the things a person can act on: unreadable stores, a failed
// sync, missing memory files, preserved conflicts, a stale sync and a stale
// handoff. It never turns a warning into a failure. suppressCloud omits the
// expected Cloud-chat notice when the user has asked not to see it.
func healthOf(status engine.Status, conflicts int, lastError string, now time.Time, suppressCloud bool) healthPayload {
	var bad, warn []string
	if lastError != "" {
		bad = append(bad, "Sync failed: "+lastError)
	}
	for _, issue := range status.Issues {
		// Older state recorded preserved blocks in Issues. The conflict count
		// below already names them, and a conflict is not an unreadable store.
		if strings.Contains(issue, "was edited outside Lore") {
			continue
		}
		bad = append(bad, "Could not read: "+issue)
	}
	var missing []string
	for _, file := range []struct {
		name    string
		present bool
	}{{"AGENTS.md", status.Agents}, {"wiki.md", status.Wiki}, {"index.md", status.Index}} {
		if !file.present {
			missing = append(missing, file.name)
		}
	}
	if len(missing) > 0 {
		warn = append(warn, "Missing memory file(s): "+strings.Join(missing, ", ")+". The next sync recreates them.")
	}
	for _, conflict := range status.Conflicts {
		warn = append(warn, "Preserved block: "+conflict)
	}
	if conflicts > len(status.Conflicts) {
		warn = append(warn, fmt.Sprintf("%d preserved block(s) in .lore/conflicts need review.", conflicts))
	}
	if status.LastSync.IsZero() {
		warn = append(warn, "The project has not synced yet.")
	} else if age := now.Sub(status.LastSync); age > 48*time.Hour {
		warn = append(warn, fmt.Sprintf("Last sync was %d days ago.", int(age.Hours()/24)))
	}
	if !status.HandoffAt.IsZero() {
		if age := now.Sub(status.HandoffAt); age > 14*24*time.Hour {
			warn = append(warn, fmt.Sprintf("Latest handoff is %d days old.", int(age.Hours()/24)))
		}
	}
	if status.CloudOnly > 0 && !suppressCloud {
		warn = append(warn, fmt.Sprintf("%d Cloud chat(s) have no local transcript.", status.CloudOnly))
	}
	health := healthPayload{Level: "ok", Summary: "Memory is current"}
	switch {
	case len(bad) > 0:
		health.Level = "bad"
		health.Details = append(append(health.Details, bad...), warn...)
		health.Summary = fmt.Sprintf("%d issue(s) need attention", len(bad))
	case len(warn) > 0:
		health.Level = "warn"
		health.Details = warn
		health.Summary = fmt.Sprintf("%d check(s) need attention", len(warn))
	}
	return health
}

func (s *Server) snapshot() statusPayload {
	s.mu.Lock()
	watching := make(map[string]bool, len(s.watchers))
	for root := range s.watchers {
		watching[root] = true
	}
	errors := make(map[string]string, len(s.errors))
	for root, message := range s.errors {
		errors[root] = message
	}
	p := statusPayload{
		Project:       s.root,
		Attached:      s.root != "",
		Watching:      len(watching) > 0,
		WatchingCount: len(watching),
		LastError:     s.lastErr,
		Result:        s.last,
		Projects:      append([]config.Project{}, s.cfg.Projects...),
		Settings:      settingsPayload{SuppressCloudWarnings: s.cfg.SuppressCloudWarnings},
	}
	root := s.root
	s.mu.Unlock()
	if root != "" {
		status, inspectErr := engine.Inspect(root)
		p.Status = status
		if inspectErr != nil {
			// A corrupt state file must not look like a project that merely has
			// not synced: the memory is unreadable and every write will fail.
			p.Health = healthPayload{Level: "bad", Summary: "Memory cannot be read", Details: []string{inspectErr.Error()}}
		} else {
			p.Health = healthOf(status, status.ConflictCount, p.LastError, time.Now(), p.Settings.SuppressCloudWarnings)
		}
	}
	p.Portfolio = make([]projectStatus, 0, len(p.Projects))
	for _, project := range p.Projects {
		entry := portfolio.EntryFor(project)
		key := entry.Resolved
		if key == "" {
			if resolved, err := bank.Resolve(project.Path); err == nil {
				key = resolved
			}
		}
		p.Portfolio = append(p.Portfolio, projectStatus{
			Entry:     entry,
			Watching:  watching[key],
			Active:    key == root,
			LastError: errors[key],
		})
	}
	return p
}

// Handler routes the dashboard and its JSON API.
func (s *Server) Handler() http.Handler {
	pages, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", noStore(http.FileServer(http.FS(pages))))
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.snapshot())
	})
	mux.HandleFunc("/api/browse", s.handleBrowse)
	mux.HandleFunc("/api/project", s.handleAttach)
	mux.HandleFunc("/api/detach", s.handleDetach)
	mux.HandleFunc("/api/sync", s.handleSync)
	mux.HandleFunc("/api/note", s.handleNote)
	mux.HandleFunc("/api/handoff", s.handleHandoff)
	mux.HandleFunc("/api/file", s.handleFile)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/conflicts", s.handleConflicts)
	mux.Handle("/mobile", noStore(http.HandlerFunc(s.handleMobilePage)))
	mux.Handle("/api/mobile", noStore(http.HandlerFunc(s.handleMobile)))
	return loopback(mux)
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		path, _ = os.UserHomeDir()
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	abs = filepath.Clean(abs)
	entries, readErr := os.ReadDir(abs)
	dirs := make([]map[string]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), "$") {
			continue
		}
		dirs = append(dirs, map[string]string{"name": entry.Name(), "path": filepath.Join(abs, entry.Name())})
	}
	sort.Slice(dirs, func(a, b int) bool {
		return strings.ToLower(dirs[a]["name"]) < strings.ToLower(dirs[b]["name"])
	})
	parent := filepath.Dir(abs)
	if parent == abs {
		parent = ""
	}
	response := map[string]any{"path": abs, "parent": parent, "entries": dirs, "roots": roots()}
	if readErr != nil {
		response["error"] = readErr.Error()
	}
	writeJSON(w, response)
}

func roots() []map[string]string {
	var out []map[string]string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, map[string]string{"name": "Home", "path": home})
	}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			drive := string(c) + ":\\"
			if info, err := os.Stat(drive); err == nil && info.IsDir() {
				out = append(out, map[string]string{"name": string(c) + ":", "path": drive})
			}
		}
	} else {
		out = append(out, map[string]string{"name": "/", "path": "/"})
	}
	return out
}

func (s *Server) handleAttach(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := decode(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := s.Activate(body.Path); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "status": s.snapshot()})
}

func (s *Server) handleDetach(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.Detach()
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	if root == "" {
		http.Error(w, "no project attached", http.StatusConflict)
		return
	}
	result, err := engine.Sync(root, time.Now())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if result.Skipped {
		writeJSONStatus(w, http.StatusConflict, map[string]any{
			"error":   "Another Lore process is writing this project; try again in a moment.",
			"skipped": true,
		})
		return
	}
	s.mu.Lock()
	s.last = result
	s.lastErr = ""
	s.results[root] = result
	delete(s.errors, root)
	s.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true, "result": result, "status": s.snapshot()})
}

func (s *Server) handleNote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := decode(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	if root == "" {
		http.Error(w, "no project attached", http.StatusConflict)
		return
	}
	result, added, err := engine.Remember(root, body.Text, time.Now())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.last = result
	s.results[root] = result
	s.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true, "added": added, "status": s.snapshot()})
}

func (s *Server) handleHandoff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Summary string `json:"summary"`
		Next    string `json:"next"`
		Avoid   string `json:"avoid"`
		Card    string `json:"card"`
	}
	if err := decode(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.Summary) == "" {
		writeJSONError(w, http.StatusBadRequest, "a handoff needs a summary")
		return
	}
	if _, err := state.CleanCardURL(body.Card); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	if root == "" {
		http.Error(w, "no project attached", http.StatusConflict)
		return
	}
	result, err := engine.Handoff(root, state.Handoff{
		Summary: body.Summary,
		Next:    splitLines(body.Next),
		Avoid:   splitLines(body.Avoid),
		Card:    body.Card,
		Source:  "dashboard",
	}, time.Now())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.last = result
	s.lastErr = ""
	s.results[root] = result
	delete(s.errors, root)
	s.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true, "result": result, "status": s.snapshot()})
}

func splitLines(value string) []string {
	var out []string
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	allowed := false
	for _, candidate := range bank.Files {
		if candidate == name {
			allowed = true
		}
	}
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	if !allowed || root == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	text, err := bank.Read(root, name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]any{"name": name, "text": text})
}

// handleSettings saves the dashboard's user preferences. The Cloud-chat notice
// is expected for Freebuff Desktop users, so hiding it is a preference rather
// than a fault being ignored.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		SuppressCloudWarnings *bool `json:"suppressCloudWarnings"`
	}
	if err := decode(r, &body); err != nil || body.SuppressCloudWarnings == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.cfg.SuppressCloudWarnings = *body.SuppressCloudWarnings
	root := s.root
	saveErr := s.cfg.Save()
	s.mu.Unlock()
	if saveErr != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not save settings: "+saveErr.Error())
		return
	}
	engine.SetSuppressCloudWarnings(*body.SuppressCloudWarnings)
	// Regenerate the active project now so its wiki.md agrees with the setting;
	// every other watcher picks it up on its next tick.
	if root != "" {
		result, err := engine.Sync(root, time.Now())
		s.mu.Lock()
		switch {
		case err != nil:
			s.lastErr = err.Error()
		case !result.Skipped:
			s.last = result
			s.results[root] = result
			s.lastErr = ""
			delete(s.errors, root)
		}
		s.mu.Unlock()
	}
	writeJSON(w, map[string]any{
		"ok":       true,
		"settings": settingsPayload{SuppressCloudWarnings: *body.SuppressCloudWarnings},
		"status":   s.snapshot(),
	})
}

// handleConflicts lists the preserved managed blocks, builds an agent prompt
// for one, and dismisses one after the user has reviewed it. Generating a
// prompt changes nothing; dismissing deletes the copy in .lore/conflicts.
func (s *Server) handleConflicts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	if root == "" {
		http.Error(w, "no project attached", http.StatusConflict)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if name := r.URL.Query().Get("prompt"); name != "" {
			resolution, err := engine.PromptForConflict(root, name)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, resolution)
			return
		}
		conflicts, err := engine.Conflicts(root)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]any{"conflicts": conflicts})
	case http.MethodPost:
		var body struct {
			Name string `json:"name"`
		}
		if err := decode(r, &body); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := engine.DismissConflict(root, body.Name); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "status": s.snapshot()})
	default:
		http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
	}
}

func decode(r *http.Request, target any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(target)
}

func writeJSON(w http.ResponseWriter, value any) {
	writeJSONStatus(w, http.StatusOK, value)
}

// writeJSONError reports a failed write with a status the caller can trust;
// a lock or an unreadable state file must not look like a successful save.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSONStatus(w, status, map[string]string{"error": message})
}

func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	_ = json.NewEncoder(w).Encode(value)
}

// noStore keeps the dashboard and its assets out of the browser cache, so a
// running window always shows the build it is served by.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func loopback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		switch host {
		case "127.0.0.1", "localhost", "::1", "[::1]":
		default:
			http.Error(w, "loopback only", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			trimmed := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
			if h, _, err := net.SplitHostPort(trimmed); err == nil {
				trimmed = h
			}
			switch trimmed {
			case "127.0.0.1", "localhost", "::1", "[::1]":
			default:
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
