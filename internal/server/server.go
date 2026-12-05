// Package server is Lore's local desktop dashboard.
package server

import (
	"embed"
	"encoding/json"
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
	"lore/internal/state"
)

// The dashboard is three files under web/ so the styling, the behaviour and the
// markup can change without touching Go. They are embedded in the binary.
//
//go:embed web
var webFS embed.FS

// Server holds the attached project and its silent watcher.
type Server struct {
	mu       sync.Mutex
	cfg      *config.Config
	root     string
	watching bool
	last     engine.Result
	lastErr  string
	stop     chan struct{}
}

// New creates a dashboard server.
func New() *Server {
	return &Server{cfg: config.Load()}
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
	if s.stop != nil {
		close(s.stop)
	}
	stop := make(chan struct{})
	s.root = root
	s.watching = true
	s.last = result.Result
	s.lastErr = ""
	s.stop = stop
	s.cfg.Remember(root, bank.Name(root))
	_ = s.cfg.Save()
	s.mu.Unlock()
	go s.watch(root, stop)
	return result, nil
}

// Detach stops watching without touching the project's memory files.
func (s *Server) Detach() {
	s.mu.Lock()
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
	s.root = ""
	s.watching = false
	s.lastErr = ""
	s.mu.Unlock()
}

// Close stops the watcher.
func (s *Server) Close() {
	s.mu.Lock()
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
	s.watching = false
	s.mu.Unlock()
}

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
			switch {
			case err != nil:
				s.lastErr = err.Error()
			case result.Skipped:
				// Another process is writing; keep the last good snapshot rather
				// than replacing it with a zero-value result.
			default:
				s.lastErr = ""
				s.last = result
			}
			s.mu.Unlock()
		}
	}
}

type statusPayload struct {
	Project   string           `json:"project"`
	Attached  bool             `json:"attached"`
	Watching  bool             `json:"watching"`
	LastError string           `json:"lastError,omitempty"`
	Status    engine.Status    `json:"status"`
	Result    engine.Result    `json:"result"`
	Projects  []config.Project `json:"projects"`
}

func (s *Server) snapshot() statusPayload {
	s.mu.Lock()
	p := statusPayload{
		Project:   s.root,
		Attached:  s.root != "",
		Watching:  s.watching,
		LastError: s.lastErr,
		Result:    s.last,
		Projects:  append([]config.Project{}, s.cfg.Projects...),
	}
	root := s.root
	s.mu.Unlock()
	if root != "" {
		if status, err := engine.Inspect(root); err == nil {
			p.Status = status
		}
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
	result, err := s.Attach(body.Path)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "result": result, "status": s.snapshot()})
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
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, map[string]any{
			"error":   "Another Lore process is writing this project; try again in a moment.",
			"skipped": true,
		})
		return
	}
	s.mu.Lock()
	s.last = result
	s.lastErr = ""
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
	}
	if err := decode(r, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.Summary) == "" {
		writeJSONError(w, http.StatusBadRequest, "a handoff needs a summary")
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
		Source:  "dashboard",
	}, time.Now())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.last = result
	s.lastErr = ""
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
