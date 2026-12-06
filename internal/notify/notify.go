// Package notify posts opt-in change events to a local HTTP endpoint. It is
// deliberately silent unless LORE_WEBHOOK_URL is set, never retries, and sends
// no transcript text: a board or editor reacts to a note or handoff, not to the
// raw conversation.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/version"
)

const (
	// URLEnv is the endpoint. An empty value disables notifications.
	URLEnv = "LORE_WEBHOOK_URL"
	// TokenEnv is sent as a bearer token when set.
	TokenEnv = "LORE_WEBHOOK_TOKEN"
	// AllowRemoteEnv opts into a non-loopback endpoint. Without it, a remote
	// URL is refused so project memory is not posted off the machine by
	// accident.
	AllowRemoteEnv = "LORE_WEBHOOK_ALLOW_REMOTE"
	// Timeout keeps a dead receiver from delaying a sync or a note.
	Timeout = 2 * time.Second
)

// Event is the JSON body. Text is only the rendered note or handoff, already
// redacted and capped by the state layer; transcripts are never included.
type Event struct {
	Event    string    `json:"event"`
	Project  string    `json:"project"`
	At       time.Time `json:"at"`
	Sessions int       `json:"sessions,omitempty"`
	Notes    int       `json:"notes,omitempty"`
	Created  []string  `json:"created,omitempty"`
	Updated  []string  `json:"updated,omitempty"`
	Removed  int       `json:"removed,omitempty"`
	Text     string    `json:"text,omitempty"`
	Next     []string  `json:"next,omitempty"`
	Avoid    []string  `json:"avoid,omitempty"`
}

// Send posts one event. A missing URL is a no-op, which keeps every caller free
// of configuration checks. The project is reduced to its base name so the
// payload does not leak a home directory or user name.
func Send(root string, event Event) error {
	raw := strings.TrimSpace(os.Getenv(URLEnv))
	if raw == "" {
		return nil
	}
	endpoint, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("webhook URL: %w", err)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return fmt.Errorf("webhook URL must be http or https")
	}
	if !isLoopback(endpoint.Hostname()) && os.Getenv(AllowRemoteEnv) != "1" {
		return fmt.Errorf("refusing non-loopback webhook %s; set %s=1 to allow it", endpoint.Redacted(), AllowRemoteEnv)
	}
	if event.Event == "" {
		return fmt.Errorf("webhook event needs a name")
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	if event.Project == "" {
		event.Project = filepath.Base(filepath.Clean(root))
	}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "lore/"+version.Version)
	if token := strings.TrimSpace(os.Getenv(TokenEnv)); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{
		Timeout: Timeout,
		// A loopback endpoint must not redirect the payload to a remote host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("webhook %s: %w", endpoint.Redacted(), err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("webhook %s returned %s", endpoint.Redacted(), resp.Status)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
