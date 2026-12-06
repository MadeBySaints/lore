// Command lore keeps a project's memory in AGENTS.md, wiki.md and index.md.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/brief"
	"lore/internal/config"
	"lore/internal/engine"
	"lore/internal/fsutil"
	"lore/internal/mcp"
	"lore/internal/proc"
	"lore/internal/render"
	"lore/internal/server"
	"lore/internal/state"
	"lore/internal/tray"
	"lore/internal/version"
)

// portAttempts is how many consecutive loopback ports desktop mode tries.
const portAttempts = 20

// windowTitle is the dashboard page's title, so its app window can be found
// again instead of opening a second one.
const windowTitle = "Lore"

func main() {
	// Every entry point — CLI, hook, MCP and dashboard — renders with the same
	// user preference, because each one is a subcommand of this binary.
	engine.SetSuppressCloudWarnings(config.Load().SuppressCloudWarnings)
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		return
	}
	switch args[0] {
	case "init":
		cmdInit(args[1:])
	case "sync":
		cmdSync(args[1:])
	case "hook":
		cmdHook(args[1:])
	case "prompt":
		cmdPrompt(args[1:])
	case "remember", "note":
		cmdRemember(args[1:])
	case "handoff":
		cmdHandoff(args[1:])
	case "forget":
		cmdForget(args[1:])
	case "retain":
		cmdRetain(args[1:])
	case "prune":
		cmdPrune(args[1:])
	case "conflicts":
		cmdConflicts(args[1:])
	case "export":
		cmdExport(args[1:])
	case "import":
		cmdImport(args[1:])
	case "context":
		cmdContext(args[1:])
	case "search":
		cmdSearch(args[1:])
	case "projects":
		cmdProjects(args[1:])
	case "recap":
		cmdRecap(args[1:])
	case "doctor":
		cmdDoctor(args[1:])
	case "mcp":
		cmdMCP(args[1:])
	case "desktop":
		cmdDesktop(args[1:])
	case "status":
		cmdStatus(args[1:])
	case "version", "--version", "-v":
		fmt.Println("Lore", version.Version)
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "lore: unknown command %q\n\n", args[0])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`Lore keeps a project's memory in three files it maintains itself:

  AGENTS.md  project instructions plus the session prompt
  wiki.md    decisions and the last few sessions
  index.md   code map, entry points and recent sessions

Usage:
  lore init [--project DIR]            create the files, hooks and MCP entry
  lore status [--project DIR] [--json] show what is installed
  lore sync [--project DIR] [--quiet]  refresh the memory files now
  lore remember "text" [--project DIR] record a decision in wiki.md
  lore note "text"                     one-line shortcut for remember
  lore handoff --summary "..."          record where this session stopped
  lore forget --note "..."              remove a note (or --session ID --source NAME)
  lore retain [--journal-sessions N] [--journal-bytes N]  cap the journal view
  lore prune --before DATE --archive FILE  archive and remove older digests
  lore conflicts [--show FILE] [--prompt FILE] [--dismiss FILE|--dismiss-all]  review preserved blocks
  lore export [--project DIR] [--output FILE|-]  write a portable memory archive
  lore import [--project DIR] FILE [--json]     merge an archive (FILE or - for stdin)
  lore context [--recent] [--query Q]   print the prioritized memory
  lore search "terms" [--limit N] [--all]  rank matches; --all searches attached projects
  lore search "terms" --archive FILE       search a pruned memory archive
  lore projects [--json] [--prune]     list attached projects; --prune forgets missing folders
  lore recap [--days N] [--json]       summarize the last N days from stored memory
  lore doctor [--fix]                   check (and repair) the integrations
  lore prompt [--project DIR]          print the session-start note
  lore hook [--project DIR]            Claude Code hook entry point
  lore mcp [--project DIR]             MCP stdio server for Freebuff
  lore desktop [--project DIR] [--tray] local dashboard; --tray keeps it running

The project defaults to the current directory or $LORE_PROJECT.
`)
}

