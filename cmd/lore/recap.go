package main

import (
	"flag"
	"fmt"
	"sort"
	"strings"
	"time"

	"lore/internal/project"
	"lore/internal/state"
	"lore/internal/transcripts"
)

// recapSession is one stored digest in the window, with its landing commit.
type recapSession struct {
	At            time.Time `json:"at"`
	Source        string    `json:"source"`
	Title         string    `json:"title"`
	Did           string    `json:"did,omitempty"`
	Changed       []string  `json:"changed,omitempty"`
	Commit        string    `json:"commit,omitempty"`
	CommitSubject string    `json:"commitSubject,omitempty"`
}

type recapCommit struct {
	Hash    string    `json:"hash"`
	Subject string    `json:"subject"`
	When    time.Time `json:"when"`
}

type recapNote struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

type recapHandoff struct {
	At      time.Time `json:"at"`
	Summary string    `json:"summary"`
	Next    []string  `json:"next,omitempty"`
	Avoid   []string  `json:"avoid,omitempty"`
	Open    []string  `json:"open,omitempty"`
}

// recapReport is assembled only from stored digests, commits, notes and
// handoffs. It does not ask a model to summarize anything.
type recapReport struct {
	Name          string         `json:"name"`
	Root          string         `json:"root"`
	Since         time.Time      `json:"since"`
	Until         time.Time      `json:"until"`
	Sessions      []recapSession `json:"sessions"`
	Commits       []recapCommit  `json:"commits"`
	Notes         []recapNote    `json:"notes"`
	Handoffs      []recapHandoff `json:"handoffs"`
	LatestHandoff *recapHandoff  `json:"latestHandoff,omitempty"`
}

func sessionAt(session transcripts.Session) time.Time {
	if !session.Ended.IsZero() {
		return session.Ended
	}
	return session.Started
}

// buildRecap filters the stored history to one window. Sessions already
// forgotten are skipped, exactly as search and the memory files skip them.
func buildRecap(name, root string, st *state.State, commits []project.Commit, since, until time.Time) recapReport {
	report := recapReport{
		Name:  name,
		Root:  root,
		Since: since,
		Until: until,
	}
	for _, session := range st.Sessions {
		at := sessionAt(session)
		if at.IsZero() || at.Before(since) || at.After(until) {
			continue
		}
		if session.Empty() || st.ForgotSession(session.Source, session.ID) {
			continue
		}
		title := session.Title
		if title == "" {
			title = "Untitled session"
		}
		report.Sessions = append(report.Sessions, recapSession{
			At:            at,
			Source:        session.Source,
			Title:         title,
			Did:           session.Did,
			Changed:       append([]string{}, session.Changed...),
			Commit:        session.Commit,
			CommitSubject: session.CommitSubject,
		})
	}
	sort.SliceStable(report.Sessions, func(a, b int) bool {
		return report.Sessions[a].At.After(report.Sessions[b].At)
	})
	for _, commit := range commits {
		if commit.When.Before(since) || commit.When.After(until) {
			continue
		}
		report.Commits = append(report.Commits, recapCommit{
			Hash:    project.ShortHash(commit.Hash),
			Subject: commit.Subject,
			When:    commit.When,
		})
	}
	sort.SliceStable(report.Commits, func(a, b int) bool {
		return report.Commits[a].When.After(report.Commits[b].When)
	})
	for _, note := range st.Notes {
		if note.At.Before(since) || note.At.After(until) {
			continue
		}
		report.Notes = append(report.Notes, recapNote{At: note.At, Text: note.Text})
	}
	sort.SliceStable(report.Notes, func(a, b int) bool {
		return report.Notes[a].At.After(report.Notes[b].At)
	})
	for _, handoff := range st.Handoffs {
		if handoff.At.Before(since) || handoff.At.After(until) {
			continue
		}
		report.Handoffs = append(report.Handoffs, recapHandoff{
			At:      handoff.At,
			Summary: handoff.Summary,
			Next:    append([]string{}, handoff.Next...),
			Avoid:   append([]string{}, handoff.Avoid...),
			Open:    append([]string{}, handoff.Open...),
		})
	}
	sort.SliceStable(report.Handoffs, func(a, b int) bool {
		return report.Handoffs[a].At.After(report.Handoffs[b].At)
	})
	if latest := st.LatestHandoff(); latest != nil {
		report.LatestHandoff = &recapHandoff{
			At:      latest.At,
			Summary: latest.Summary,
			Next:    append([]string{}, latest.Next...),
			Avoid:   append([]string{}, latest.Avoid...),
			Open:    append([]string{}, latest.Open...),
		}
	}
	return report
}

func cmdRecap(args []string) {
	fs := flag.NewFlagSet("recap", flag.ExitOnError)
	projectPath := fs.String("project", "", "project folder")
	days := fs.Int("days", 7, "calendar days to include, including today")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	if *days < 1 || *days > 365 {
		fatal("--days wants a number from 1 to 365")
	}
	root := projectRoot(*projectPath)
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(*days - 1))
	st, err := state.Load(root)
	if err != nil {
		fatal("%v", err)
	}
	commits := project.RecentCommits(root, since)
	report := buildRecap(rootName(root), root, st, commits, since, now)
	if *jsonOut {
		printJSON(report)
		return
	}
	fmt.Print(formatRecap(report))
}

