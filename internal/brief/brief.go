// Package brief assembles the small, prioritized views of Lore's memory that
// agents and the CLI read: a resuming handoff, a ranked search, and a context
// document that stays inside a byte budget.
package brief

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"lore/internal/bank"
	"lore/internal/render"
	"lore/internal/state"
	"lore/internal/transcripts"
)

// DefaultContextBytes is the context ceiling when the caller does not set one.
// It is large enough for the handoff, decisions, recent results and a useful
// slice of the code map, and small enough to leave room for the task itself.
const DefaultContextBytes = 24000

// Context returns the prioritized memory document, trimmed to maxBytes.
// Order is deliberate: the latest handoff first, then query matches, then the
// wiki's decisions, then recent sessions, then the code map. A fresh agent gets
// the most useful bytes even when the project has years of history.
func Context(root, query string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = DefaultContextBytes
	}
	if maxBytes < 4000 {
		maxBytes = 4000
	}
	st, err := state.Load(root)
	var sections []section
	sections = append(sections, section{name: "prompt", body: render.Prompt(root)})
	if err == nil {
		if block := render.HandoffBlock(st.LatestHandoff()); block != "" {
			sections = append(sections, section{name: "handoff", body: block})
		}
	}
	if strings.TrimSpace(query) != "" {
		sections = append(sections, section{name: "matches", body: Search(root, query, 6)})
	}
	sections = append(sections, section{name: "wiki.md", body: readTrimmed(filepath.Join(root, bank.WikiFile), 16000)})
	if err == nil {
		sections = append(sections, section{name: "recent", body: recentSessions(st, 3)})
	}
	sections = append(sections, section{name: "index.md", body: readTrimmed(filepath.Join(root, bank.IndexFile), 12000)})

	var b strings.Builder
	for _, s := range sections {
		if s.body == "" {
			continue
		}
		header := "\n\n--- " + s.name + " ---\n"
		remaining := maxBytes - b.Len()
		if remaining <= len(header)+80 {
			break
		}
		piece := s.body
		if len(piece) > remaining-len(header) {
			piece = trimTo(piece, remaining-len(header)-40) + "\n… (truncated; read the file for the rest)"
		}
		b.WriteString(header)
		b.WriteString(piece)
		if b.Len() >= maxBytes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

type section struct {
	name string
	body string
}

func readTrimmed(path string, limit int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "(missing)"
	}
	text := string(raw)
	if len(text) > limit {
		text = trimTo(text, limit) + "\n… (truncated; read the file for the rest)"
	}
	return text
}

func trimTo(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := text[:limit]
	if i := strings.LastIndex(cut, "\n"); i > 0 {
		return cut[:i]
	}
	// Do not split a multi-byte rune at the byte boundary. DecodeLastRune
	// reports a leading byte that has no completed sequence as an error with
	// size 1; strip that byte and try again.
	for len(cut) > 0 {
		_, size := utf8.DecodeLastRuneInString(cut)
		if size > 1 || cut[len(cut)-1] < utf8.RuneSelf {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut
}

// Recent is the resuming-a-session view: the latest handoff, then where the
// last chats left off. It says what Lore cannot know (whether the work
// finished) instead of implying a session is complete. An optional byte budget
// keeps the CLI and MCP ceiling honest.
func Recent(root string, maxBytes ...int) string {
	st, err := state.Load(root)
	if err != nil {
		return "Lore could not read its state: " + err.Error()
	}
	var b strings.Builder
	b.WriteString("Where the last sessions left off in " + root + ":\n")
	if block := render.HandoffBlock(st.LatestHandoff()); block != "" {
		b.WriteString("\n" + block + "\n")
	}
	b.WriteString(recentSessions(st, 3))
	if matches, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md")); len(matches) > 0 {
		fmt.Fprintf(&b, "\n%d preserved block(s) in .lore/conflicts need review.\n", len(matches))
	}
	if len(st.Diagnostics.Conflicts) > 0 {
		b.WriteString("\nPreserved blocks to review:\n")
		for _, conflict := range st.Diagnostics.Conflicts {
			b.WriteString("- " + conflict + "\n")
		}
	}
	if len(st.Diagnostics.Issues) > 0 {
		b.WriteString("\nCould not read:\n")
		for _, issue := range st.Diagnostics.Issues {
			if strings.Contains(issue, "was edited outside Lore") {
				continue
			}
			b.WriteString("- " + issue + "\n")
		}
	}
	if st.Diagnostics.CloudOnly > 0 {
		fmt.Fprintf(&b, "\n%d chat(s) ran in Freebuff Cloud and have no local transcript.\n", st.Diagnostics.CloudOnly)
	}
	if len(st.Notes) > 0 {
		b.WriteString("\nRecent decisions:\n")
		start := len(st.Notes) - 5
		if start < 0 {
			start = 0
		}
		for i := len(st.Notes) - 1; i >= start; i-- {
			fmt.Fprintf(&b, "- %s — %s\n", st.Notes[i].At.Format("2 Jan 2006"), st.Notes[i].Text)
		}
	}
	b.WriteString("\nLore records what was asked and which files were touched, not whether the work finished. Check those files before continuing.\n")
	text := strings.TrimSpace(b.String())
	limit := DefaultContextBytes
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = maxBytes[0]
	}
	if len(text) > limit {
		const suffix = "\n… (truncated; read the files for the rest)"
		if limit <= len(suffix) {
			return suffix[:limit]
		}
		text = trimTo(text, limit-len(suffix)) + suffix
	}
	return text
}

