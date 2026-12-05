// Command lore keeps a project's memory in AGENTS.md, wiki.md and index.md.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lore/internal/bank"
	"lore/internal/engine"
	"lore/internal/mcp"
	"lore/internal/proc"
	"lore/internal/render"
	"lore/internal/server"
	"lore/internal/tray"
)

const version = "1.0.0"

// portAttempts is how many consecutive loopback ports desktop mode tries.
const portAttempts = 20

// windowTitle is the dashboard page's title, so its app window can be found
// again instead of opening a second one.
const windowTitle = "Lore"

func main() {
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
	case "remember":
		cmdRemember(args[1:])
	case "mcp":
		cmdMCP(args[1:])
	case "desktop":
		cmdDesktop(args[1:])
	case "status":
		cmdStatus(args[1:])
	case "version", "--version", "-v":
		fmt.Println("Lore", version)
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
	exe, _ := os.Executable()
	fmt.Println(render.Prompt(projectRoot(*project), exe))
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
	// A running dashboard is reused so the shortcut focuses the same app window
	// instead of starting a second server on the next free port.
	if *project == "" {
		if url := runningDashboard(*port); url != "" {
			fmt.Println("Lore desktop is already running:", url)
			if !*noOpen {
				showDashboard(url)
			}
			return
		}
	}
	dashboard := server.New()
	defer dashboard.Close()
	if *project != "" {
		if _, err := dashboard.Attach(projectRoot(*project)); err != nil {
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
	fmt.Println("Lore is running from the notification area.")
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
	if status.CloudOnly > 0 {
		fmt.Printf("Cloud only: %d chat(s) with no local transcript\n", status.CloudOnly)
	}
	for _, issue := range status.Issues {
		fmt.Printf("Unreadable: %s\n", issue)
	}
	for i, cov := range status.Coverage {
		label := "Coverage:  "
		if i > 0 {
			label = "           "
		}
		line := fmt.Sprintf("%s%s: %d read, %d for this project", label, cov.Source, cov.Seen, cov.Matched)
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
