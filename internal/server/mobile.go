package server

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/state"
	"lore/internal/version"
)

// mobileHandoff is the newest handoff as the read-only mobile view shows it.
// The project path, notes, journal and transcripts are deliberately absent.
type mobileHandoff struct {
	At      time.Time `json:"at"`
	Summary string    `json:"summary"`
	Next    []string  `json:"next,omitempty"`
	Avoid   []string  `json:"avoid,omitempty"`
	Open    []string  `json:"open,omitempty"`
	Card    string    `json:"card,omitempty"`
}

type mobilePayload struct {
	Name     string         `json:"name"`
	Attached bool           `json:"attached"`
	Version  string         `json:"version"`
	Health   healthPayload  `json:"health"`
	Sessions int            `json:"sessions"`
	Notes    int            `json:"notes"`
	LastSync *time.Time     `json:"lastSync,omitempty"`
	Handoff  *mobileHandoff `json:"handoff,omitempty"`
}

// handleMobilePage serves the small read-only view. It is embedded with the
// dashboard and stays on the same loopback origin, so there is no second
// listener and no sharing protocol to authenticate.
func (s *Server) handleMobilePage(w http.ResponseWriter, r *http.Request) {
	raw, err := fs.ReadFile(webFS, "web/mobile.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(raw)
}

// handleMobile returns the latest handoff and health only. No note text, no
// journal line, no transcript content and no automatically inserted project
// path is exposed. Handoff text is shown as written.
func (s *Server) handleMobile(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot()
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	payload := mobilePayload{
		Name:     snap.Status.Name,
		Attached: snap.Attached,
		Version:  version.Version,
		Health:   mobileHealth(snap.Health, root),
		Sessions: snap.Status.Sessions,
		Notes:    snap.Status.Notes,
	}
	if payload.Name == "" {
		payload.Name = "Lore"
	}
	if !snap.Status.LastSync.IsZero() {
		last := snap.Status.LastSync
		payload.LastSync = &last
	}
	if root != "" {
		if st, err := state.Load(root); err == nil {
			if h := st.LatestHandoff(); h != nil {
				payload.Handoff = &mobileHandoff{
					At:      h.At,
					Summary: h.Summary,
					Next:    h.Next,
					Avoid:   h.Avoid,
					Open:    h.Open,
					Card:    h.Card,
				}
			}
		}
	}
	writeJSON(w, payload)
}

// mobileHealth removes the project root from the health details. A store inside
// the project (Aider's history, for example) would otherwise put an absolute
// path into the mobile payload, which promises not to expose one.
func mobileHealth(health healthPayload, root string) healthPayload {
	out := health
	out.Details = append([]string(nil), health.Details...)
	if root == "" {
		return out
	}
	roots := []string{root}
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != root {
		roots = append(roots, resolved)
	}
	for i, detail := range out.Details {
		for _, candidate := range roots {
			detail = strings.ReplaceAll(detail, candidate, "<project>")
			detail = strings.ReplaceAll(detail, filepath.ToSlash(candidate), "<project>")
		}
		out.Details[i] = detail
	}
	return out
}
