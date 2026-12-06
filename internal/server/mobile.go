package server

import (
	"io/fs"
	"net/http"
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
// journal line, no provider store and no project path is exposed.
func (s *Server) handleMobile(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot()
	payload := mobilePayload{
		Name:     snap.Status.Name,
		Attached: snap.Attached,
		Version:  version.Version,
		Health:   snap.Health,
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
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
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
