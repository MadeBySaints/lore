package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lore/internal/bank"
	"lore/internal/harness"
	"lore/internal/render"
	"lore/internal/state"
	"lore/internal/transcripts"
)

func TestSyncCreatesAProjectShimAndAPortableAgentBlock(t *testing.T) {
	root := demoProject(t)
	if _, err := Sync(root, time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(render.ShimPath(root)); err != nil {
		t.Fatalf("project shim missing: %v", err)
	}
	agents := read(t, filepath.Join(root, bank.AgentsFile))
	if !strings.Contains(agents, ".lore/bin/lore") {
		t.Fatalf("AGENTS.md does not name the project launcher:\n%s", agents)
	}
	if strings.Contains(agents, `build\lore.exe`) || strings.Contains(agents, `build/lore.exe`) {
		t.Fatalf("AGENTS.md points at this checkout's build path:\n%s", agents)
	}
	if strings.Contains(agents, root) {
		t.Fatalf("AGENTS.md is not portable: it embeds %s:\n%s", root, agents)
	}
}

func TestHandoffIsPinnedAndInjectedAtSessionStart(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Handoff(root, state.Handoff{
		Summary: "The queue is wired, but the installer is untested.",
		Next:    []string{"Run the Windows installer"},
		Avoid:   []string{"Do not rewrite the dashboard"},
		Open:    []string{"Which port should the tray use?"},
		Source:  "codex",
		Author:  "codex",
		Card:    "https://boardhydra.com/app/board?card=abc",
	}, now); err != nil {
		t.Fatal(err)
	}
	wiki := read(t, filepath.Join(root, bank.WikiFile))
	for _, want := range []string{"Where we left off", "Run the Windows installer", "Do not rewrite the dashboard", "Which port", "Card: <https://boardhydra.com/app/board?card=abc>"} {
		if !strings.Contains(wiki, want) {
			t.Fatalf("wiki.md is missing %q:\n%s", want, wiki)
		}
	}
	if _, err := Handoff(root, state.Handoff{Summary: "A bad card link", Card: "http://boardhydra.com/card/1"}, now); err == nil {
		t.Fatal("a non-https card link was accepted")
	}
	agents := read(t, filepath.Join(root, bank.AgentsFile))
	if !strings.Contains(agents, "Where we left off") {
		t.Fatalf("handoff is not in the committed agent block:\n%s", agents)
	}
	out, err := HandleHook(root, HookInput{HookEventName: "SessionStart"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Run the Windows installer") {
		t.Fatalf("session start did not inject the handoff:\n%s", out)
	}
}

func TestForgetSessionRemovesItAndLeavesATombstone(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	st.Sessions = append(st.Sessions, transcripts.Session{
		ID: "secret", Source: "codex", Title: "Pasted a token", Asked: []string{"record this"}, Ended: now,
	})
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(root, bank.WikiFile)), "Pasted a token") {
		t.Fatal("fixture session did not reach the wiki")
	}
	result, removed, err := Forget(root, "codex", "secret", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 || result.Sessions != 0 {
		t.Fatalf("forget result = %d removed, %+v", removed, result)
	}
	if strings.Contains(read(t, filepath.Join(root, bank.WikiFile)), "Pasted a token") {
		t.Fatal("forgotten session is still rendered")
	}
	st, err = state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Sessions) != 0 || !st.ForgotSession("codex", "secret") {
		t.Fatalf("state = %+v", st)
	}
}

func TestSyncLeavesMarkerLookingProseAlone(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, bank.AgentsFile)
	prose := "These are my notes.\n\n" + bank.StartMarker + "\nThis is prose, not the managed block.\n" + bank.EndMarker + "\n\n"
	if err := os.WriteFile(path, []byte(prose+read(t, path)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	text := read(t, path)
	if !strings.Contains(text, "This is prose, not the managed block.") {
		t.Fatalf("marker-looking prose was overwritten:\n%s", text)
	}
	if strings.Count(text, "## Project memory (Lore)") != 1 {
		t.Fatalf("managed block was duplicated:\n%s", text)
	}
}

func TestSyncRecoversABareManagedBlockWithoutDuplicatingMarkers(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, bank.AgentsFile)
	bare := "# Notes\n\n" + bank.StartMarker + "\n" + bank.EndMarker + "\n"
	if err := os.WriteFile(path, []byte(bare), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Sync(root, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	text := read(t, path)
	if strings.Count(text, bank.StartMarker) != 1 || strings.Count(text, bank.EndMarker) != 1 {
		t.Fatalf("bare managed block was duplicated:\n%s", text)
	}
	if !strings.Contains(text, "## Project memory (Lore)") {
		t.Fatalf("managed block was not restored:\n%s", text)
	}
	if len(result.Conflicts) == 0 {
		t.Fatal("the hand-edited bare block was not reported")
	}
	conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "AGENTS.md.*.md"))
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %v", conflicts)
	}
}