func recentSessions(st *state.State, limit int) string {
	var b strings.Builder
	sessions := st.RecentSessions(limit)
	if len(sessions) == 0 {
		b.WriteString("- No captured sessions yet.\n")
	}
	for _, session := range sessions {
		when := session.Ended
		if when.IsZero() {
			when = session.Started
		}
		label := "unknown date"
		if !when.IsZero() {
			label = when.Format("2 Jan 2006 15:04")
		}
		title := session.Title
		if title == "" {
			title = "Untitled session"
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s\n", label, session.Source, title)
		if len(session.Asked) > 0 {
			fmt.Fprintf(&b, "  Last request: %s\n", session.Asked[len(session.Asked)-1])
		}
		if session.Did != "" {
			fmt.Fprintf(&b, "  Result: %s\n", clipRunes(session.Did, 300))
		}
		if len(session.Changed) > 0 {
			fmt.Fprintf(&b, "  Changed: %s%s\n", strings.Join(session.Changed, ", "), moreFiles(session.ChangedMore))
		}
		if len(session.Read) > 0 {
			fmt.Fprintf(&b, "  Read: %s%s\n", strings.Join(session.Read, ", "), moreFiles(session.ReadMore))
		}
		if len(session.Changed) == 0 && len(session.Read) == 0 && len(session.Files) > 0 {
			fmt.Fprintf(&b, "  Touched: %s\n", strings.Join(session.Files, ", "))
		}
		if session.Commit != "" {
			fmt.Fprintf(&b, "  Landed in: %s", session.Commit)
			if session.CommitSubject != "" {
				fmt.Fprintf(&b, " %s", session.CommitSubject)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// Search ranks session digests first, then notes, then exact lines in the
// committed memory files. A session hit is shown as a small block with its
// result, files and landed commit, so a match is immediately usable.
func Search(root, query string, limit int) string {
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	q, err := parseQuery(query)
	if err != nil {
		return err.Error()
	}
	st, stateErr := state.Load(root)
	var sessions []scored
	if stateErr == nil {
		for _, session := range st.Sessions {
			if session.Empty() || st.ForgotSession(session.Source, session.ID) {
				continue
			}
			if score, ok := q.scoreSession(session); ok {
				sessions = append(sessions, scored{session: session, score: score})
			}
		}
	}
	sessions = rankSessions(sessions, limit)

	var b strings.Builder
	for _, hit := range sessions {
		writeSessionHit(&b, hit.session, q)
	}
	if stateErr == nil {
		writeHandoffHits(&b, st, q, 5)
		writeNoteHits(&b, st, q, limit)
	}
	writeFileHits(&b, root, q, 12)
	if len(sessions) == 0 {
		// Projects synced before session digests lived in state still have
		// their full history in the local journal. Search it only when no
		// session matched, so the ranked hits are not duplicated.
		writeJournalHits(&b, root, q, 12)
	}
	if b.Len() == 0 {
		return "No matches in the session digests, the notes or the memory files."
	}
	return strings.TrimSpace(b.String())
}

type scored struct {
	session transcripts.Session
	score   int
}

// rankSessions keeps project search and archive search on the same ordering:
// score first, then the newest session.
func rankSessions(sessions []scored, limit int) []scored {
	sort.SliceStable(sessions, func(a, b int) bool {
		if sessions[a].score != sessions[b].score {
			return sessions[a].score > sessions[b].score
		}
		return sessionEnd(sessions[a].session).After(sessionEnd(sessions[b].session))
	})
	if len(sessions) > limit {
		sessions = sessions[:limit]
	}
	return sessions
}

type query struct {
	terms   []string
	phrases []string
	source  string
	file    string
	after   time.Time
	raw     string
	bonus   string
}

func parseQuery(raw string) (query, error) {
	q := query{raw: strings.TrimSpace(raw)}
	var parts []string
	for i := 0; i < len(q.raw); i++ {
		for i < len(q.raw) && (q.raw[i] == ' ' || q.raw[i] == '\t') {
			i++
		}
		if i >= len(q.raw) {
			break
		}
		if q.raw[i] == '"' {
			i++
			start := i
			for i < len(q.raw) && q.raw[i] != '"' {
				i++
			}
			if phrase := strings.TrimSpace(q.raw[start:i]); phrase != "" {
				q.phrases = append(q.phrases, strings.ToLower(phrase))
			}
			continue
		}
		start := i
		for i < len(q.raw) && q.raw[i] != ' ' && q.raw[i] != '\t' {
			i++
		}
		parts = append(parts, q.raw[start:i])
	}
	for _, part := range parts {
		lower := strings.ToLower(part)
		switch {
		case strings.HasPrefix(lower, "source:"):
			q.source = strings.TrimSpace(strings.TrimPrefix(lower, "source:"))
		case strings.HasPrefix(lower, "file:"):
			q.file = strings.TrimSpace(strings.TrimPrefix(lower, "file:"))
		case strings.HasPrefix(lower, "after:"):
			value := strings.TrimPrefix(lower, "after:")
			var when time.Time
			for _, layout := range []string{"2006-01-02", "2006-01", "2006"} {
				if parsed, err := time.Parse(layout, value); err == nil {
					when = parsed
					break
				}
			}
			if when.IsZero() {
				return q, fmt.Errorf("after: wants a date like 2026-11 or 2026-11-22")
			}
			q.after = when
		default:
			q.terms = append(q.terms, lower)
		}
	}
	if len(q.terms) == 0 && len(q.phrases) == 0 {
		return q, fmt.Errorf("give at least one search term, for example `lore search \"sync lock\"`")
	}
	if len(q.phrases) == 0 && len(q.terms) > 1 {
		// All terms are still required; an exact run of them is a ranking
		// bonus, not a filter. "sync lock" then beats a session that merely
		// mentions both words in different paragraphs.
		q.bonus = strings.Join(q.terms, " ")
	}
	return q, nil
}

func (q query) matches(text string) bool {
	lower := strings.ToLower(text)
	for _, term := range q.terms {
		if !strings.Contains(lower, term) {
			return false
		}
	}
	for _, phrase := range q.phrases {
		if !strings.Contains(lower, phrase) {
			return false
		}
	}
	return true
}

func (q query) scoreSession(session transcripts.Session) (int, bool) {
	if q.source != "" && !strings.EqualFold(session.Source, q.source) {
		return 0, false
	}
	if q.file != "" {
		found := false
		files := session.Files
		if len(files) == 0 {
			files = append(append([]string{}, session.Changed...), session.Read...)
		}
		for _, file := range files {
			if strings.Contains(strings.ToLower(file), q.file) {
				found = true
				break
			}
		}
		if !found {
			return 0, false
		}
	}
	when := sessionEnd(session)
	if !q.after.IsZero() && when.Before(q.after) {
		return 0, false
	}
	text := strings.Join([]string{session.Title, session.Did, session.Source, session.Model, session.Commit, session.CommitSubject}, "\n")
	text += "\n" + strings.Join(session.Asked, "\n") + "\n" + strings.Join(session.Files, "\n")
	text += "\n" + strings.Join(session.Changed, "\n") + "\n" + strings.Join(session.Read, "\n")
	if !q.matches(text) {
		return 0, false
	}
	score := len(q.terms) * 10
	lower := strings.ToLower(text)
	for _, phrase := range q.phrases {
		if strings.Contains(lower, phrase) {
			score += 30
		}
	}
	if q.bonus != "" && strings.Contains(lower, q.bonus) {
		score += 25
	}
	if q.file != "" {
		score += 8
	}
	if q.source != "" {
		score += 4
	}
	if !when.IsZero() {
		days := time.Since(when).Hours() / 24
		if days < 0 {
			days = 0
		}
		score += int(20 - days/30)
	}
	return score, true
}

func sessionEnd(session transcripts.Session) time.Time {
	if !session.Ended.IsZero() {
		return session.Ended
	}
	return session.Started
}

func writeSessionHit(b *strings.Builder, session transcripts.Session, q query) {
	when := sessionEnd(session)
	label := "unknown date"
	if !when.IsZero() {
		label = when.Format("2 Jan 2006")
	}
	title := session.Title
	if title == "" {
		title = "Untitled session"
	}
	fmt.Fprintf(b, "## %s · %s · %s\n", label, session.Source, title)
	snippet := sessionSnippet(session, q)
	if snippet != "" {
		fmt.Fprintf(b, "Result: %s\n", snippet)
	}
	if len(session.Changed) > 0 {
		fmt.Fprintf(b, "Changed: %s%s\n", strings.Join(session.Changed, ", "), moreFiles(session.ChangedMore))
	} else if len(session.Files) > 0 {
		fmt.Fprintf(b, "Files: %s%s\n", strings.Join(session.Files, ", "), moreFiles(0))
	}
	if session.Commit != "" {
		fmt.Fprintf(b, "Landed in: %s", session.Commit)
		if session.CommitSubject != "" {
			fmt.Fprintf(b, " %s", session.CommitSubject)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

func sessionSnippet(session transcripts.Session, q query) string {
	if session.Did != "" && q.matches(session.Did) {
		return clipRunes(session.Did, 320)
	}
	for i := len(session.Asked) - 1; i >= 0; i-- {
		if q.matches(session.Asked[i]) {
			return "Asked: " + clipRunes(session.Asked[i], 280)
		}
	}
	if len(session.Changed) > 0 {
		return "Changed: " + strings.Join(session.Changed, ", ")
	}
	return ""
}

func writeHandoffHits(b *strings.Builder, st *state.State, q query, limit int) {
	count := 0
	for i := len(st.Handoffs) - 1; i >= 0 && count < limit; i-- {
		h := st.Handoffs[i]
		if q.source != "" && !strings.EqualFold(h.Source, q.source) {
			continue
		}
		if q.file != "" || (!q.after.IsZero() && h.At.Before(q.after)) {
			continue
		}
		parts := []string{h.Summary, h.Card}
		parts = append(parts, h.Next...)
		parts = append(parts, h.Avoid...)
		parts = append(parts, h.Open...)
		if !q.matches(strings.Join(parts, "\n")) {
			continue
		}
		if count == 0 {
			b.WriteString("## Handoffs\n\n")
		}
		fmt.Fprintf(b, "- %s — %s\n", h.At.Format("2 Jan 2006"), h.Summary)
		count++
	}
	if count > 0 {
		b.WriteString("\n")
	}
}

func writeNoteHits(b *strings.Builder, st *state.State, q query, limit int) {
	if q.source != "" || q.file != "" {
		return
	}
	count := 0
	for i := len(st.Notes) - 1; i >= 0 && count < limit; i-- {
		note := st.Notes[i]
		if !q.after.IsZero() && note.At.Before(q.after) {
			continue
		}
		if !q.matches(note.Text) {
			continue
		}
		if count == 0 {
			b.WriteString("## Notes\n\n")
		}
		fmt.Fprintf(b, "- %s — %s\n", note.At.Format("2 Jan 2006"), note.Text)
		count++
	}
	if count > 0 {
		b.WriteString("\n")
	}
}

func writeJournalHits(b *strings.Builder, root string, q query, limit int) {
	if q.source != "" || q.file != "" || !q.after.IsZero() {
		return
	}
	raw, err := os.ReadFile(bank.JournalPath(root))
	if err != nil {
		return
	}
	count := 0
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !q.matches(line) {
			continue
		}
		if count == 0 {
			b.WriteString("## Journal lines\n\n")
		}
		fmt.Fprintf(b, "- %s:%d: %s\n", bank.JournalRel, i+1, clipRunes(line, 240))
		count++
		if count >= limit {
			break
		}
	}
	if count > 0 {
		b.WriteString("\n")
	}
}

func writeFileHits(b *strings.Builder, root string, q query, limit int) {
	if q.source != "" || q.file != "" || !q.after.IsZero() {
		return
	}
	count := 0
	for _, name := range bank.Files {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || !q.matches(line) {
				continue
			}
			if count == 0 {
				b.WriteString("## Memory lines\n\n")
			}
			fmt.Fprintf(b, "- %s:%d: %s\n", name, i+1, clipRunes(line, 240))
			count++
			if count >= limit {
				return
			}
		}
	}
	if count > 0 {
		b.WriteString("\n")
	}
}

func moreFiles(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf(" (+%d more)", n)
}

func clipRunes(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