func projectRoot(value string) string {
	path := value
	if path == "" {
		path = os.Getenv("LORE_PROJECT")
	}
	if path == "" {
		path, _ = os.Getwd()
	}
	root, err := bank.Resolve(path)
	if err != nil {
		fatal("%v: %s", err, path)
	}
	return root
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "lore: "+format+"\n", args...)
	os.Exit(1)
}

func warnWebhook(result engine.Result) {
	if result.WebhookError != "" {
		fmt.Fprintln(os.Stderr, "lore: webhook warning:", result.WebhookError)
	}
}

func printJSON(value any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(value)
}

func cmdInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	exe, err := os.Executable()
	if err != nil {
		fatal("cannot locate this executable: %v", err)
	}
	result, err := engine.Install(root, exe)
	if err != nil {
		fatal("%v", err)
	}
	warnWebhook(result.Result)
	cfg := config.Load()
	cfg.Remember(root, bank.Name(root))
	if err := cfg.Save(); err != nil {
		fmt.Fprintln(os.Stderr, "lore: could not remember this project:", err)
	}
	if *jsonOut {
		printJSON(result)
		return
	}
	fmt.Printf("Project: %s\n", root)
	fmt.Printf("Memory:  AGENTS.md, wiki.md, index.md\n")
	fmt.Printf("Claude Code hooks: %s\n", onOff(result.ClaudeHooks))
	fmt.Printf("Claude MCP:        %s (.mcp.json)\n", onOff(result.ClaudeMCP))
	if result.ClaudeMCP {
		fmt.Println("Approve Lore once in Claude Code with /mcp.")
	}
	fmt.Printf("Freebuff MCP:      %s (.agents/mcp.json)\n", onOff(result.FreebuffMCP))
	if len(result.Targets) > 0 {
		fmt.Printf("Instruction files: %s\n", strings.Join(result.Targets, ", "))
	}
	if len(result.Removed) > 0 {
		fmt.Printf("Removed legacy instruction files: %s\n", strings.Join(result.Removed, ", "))
	}
	if result.Skipped {
		fmt.Println("Sync skipped: another Lore process is already writing this project.")
	} else {
		fmt.Printf("Indexed: %d files, %d sessions, %d notes\n", result.Files, result.Sessions, result.Notes)
		if len(result.Created) > 0 {
			fmt.Printf("Created: %s\n", strings.Join(result.Created, ", "))
		}
	}
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}

func cmdSync(args []string) {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	quiet := fs.Bool("quiet", false, "print nothing on success")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	result, err := engine.Sync(root, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	if *jsonOut {
		printJSON(result)
		return
	}
	if result.Skipped {
		if !*quiet {
			fmt.Fprintln(os.Stderr, "Lore is already syncing this project; try again in a moment.")
		}
		return
	}
	warnWebhook(result)
	if *quiet {
		return
	}
	fmt.Printf("Synced %s: %d sessions, %d notes, %d files", root, result.Sessions, result.Notes, result.Files)
	if len(result.Updated) > 0 {
		fmt.Printf(" (updated %s)", strings.Join(result.Updated, ", "))
	}
	fmt.Println()
}

func cmdHook(args []string) {
	fs := flag.NewFlagSet("hook", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	event := fs.String("event", "", "hook event name")
	fs.Parse(args)
	root := projectRoot(*project)
	var in engine.HookInput
	if raw, err := io.ReadAll(os.Stdin); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		_ = json.Unmarshal(raw, &in)
	}
	if *event != "" {
		in.HookEventName = *event
	}
	if in.HookEventName == "" {
		in.HookEventName = "SessionStart"
	}
	out, err := engine.HandleHook(root, in)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Print(out)
}

func cmdPrompt(args []string) {
	fs := flag.NewFlagSet("prompt", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	fs.Parse(args)
	root := projectRoot(*project)
	exe, _ := os.Executable()
	prompt := render.Prompt(root, exe)
	if st, err := state.Load(root); err == nil {
		if block := render.HandoffBlock(st.LatestHandoff()); block != "" {
			prompt += "\n\n" + block
		}
	}
	fmt.Println(prompt)
}

// splitRememberArgs accepts --project and --json anywhere, so both
// `lore remember --project P "text"` and `lore remember "text" --project P`
// work. The standard flag package stops at the first positional argument.
func splitRememberArgs(args []string) (project string, words []string, jsonOut bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--project":
			if i+1 < len(args) {
				project = args[i+1]
				i++
			}
		case strings.HasPrefix(args[i], "--project="):
			project = strings.TrimPrefix(args[i], "--project=")
		case args[i] == "--json":
			jsonOut = true
		default:
			words = append(words, args[i])
		}
	}
	return project, words, jsonOut
}