// rootName uses the folder's base name for the heading. The dashboard's
// display name is not stored with the state, and recap has no config lookup of
// its own.
func rootName(root string) string {
	root = strings.TrimRight(root, `\/`)
	if i := strings.LastIndexAny(root, `\/`); i >= 0 && i+1 < len(root) {
		return root[i+1:]
	}
	return root
}

func formatRecap(report recapReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Recap for %s · %s\n", report.Name, windowLabel(report.Since, report.Until))
	if len(report.Sessions) == 0 && len(report.Commits) == 0 && len(report.Notes) == 0 && len(report.Handoffs) == 0 {
		b.WriteString("\nNo recorded activity in this window.\n")
	}
	if len(report.Sessions) > 0 {
		fmt.Fprintf(&b, "\nSessions (%d)\n", len(report.Sessions))
		for i, session := range report.Sessions {
			if i == 20 {
				fmt.Fprintf(&b, "- … %d more\n", len(report.Sessions)-20)
				break
			}
			fmt.Fprintf(&b, "- %s · %s · %s\n", session.At.Format("2 Jan 2006"), session.Source, session.Title)
			if session.Did != "" {
				fmt.Fprintf(&b, "  Result: %s\n", recapClip(session.Did, 240))
			}
			if len(session.Changed) > 0 {
				fmt.Fprintf(&b, "  Changed: %s\n", recapClip(strings.Join(session.Changed, ", "), 240))
			}
			if session.Commit != "" {
				fmt.Fprintf(&b, "  Landed in: %s %s\n", session.Commit, session.CommitSubject)
			}
		}
	}
	if len(report.Commits) > 0 {
		fmt.Fprintf(&b, "\nWork landed (%d commit(s))\n", len(report.Commits))
		for i, commit := range report.Commits {
			if i == 20 {
				fmt.Fprintf(&b, "- … %d more\n", len(report.Commits)-20)
				break
			}
			fmt.Fprintf(&b, "- %s %s (%s)\n", commit.Hash, commit.Subject, commit.When.Format("2 Jan"))
		}
	}
	if len(report.Notes) > 0 {
		fmt.Fprintf(&b, "\nDecisions (%d)\n", len(report.Notes))
		for i, note := range report.Notes {
			if i == 20 {
				fmt.Fprintf(&b, "- … %d more\n", len(report.Notes)-20)
				break
			}
			fmt.Fprintf(&b, "- %s — %s\n", note.At.Format("2 Jan 2006"), recapClip(note.Text, 240))
		}
	}
	if len(report.Handoffs) > 0 {
		fmt.Fprintf(&b, "\nHandoffs (%d)\n", len(report.Handoffs))
		for i, handoff := range report.Handoffs {
			if i == 10 {
				fmt.Fprintf(&b, "- … %d more\n", len(report.Handoffs)-10)
				break
			}
			writeRecapHandoff(&b, handoff)
		}
	}
	if report.LatestHandoff != nil && (len(report.Handoffs) == 0 || !report.LatestHandoff.At.Equal(report.Handoffs[0].At)) {
		b.WriteString("\nLatest handoff (older than this window)\n")
		writeRecapHandoff(&b, *report.LatestHandoff)
	}
	b.WriteString("\nExtracted from stored sessions, commits, notes and handoffs; nothing inferred.\n")
	return b.String()
}

func writeRecapHandoff(b *strings.Builder, handoff recapHandoff) {
	fmt.Fprintf(b, "- %s — %s\n", handoff.At.Format("2 Jan 2006"), recapClip(handoff.Summary, 400))
	if len(handoff.Next) > 0 {
		fmt.Fprintf(b, "  Next: %s\n", recapClip(strings.Join(handoff.Next, "; "), 400))
	}
	if len(handoff.Avoid) > 0 {
		fmt.Fprintf(b, "  Avoid: %s\n", recapClip(strings.Join(handoff.Avoid, "; "), 400))
	}
	if len(handoff.Open) > 0 {
		fmt.Fprintf(b, "  Open: %s\n", recapClip(strings.Join(handoff.Open, "; "), 400))
	}
}

func windowLabel(since, until time.Time) string {
	if since.IsZero() || until.IsZero() {
		return "no window"
	}
	switch {
	case since.Year() == until.Year() && since.Month() == until.Month():
		return fmt.Sprintf("%d–%d %s %d", since.Day(), until.Day(), until.Month().String()[:3], until.Year())
	case since.Year() == until.Year():
		return fmt.Sprintf("%d %s – %d %s %d", since.Day(), since.Month().String()[:3], until.Day(), until.Month().String()[:3], until.Year())
	default:
		return fmt.Sprintf("%d %s %d – %d %s %d", since.Day(), since.Month().String()[:3], since.Year(), until.Day(), until.Month().String()[:3], until.Year())
	}
}

func recapClip(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
