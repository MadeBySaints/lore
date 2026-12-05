package transcripts

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Freebuff Desktop keeps locally executed chats in a per-project SQLite store.
// Current builds put it at <project>/.freebuff/desktop-v2.db; installs that
// predate the move keep it under ~/.config/freebuff-desktop/projects/<slug>/.
// Cloud chats have thread rows there but no messages: their transcript is
// server-side, so there is nothing local to read. They are counted instead, so
// a project with Cloud-only history does not look like a project with none.
const desktopFile = "desktop-v2.db"

const desktopSourceName = "freebuff-desktop"

// desktopSource reads the Freebuff Desktop SQLite store for this project.
type desktopSource struct{}

func (desktopSource) Name() string { return desktopSourceName }

func (desktopSource) Collect(c *collector) { c.desktop() }

func desktopRoot() string {
	if dir := os.Getenv("LORE_FREEBUFF_DESKTOP_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "freebuff-desktop")
}

// desktop reads the project's in-project store and any matching legacy store.
func (c *collector) desktop() {
	inProject := filepath.Join(c.root, ".freebuff", desktopFile)
	if info, err := os.Stat(inProject); err == nil {
		if info.IsDir() {
			c.issue(fmt.Sprintf("%s is a directory, not a SQLite store", inProject))
		} else {
			c.visitDesktop(inProject)
		}
	} else if !os.IsNotExist(err) {
		c.issue(fmt.Sprintf("%s: %v", inProject, err))
	}

	legacy := filepath.Join(desktopRoot(), "projects")
	projects := c.readDir("Freebuff Desktop", legacy)
	for _, dir := range projects {
		if !dir.IsDir() {
			continue
		}
		path := filepath.Join(desktopRoot(), "projects", dir.Name(), desktopFile)
		if c.desktopProject(path) {
			c.visitDesktop(path)
		}
	}
}

// desktopProject reports whether a legacy store belongs to this project. The
// sibling project.json carries the path, so other projects' databases are never
// opened.
func (c *collector) desktopProject(path string) bool {
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "project.json"))
	if err != nil {
		return false
	}
	var meta struct {
		ProjectPath string `json:"projectPath"`
		Database    string `json:"database"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return false
	}
	if meta.Database != "" && !strings.EqualFold(meta.Database, desktopFile) {
		return false
	}
	return samePath(meta.ProjectPath, c.root)
}

func (c *collector) visitDesktop(path string) {
	stamp := desktopStamp(path)
	key := StampVersion + path
	if prev, ok := c.known[key]; ok && prev == stamp {
		return
	}
	c.coverSeen(desktopSourceName)
	sessions, cloud, err := parseDesktop(path, c.matchRoot, c.owns)
	if err != nil {
		// A failed read is not stamped: the next sync retries it, and the issue
		// stays visible instead of the store silently looking empty.
		c.issue(fmt.Sprintf("%s: %v", path, err))
		return
	}
	c.seen[key] = stamp
	c.coverMatched(desktopSourceName)
	c.diag.DesktopRead = true
	c.diag.CloudOnly += cloud
	c.out = append(c.out, sessions...)
}

// desktopStamp folds the write-ahead log into the stamp: the main file can stay
// at its original size while a chat is running, and only the -wal grows.
func desktopStamp(path string) Stamp {
	stamp := Stamp{}
	for _, suffix := range []string{"", "-wal"} {
		info, err := os.Stat(path + suffix)
		if err != nil || info.IsDir() {
			continue
		}
		stamp.Size += info.Size()
		if mod := info.ModTime().UnixNano(); mod > stamp.Mod {
			stamp.Mod = mod
		}
	}
	return stamp
}

// parseDesktop copies the store (with its WAL and shared-memory files) and
// queries the copy, so a running Desktop app is never locked and a torn read of
// a live file is not possible. It also reports how many threads ran in Cloud,
// which is metadata only: their content is never read because it is not there.
func parseDesktop(path, root string, owns func(string) bool) ([]Session, int, error) {
	dir, err := os.MkdirTemp("", "lore-desktop-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(dir)

	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := copyFile(path+suffix, filepath.Join(dir, desktopFile+suffix)); err != nil && suffix == "" {
			return nil, 0, err
		}
	}

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, desktopFile))+"?mode=ro")
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()

	threads, err := desktopThreads(db, root, path, owns)
	if err != nil {
		return nil, 0, err
	}
	if len(threads) == 0 {
		return nil, 0, nil
	}
	byID := make(map[string]*Session, len(threads))
	for _, session := range threads {
		byID[session.ID] = session
	}
	if err := desktopMessages(db, byID, root); err != nil {
		return nil, 0, err
	}

	var out []Session
	cloud := 0
	for _, session := range threads {
		if session.Records == 0 {
			if session.Execution == "cloud" {
				cloud++
			}
			continue
		}
		if len(session.Asked) == 0 && session.Did == "" && len(session.Files) == 0 {
			continue
		}
		if session.Title == "" {
			session.Title = "Untitled session"
		}
		if session.Ended.IsZero() {
			session.Ended = session.Started
		}
		out = append(out, *session)
	}
	return out, cloud, nil
}

func desktopThreads(db *sql.DB, root, file string, owns func(string) bool) ([]*Session, error) {
	rows, err := db.Query(`SELECT id, title, project_path, created_at, updated_at, last_prompt_at, model, execution_target
		FROM threads ORDER BY updated_at`)
	if err != nil {
		// Older stores have neither column; the digest is still useful without
		// them, and Cloud chats cannot be identified there.
		rows, err = db.Query(`SELECT id, title, project_path, created_at, updated_at, last_prompt_at, NULL, NULL
			FROM threads ORDER BY updated_at`)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()

	var out []*Session
	for rows.Next() {
		var (
			id, title, projectPath sql.NullString
			created, updated, last sql.NullInt64
			model, executionTarget sql.NullString
		)
		if err := rows.Scan(&id, &title, &projectPath, &created, &updated, &last, &model, &executionTarget); err != nil {
			return nil, err
		}
		if id.String == "" || !owns(projectPath.String) {
			continue
		}
		session := &Session{
			ID:        id.String,
			Source:    desktopSourceName,
			Title:     strings.TrimSpace(title.String),
			File:      file,
			Model:     strings.TrimSpace(model.String),
			Execution: strings.ToLower(strings.TrimSpace(executionTarget.String)),
		}
		session.Started = msTime(created.Int64)
		session.Ended = msTime(updated.Int64)
		if session.Started.IsZero() {
			session.Started = msTime(last.Int64)
		}
		out = append(out, session)
	}
	return out, rows.Err()
}

// desktopMessages folds one thread's parts_json into the digest. Only text
// parts become asked/result text; tool and change parts contribute file paths.
// Hidden reasoning, compaction summaries and notices are left out.
func desktopMessages(db *sql.DB, sessions map[string]*Session, root string) error {
	rows, err := db.Query(`SELECT thread_id, role, parts_json, ts FROM messages ORDER BY seq`)
	if err != nil {
		return err
	}
	defer rows.Close()

	first := make(map[string]time.Time)
	last := make(map[string]time.Time)
	for rows.Next() {
		var (
			threadID, role, parts sql.NullString
			ts                    sql.NullInt64
		)
		if err := rows.Scan(&threadID, &role, &parts, &ts); err != nil {
			return err
		}
		session, ok := sessions[threadID.String]
		if !ok || parts.String == "" {
			continue
		}
		var blocks []map[string]any
		if json.Unmarshal([]byte(parts.String), &blocks) != nil {
			continue
		}
		if at := msTime(ts.Int64); !at.IsZero() {
			if seen, ok := first[threadID.String]; !ok || at.Before(seen) {
				first[threadID.String] = at
			}
			if at.After(last[threadID.String]) {
				last[threadID.String] = at
			}
		}
		text := clean(desktopText(blocks))
		for _, block := range blocks {
			kind, _ := block["kind"].(string)
			if kind != "tool" && kind != "changes" {
				continue
			}
			// A "changes" part is a diff. A tool part only edits when its tool
			// name says so, so an inspection is not reported as a change.
			edits := kind == "changes" || writeTool(toolName(block))
			for _, file := range desktopFiles(block) {
				if edits {
					addChanged(session, root, file)
				} else {
					addRead(session, root, file)
				}
			}
		}
		session.Records++
		switch role.String {
		case "user":
			if text != "" && !ignorable(text) {
				addAsked(session, text)
			}
		case "assistant":
			if text != "" && !ignorable(text) {
				session.Did = clip(text, didLimit)
			}
		}
	}
	// A message timestamp is stronger evidence than the thread row's
	// updated_at, which also moves when the sidebar or sync state changes.
	for id, session := range sessions {
		if at, ok := first[id]; ok {
			session.Started = at
		}
		if at, ok := last[id]; ok {
			session.Ended = at
		}
	}
	return rows.Err()
}

// desktopText returns the visible text parts. Reasoning, compaction summaries
// and notices are not user or assistant prose.
func desktopText(blocks []map[string]any) string {
	var parts []string
	for _, block := range blocks {
		if block["kind"] != "text" {
			continue
		}
		if text, ok := block["text"].(string); ok {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " ")
}

// desktopFiles pulls the paths a tool or change part touched.
func desktopFiles(block map[string]any) []string {
	var files []string
	if input, ok := block["input"].(map[string]any); ok {
		files = append(files, fileValues(input)...)
		if patch, ok := input["patch"].(string); ok {
			files = append(files, patchFiles(patch)...)
		}
	}
	for _, key := range []string{"files", "changes"} {
		values, ok := block[key].([]any)
		if !ok {
			continue
		}
		for _, value := range values {
			switch item := value.(type) {
			case string:
				files = append(files, item)
			case map[string]any:
				files = append(files, fileValues(item)...)
			}
		}
	}
	return files
}

func fileValues(value map[string]any) []string {
	var files []string
	for _, key := range []string{"file_path", "notebook_path", "path"} {
		if path, ok := value[key].(string); ok && path != "" {
			files = append(files, path)
		}
	}
	return files
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func msTime(value int64) time.Time {
	switch {
	case value > 1e12:
		return time.UnixMilli(value)
	case value > 1e9:
		return time.Unix(value, 0)
	}
	return time.Time{}
}