func cmdRemember(args []string) {
	project, words, jsonOut := splitRememberArgs(args)
	root := projectRoot(project)
	text := strings.Join(words, " ")
	if strings.TrimSpace(text) == "" {
		if raw, err := io.ReadAll(os.Stdin); err == nil {
			text = string(raw)
		}
	}
	if strings.TrimSpace(text) == "" {
		fatal("nothing to record")
	}
	result, added, err := engine.Remember(root, text, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	warnWebhook(result)
	if jsonOut {
		printJSON(map[string]any{"ok": added, "duplicate": !added, "result": result})
		return
	}
	if !added {
		fmt.Println("Already recorded in", filepath.Join(root, bank.WikiFile))
		return
	}
	fmt.Println("Recorded in", filepath.Join(root, bank.WikiFile))
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, "; ") }
func (m *multiFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

func cmdHandoff(args []string) {
	fs := flag.NewFlagSet("handoff", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	summary := fs.String("summary", "", "what was done")
	author := fs.String("author", "", "agent or person name")
	source := fs.String("source", "", "provider, such as codex")
	card := fs.String("card", "", "read-only https link to the board card this work advances")
	var next, avoid, open multiFlag
	fs.Var(&next, "next", "next step (repeatable)")
	fs.Var(&avoid, "avoid", "approach to avoid (repeatable)")
	fs.Var(&open, "open", "open question (repeatable)")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	text := strings.TrimSpace(*summary)
	if text == "" {
		text = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if text == "" {
		fatal("a handoff needs --summary (or a summary after the flags)")
	}
	root := projectRoot(*project)
	result, err := engine.Handoff(root, state.Handoff{
		Summary: text,
		Next:    next,
		Avoid:   avoid,
		Open:    open,
		Author:  *author,
		Source:  *source,
		Card:    *card,
	}, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	warnWebhook(result)
	if *jsonOut {
		printJSON(map[string]any{"ok": true, "result": result})
		return
	}
	fmt.Println("Handoff recorded; it is now the first thing the next agent reads.")
}

func cmdForget(args []string) {
	fs := flag.NewFlagSet("forget", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	session := fs.String("session", "", "session ID to forget")
	source := fs.String("source", "", "provider of the session")
	note := fs.String("note", "", "exact note text to remove")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	result, removed, err := engine.Forget(root, *source, *session, *note, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	warnWebhook(result)
	if *jsonOut {
		printJSON(map[string]any{"ok": true, "removed": removed, "result": result})
		return
	}
	fmt.Printf("Forgot %d record(s); %d sessions and %d notes remain.\n", removed, result.Sessions, result.Notes)
}

func cmdRetain(args []string) {
	fs := flag.NewFlagSet("retain", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	sessions := fs.Int("journal-sessions", -1, "show only the newest N sessions in the journal (0 = unlimited)")
	bytes := fs.Int("journal-bytes", -1, "cap the journal at N bytes (0 = unlimited, minimum 4096)")
	clear := fs.Bool("clear", false, "remove the journal policy")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	if !*clear && *sessions < 0 && *bytes < 0 {
		retention, err := engine.ReadRetention(root)
		if err != nil {
			fatal("%v", err)
		}
		if *jsonOut {
			printJSON(map[string]any{"retention": retention})
			return
		}
		printRetention(retention)
		return
	}
	retention, err := engine.ReadRetention(root)
	if err != nil {
		fatal("%v", err)
	}
	if *clear {
		retention = state.Retention{}
	}
	if *sessions >= 0 {
		retention.JournalSessions = *sessions
	}
	if *bytes >= 0 {
		retention.JournalBytes = *bytes
	}
	retention, result, err := engine.SetRetention(root, retention, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	warnWebhook(result)
	if *jsonOut {
		printJSON(map[string]any{"ok": true, "retention": retention, "result": result})
		return
	}
	printRetention(retention)
}

func printRetention(retention state.Retention) {
	if retention.JournalSessions == 0 && retention.JournalBytes == 0 {
		fmt.Println("Journal: unlimited.")
		return
	}
	parts := make([]string, 0, 2)
	if retention.JournalSessions > 0 {
		label := "sessions"
		if retention.JournalSessions == 1 {
			label = "session"
		}
		parts = append(parts, fmt.Sprintf("newest %d %s", retention.JournalSessions, label))
	} else {
		parts = append(parts, "all sessions")
	}
	if retention.JournalBytes > 0 {
		parts = append(parts, fmt.Sprintf("at most %d bytes", retention.JournalBytes))
	} else {
		parts = append(parts, "no byte cap")
	}
	fmt.Printf("Journal: %s. Stored digests remain searchable.\n", strings.Join(parts, ", "))
}

func cmdPrune(args []string) {
	fs := flag.NewFlagSet("prune", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	beforeFlag := fs.String("before", "", "archive and remove sessions that ended before this date (YYYY-MM-DD)")
	archivePath := fs.String("archive", "", "file to receive the archived digests; required unless --dry-run")
	dryRun := fs.Bool("dry-run", false, "report what would be archived without writing")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	before, err := parsePruneDate(*beforeFlag)
	if err != nil {
		fatal("%v", err)
	}
	if !*dryRun && strings.TrimSpace(*archivePath) == "" {
		fatal("prune needs --archive FILE so every removed digest has a copy")
	}
	result, err := engine.Prune(root, before, *archivePath, *dryRun, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	if result.Result != nil {
		warnWebhook(*result.Result)
	}
	if *jsonOut {
		printJSON(result)
		return
	}
	if *dryRun {
		fmt.Printf("Would archive %d session(s) and leave %d.\n", result.Archived, result.Remaining)
		return
	}
	fmt.Printf("Archived %d session(s) to %s; %d remain.\n", result.Archived, result.Archive, result.Remaining)
	fmt.Println("The pre-prune state is at .lore/state.json.pre-prune.")
}

func parsePruneDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, fmt.Errorf("prune needs --before YYYY-MM-DD")
	}
	if parsed, err := time.ParseInLocation("2006-01-02", value, time.Local); err == nil {
		return parsed, nil
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	return time.Time{}, fmt.Errorf("invalid --before %q; use YYYY-MM-DD or an RFC3339 timestamp", value)
}

func cmdConflicts(args []string) {
	fs := flag.NewFlagSet("conflicts", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	show := fs.String("show", "", "print one preserved block")
	prompt := fs.String("prompt", "", "print a ready-to-send agent prompt for one preserved block")
	dismiss := fs.String("dismiss", "", "delete one preserved block after review")
	dismissAll := fs.Bool("dismiss-all", false, "delete every preserved block after review")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	if *dismissAll {
		count, err := engine.DismissAllConflicts(root)
		if err != nil {
			fatal("%v", err)
		}
		if *jsonOut {
			printJSON(map[string]any{"ok": true, "dismissed": count})
			return
		}
		fmt.Printf("Dismissed %d preserved block(s).\n", count)
		return
	}
	conflicts, err := engine.Conflicts(root)
	if err != nil {
		fatal("%v", err)
	}
	if *prompt != "" {
		resolution, err := engine.PromptForConflict(root, *prompt)
		if err != nil {
			fatal("%v", err)
		}
		if *jsonOut {
			printJSON(resolution)
			return
		}
		fmt.Print(resolution.Prompt)
		return
	}
	if *show != "" {
		for _, conflict := range conflicts {
			if conflict.Name == *show {
				fmt.Print(conflict.Text)
				if !strings.HasSuffix(conflict.Text, "\n") {
					fmt.Println()
				}
				return
			}
		}
		fatal("no preserved block named %s", *show)
	}
	if *dismiss != "" {
		if err := engine.DismissConflict(root, *dismiss); err != nil {
			fatal("%v", err)
		}
		if *jsonOut {
			printJSON(map[string]any{"ok": true, "dismissed": *dismiss})
			return
		}
		fmt.Println("Dismissed", *dismiss)
		return
	}
	if *jsonOut {
		printJSON(map[string]any{"root": root, "conflicts": conflicts})
		return
	}
	if len(conflicts) == 0 {
		fmt.Println("No preserved blocks.")
		return
	}
	fmt.Printf("%d preserved block(s) in .lore/conflicts:\n", len(conflicts))
	for _, conflict := range conflicts {
		fmt.Printf("  %s (%d bytes)\n", conflict.Name, len(conflict.Text))
	}
	fmt.Println("Review with `lore conflicts --show FILE`, generate a fix prompt with `lore conflicts --prompt FILE`, then remove with `lore conflicts --dismiss FILE`.")
}

func cmdExport(args []string) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	output := fs.String("output", "-", "archive file, or - for stdout")
	fs.Parse(args)
	root := projectRoot(*project)
	result, err := engine.Export(root, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	if *output == "-" {
		if _, err := os.Stdout.Write(result.Data); err != nil {
			fatal("write archive: %v", err)
		}
		fmt.Fprintf(os.Stderr, "Exported %d notes, %d handoffs and %d sessions.\n", result.Notes, result.Handoffs, result.Sessions)
		return
	}
	if err := fsutil.WritePrivate(*output, result.Data); err != nil {
		fatal("write archive: %v", err)
	}
	fmt.Printf("Exported %d notes, %d handoffs and %d sessions to %s.\n", result.Notes, result.Handoffs, result.Sessions, *output)
}

func cmdImport(args []string) {
	// Accept flags before or after the archive path, like `lore search`.
	project := ""
	jsonOut := false
	var positional []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--help" || args[i] == "-h":
			fmt.Println("Usage: lore import [--project DIR] [--json] FILE\n       lore import [--project DIR] [--json] -")
			return
		case args[i] == "--project" && i+1 < len(args):
			project = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--project="):
			project = strings.TrimPrefix(args[i], "--project=")
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--":
			positional = append(positional, args[i+1:]...)
			i = len(args)
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) != 1 {
		fatal("give exactly one archive file (or - for stdin)")
	}
	path := positional[0]
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		fatal("read archive: %v", err)
	}
	root := projectRoot(project)
	result, err := engine.Import(root, raw, time.Now())
	if err != nil {
		fatal("%v", err)
	}
	warnWebhook(result.Result)
	if jsonOut {
		printJSON(result)
		return
	}
	counts := result.Counts
	fmt.Printf("Imported into %s: %d notes, %d handoffs, %d sessions added; %d sessions merged; %d skipped.\n",
		root, counts.NotesAdded, counts.HandoffsAdded, counts.SessionsAdded, counts.SessionsMerged, counts.Skipped())
}

func cmdContext(args []string) {
	fs := flag.NewFlagSet("context", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	query := fs.String("query", "", "optional topic")
	recent := fs.Bool("recent", false, "the resuming view only")
	maxBytes := fs.Int("max-bytes", brief.DefaultContextBytes, "context ceiling in bytes")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	text := ""
	if *recent {
		text = brief.Recent(root, *maxBytes)
	} else {
		text = brief.Context(root, *query, *maxBytes)
	}
	if *jsonOut {
		printJSON(map[string]any{"root": root, "bytes": len(text), "text": text})
		return
	}
	fmt.Println(text)
}

func cmdSearch(args []string) {
	// Flags may come before or after a quoted query, so `lore search "lock"
	// --limit 3` works like the usage line suggests.
	project := ""
	limit := 8
	jsonOut := false
	all := false
	archivePath := ""
	var words []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--archive" && i+1 < len(args):
			archivePath = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--archive="):
			archivePath = strings.TrimPrefix(args[i], "--archive=")
		case args[i] == "--project" && i+1 < len(args):
			project = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--project="):
			project = strings.TrimPrefix(args[i], "--project=")
		case args[i] == "--limit" && i+1 < len(args):
			value, err := strconv.Atoi(args[i+1])
			if err != nil {
				fatal("--limit wants a number")
			}
			limit = value
			i++
		case strings.HasPrefix(args[i], "--limit="):
			value, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil {
				fatal("--limit wants a number")
			}
			limit = value
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--all":
			all = true
		default:
			words = append(words, args[i])
		}
	}
	query := strings.TrimSpace(strings.Join(words, " "))
	if query == "" {
		fatal("give a search query")
	}
	if archivePath != "" && all {
		fatal("choose either --archive or --all, not both")
	}
	if archivePath != "" {
		text := brief.SearchArchive(archivePath, query, limit)
		if jsonOut {
			printJSON(map[string]any{"archive": archivePath, "query": query, "text": text})
			return
		}
		fmt.Println(text)
		return
	}
	if all {
		hits := portfolioSearch(attachedProjects(), query, limit)
		if jsonOut {
			printJSON(map[string]any{"query": query, "projects": hits})
			return
		}
		printPortfolioSearch(hits)
		return
	}
	root := projectRoot(project)
	text := brief.Search(root, query, limit)
	if jsonOut {
		printJSON(map[string]any{"root": root, "query": query, "text": text})
		return
	}
	fmt.Println(text)
}

func cmdDoctor(args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	fix := fs.Bool("fix", false, "repair Lore's integrations")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	report, err := engine.Doctor(projectRoot(*project), *fix)
	if err != nil {
		fatal("%v", err)
	}
	if *jsonOut {
		printJSON(report)
		if !report.OK {
			os.Exit(1)
		}
		return
	}
	fmt.Println("Lore doctor:", report.Root)
	for _, check := range report.Checks {
		fmt.Printf("  %-5s %-18s %s\n", strings.ToUpper(check.Status), check.Name, check.Detail)
	}
	for _, fixed := range report.Fixed {
		fmt.Println("  fixed", fixed)
	}
	if !report.OK {
		fmt.Println("One or more checks need attention.")
		os.Exit(1)
	}
}

func cmdMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	fs.Parse(args)
	if err := mcp.Serve(projectRoot(*project), os.Stdin, os.Stdout); err != nil {
		fatal("%v", err)
	}
}

func cmdDesktop(args []string) {
	fs := flag.NewFlagSet("desktop", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	port := fs.Int("port", 7317, "loopback port")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	inTray := fs.Bool("tray", false, "keep running from the notification area")
	fs.Parse(args)
	root := ""
	if *project != "" {
		root = projectRoot(*project)
	}
	// A running dashboard is reused whether or not a project was named. Starting
	// a second server would add another tray process, another window and another
	// watcher for the same folders; a named project just switches the running
	// dashboard instead.
	if url := runningDashboard(*port); url != "" {
		fmt.Println("Lore desktop is already running:", url)
		if root != "" {
			if err := activateDashboard(url, root); err != nil {
				fmt.Fprintln(os.Stderr, "lore: could not switch the dashboard to", root+":", err)
			}
		}
		if !*noOpen {
			showDashboard(url)
		}
		return
	}
	dashboard := server.New()
	defer dashboard.Close()
	// Listen to every attached project, not only the one that opened the
	// window. An explicit --project still becomes the active view.
	dashboard.Resume()
	if root != "" {
		// Resume already started the watcher for a remembered project. Activate
		// selects that watcher instead of reinstalling hooks on every launch.
		if err := dashboard.Activate(root); err != nil {
			fatal("%v", err)
		}
	}
	var listener net.Listener
	var err error
	for offset := 0; offset < portAttempts; offset++ {
		listener, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port+offset))
		if err == nil {
			break
		}
	}
	if listener == nil {
		fatal("could not open a loopback port: %v", err)
	}
	url := "http://" + listener.Addr().String()
	fmt.Println("Lore desktop:", url)
	if !*noOpen {
		_ = proc.OpenWindow(url)
	}
	if !*inTray {
		if err := http.Serve(listener, dashboard.Handler()); err != nil {
			fatal("%v", err)
		}
		return
	}
	// The tray keeps the watcher alive after the dashboard window is closed; its
	// Open item shows the window again.
	go func() {
		if err := http.Serve(listener, dashboard.Handler()); err != nil {
			fmt.Fprintln(os.Stderr, "lore:", err)
		}
	}()
	if runtime.GOOS == "windows" {
		fmt.Println("Lore is running from the notification area.")
	} else {
		fmt.Println("Lore is running in the foreground; press Ctrl+C to stop.")
	}
	if err := tray.Run(tray.Config{Tip: "Lore - project memory", Open: func() { showDashboard(url) }}); err != nil {
		fatal("%v", err)
	}
}

// showDashboard focuses the window that is already open, so a repeat launch or
// the tray's Open item does not stack a second copy.
func showDashboard(url string) {
	if !proc.FocusWindow(windowTitle) {
		_ = proc.OpenWindow(url)
	}
}

// runningDashboard reports the URL of a dashboard already answering on port or
// one of its fallback ports.
// activateDashboard switches an already-running dashboard to root. The request
// is loopback-only and carries no credentials; the server validates the folder.
func activateDashboard(baseURL, root string) error {
	body, err := json.Marshal(map[string]string{"path": root})
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second}
	response, err := client.Post(baseURL+"/api/project", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		message := strings.TrimSpace(string(raw))
		if message == "" {
			message = response.Status
		}
		return fmt.Errorf("%s", message)
	}
	return nil
}

func runningDashboard(port int) string {
	client := http.Client{Timeout: 400 * time.Millisecond}
	for offset := 0; offset < portAttempts; offset++ {
		url := fmt.Sprintf("http://127.0.0.1:%d", port+offset)
		response, err := client.Get(url + "/api/status")
		if err != nil {
			continue
		}
		response.Body.Close()
		if response.StatusCode == http.StatusOK {
			return url
		}
	}
	return ""
}

func cmdStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	project := fs.String("project", "", "project folder")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	root := projectRoot(*project)
	status, err := engine.Inspect(root)
	if err != nil {
		fatal("%v", err)
	}
	if *jsonOut {
		printJSON(status)
		return
	}
	fmt.Println("Project:   ", status.Root)
	fmt.Printf("Memory:     AGENTS.md %s · wiki.md %s · index.md %s\n",
		present(status.Agents), present(status.Wiki), present(status.Index))
	fmt.Printf("Sessions:   %d\nNotes:      %d\n", status.Sessions, status.Notes)
	if status.Handoff != "" {
		fmt.Printf("Handoff:    %s · %s\n", status.HandoffAt.Format("2 Jan 2006 15:04"), status.Handoff)
	}
	if status.CloudOnly > 0 && !engine.SuppressCloudWarnings() {
		fmt.Printf("Cloud only: %d chat(s) with no local transcript\n", status.CloudOnly)
	}
	if status.ConflictCount > 0 {
		fmt.Printf("Preserved:  %d block(s) in .lore/conflicts need review\n", status.ConflictCount)
	}
	for _, conflict := range status.Conflicts {
		fmt.Printf("            %s\n", conflict)
	}
	for _, issue := range status.Issues {
		fmt.Printf("Unreadable: %s\n", issue)
	}
	for i, cov := range status.Coverage {
		label := "Coverage:  "
		if i > 0 {
			label = "           "
		}
		line := fmt.Sprintf("%s%s: %d read(s), %d for this project", label, cov.Source, cov.Seen, cov.Matched)
		if cov.Other > 0 {
			line += fmt.Sprintf(", %d for other folders", cov.Other)
		}
		fmt.Println(line)
	}
	if !status.LastSync.IsZero() {
		fmt.Printf("Last sync:  %s\n", status.LastSync.Format("2 Jan 2006 15:04"))
	}
	fmt.Printf("Claude hooks: %s\nClaude MCP:   %s\nFreebuff MCP: %s\n", onOff(status.Claude), onOff(status.ClaudeMCP), onOff(status.Freebuff))
}

func present(ok bool) string {
	if ok {
		return "present"
	}
	return "missing"
}