func TestSyncDoesNotTreatCRLFAsAnExternalEdit(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, bank.WikiFile)
	raw := read(t, path)
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(raw, "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Sync(root, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != 0 || len(result.Conflicts) != 0 {
		t.Fatalf("CRLF was reported as an external edit: issues=%+v conflicts=%+v", result.Issues, result.Conflicts)
	}
	if conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md")); len(conflicts) != 0 {
		t.Fatalf("CRLF created conflict copies: %v", conflicts)
	}
}

func TestDoctorReportsMissingInstructionTargets(t *testing.T) {
	root := demoProject(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, exe); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	report, err := Doctor(root, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, check := range report.Checks {
		if check.Name == "instruction targets" && check.Status == "warn" {
			found = true
		}
	}
	if !found {
		t.Fatalf("a missing target was not reported: %+v", report.Checks)
	}
	if _, err := Doctor(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("doctor --fix did not restore the target: %v", err)
	}
}

func TestDoctorWarnsAboutALegacyCursorTarget(t *testing.T) {
	root := demoProject(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, exe); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, ".cursor", "rules", "lore.mdc")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	block := bank.MarkManaged(bank.StartMarker + "\nCUSTOM LEGACY RULE\n" + bank.EndMarker)
	if err := os.WriteFile(legacy, []byte("---\ndescription: Lore project memory\nalwaysApply: true\n---\n\n"+block+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := Doctor(root, false)
	if err != nil {
		t.Fatal(err)
	}
	warned := false
	for _, check := range report.Checks {
		if check.Name == "legacy Cursor target" && check.Status == "warn" {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("a legacy Cursor target was not reported: %+v", report.Checks)
	}
	if _, err := Doctor(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("doctor --fix left the legacy target: %v", err)
	}
	conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", ".cursor_rules_lore.mdc.*.md"))
	if len(conflicts) != 1 || !strings.Contains(read(t, conflicts[0]), "CUSTOM LEGACY RULE") {
		t.Fatalf("the unhashed legacy block was not preserved: %v", conflicts)
	}
}

func TestDoctorDetectsAnEmptyInstructionBlock(t *testing.T) {
	root := demoProject(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, exe); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "CLAUDE.md")
	text := read(t, path)
	start := strings.Index(text, bank.StartMarker)
	end := strings.Index(text, bank.EndMarker)
	if start < 0 || end < start {
		t.Fatalf("target has no block:\n%s", text)
	}
	if err := os.WriteFile(path, []byte(text[:start]+bank.StartMarker+"\n<!-- intentionally empty -->\n"+bank.EndMarker+text[end+len(bank.EndMarker):]), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := Doctor(root, false)
	if err != nil {
		t.Fatal(err)
	}
	warned := false
	for _, check := range report.Checks {
		if check.Name == "instruction targets" && check.Status == "warn" {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("an empty target was reported healthy: %+v", report.Checks)
	}
	if _, err := Doctor(root, true); err != nil {
		t.Fatal(err)
	}
	if missing := harness.MissingInstructionTargets(root); len(missing) != 0 {
		t.Fatalf("--fix did not restore the target: %v", missing)
	}
}

func TestMarkerTextInANoteDoesNotCorruptTheWiki(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	note := "A note may quote " + bank.EndMarker + " without ending the block."
	if _, _, err := Remember(root, note, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	text := read(t, filepath.Join(root, bank.WikiFile))
	if strings.Count(text, bank.StartMarker) != 1 || strings.Count(text, bank.EndMarker) != 1 {
		t.Fatalf("a note marker changed the managed block:\n%s", text)
	}
	if !strings.Contains(text, "&lt;!-- lore:end --&gt;") {
		t.Fatalf("the note marker was not escaped:\n%s", text)
	}
}

func TestAnnotateBackfillsCommitSubjects(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := demoProject(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(root, "queue.go"), []byte("package demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "queue.go")
	run("commit", "-qm", "Land the queue")
	hash := run("rev-parse", "--short=7", "HEAD")
	now := time.Now()
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	st.Sessions = append(st.Sessions, transcripts.Session{
		ID: "linked", Source: "codex", Title: "Queue work", Asked: []string{"queue"},
		Ended: now, Commit: hash, Files: []string{"queue.go"},
	})
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	st, err = state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Sessions) != 1 || st.Sessions[0].CommitSubject != "Land the queue" {
		t.Fatalf("backfilled subject = %+v", st.Sessions)
	}
}

func TestSyncPreservesAnEditedManagedBlock(t *testing.T) {
	root := demoProject(t)
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	if _, err := Sync(root, now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, bank.WikiFile)
	raw := read(t, path)
	edited := strings.Replace(raw, "## Decisions and notes", "## Notes I edited by hand", 1)
	if edited == raw {
		t.Fatal("fixture did not find the generated heading")
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Sync(root, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(result.Conflicts, "\n"), "edited outside Lore") {
		t.Fatalf("sync did not report the conflict: %+v", result.Conflicts)
	}
	conflicts, _ := filepath.Glob(filepath.Join(root, ".lore", "conflicts", "*.md"))
	if len(conflicts) != 1 {
		t.Fatalf("conflict copies = %v", conflicts)
	}
	conflict := read(t, conflicts[0])
	if !strings.Contains(conflict, "## Notes I edited by hand") {
		t.Fatalf("conflict copy does not hold the hand edit:\n%s", conflict)
	}
	if strings.Contains(read(t, path), "## Notes I edited by hand") {
		t.Fatal("the hand edit was not replaced by the generated block")
	}
	status, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	if status.ConflictCount != 1 {
		t.Fatalf("status conflict count = %d, want 1", status.ConflictCount)
	}
}

func TestInspectClassifiesALegacyConflictIssue(t *testing.T) {
	root := demoProject(t)
	if _, err := Sync(root, time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	// Older state recorded the conflict only in Issues, with the copy on disk.
	if err := os.MkdirAll(filepath.Join(root, ".lore", "conflicts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".lore", "conflicts", "wiki.md.x.md"), []byte("old block\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st.Diagnostics.Issues = append(st.Diagnostics.Issues, "wiki.md was edited outside Lore; the previous block was saved to .lore/conflicts/wiki.md.x.md")
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	status, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Issues) != 0 {
		t.Fatalf("legacy conflict is still an unreadable issue: %+v", status.Issues)
	}
	if len(status.Conflicts) != 1 || !strings.Contains(status.Conflicts[0], "edited outside Lore") {
		t.Fatalf("legacy conflict was not moved: %+v", status.Conflicts)
	}
}

func TestDoctorMarkerCheckIgnoresProseMentions(t *testing.T) {
	text := "<!-- lore:start -->\nmanaged\n<!-- lore:end -->\n\nThe docs quote `<!-- lore:start -->` and `<!-- lore:end -->`."
	starts, ends, startLine, endLine := markerLines(text)
	if starts != 1 || ends != 1 || startLine != 0 || endLine != 2 {
		t.Fatalf("markers = %d/%d at %d/%d", starts, ends, startLine, endLine)
	}
}

func TestDoctorReportsAHealthyInstalledProject(t *testing.T) {
	root := demoProject(t)
	if _, err := Install(root, filepath.Join(t.TempDir(), "lore.exe")); err != nil {
		t.Fatal(err)
	}
	// The fake executable path does not exist; use the test binary instead of
	// claiming the MCP command is healthy.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, exe); err != nil {
		t.Fatal(err)
	}
	report, err := Doctor(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK {
		for _, check := range report.Checks {
			if check.Status == "fail" {
				t.Errorf("doctor fail: %s: %s", check.Name, check.Detail)
			}
		}
		t.Fatalf("doctor reported a healthy project as unhealthy: %+v", report)
	}
}
