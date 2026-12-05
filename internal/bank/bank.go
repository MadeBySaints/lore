// Package bank owns Lore's memory bank: the three Markdown files a project
// keeps at its root.
package bank

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"lore/internal/fsutil"
)

const (
	AgentsFile = "AGENTS.md"
	WikiFile   = "wiki.md"
	IndexFile  = "index.md"

	// JournalFile holds every session digest. It lives in the project's local
	// .lore directory, which is gitignored, so wiki.md can stay short.
	JournalFile = "journal.md"
	JournalRel  = ".lore/journal.md"

	StartMarker = "<!-- lore:start -->"
	EndMarker   = "<!-- lore:end -->"
)

// JournalPath is the local digest journal for a project.
func JournalPath(root string) string {
	return filepath.Join(root, ".lore", JournalFile)
}

// Files is the order the memory bank is presented in.
var Files = []string{AgentsFile, WikiFile, IndexFile}

var ErrNotDirectory = errors.New("project folder does not exist")

// Resolve cleans path and checks that it is an existing directory.
func Resolve(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", ErrNotDirectory
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", ErrNotDirectory
	}
	return filepath.Clean(abs), nil
}

// Name is the project's folder name.
func Name(root string) string {
	base := filepath.Base(filepath.Clean(root))
	if base == "." || base == string(filepath.Separator) || base == "" {
		return "project"
	}
	return base
}

// Ensure creates any missing memory bank file with a heading only. The
// generated section is added by SetBlock.
func Ensure(root string) ([]string, error) {
	var created []string
	for _, name := range Files {
		path := filepath.Join(root, name)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return created, err
		}
		heading := "# " + Name(root)
		if name != AgentsFile {
			heading += " " + strings.TrimSuffix(name, ".md")
		}
		if err := fsutil.WriteString(path, heading+"\n"); err != nil {
			return created, err
		}
		created = append(created, name)
	}
	return created, nil
}

// SetBlock writes block between the lore markers, preserving every byte
// outside them. A file without markers gets the block appended so the user's
// own text stays where it is.
func SetBlock(path, block string) (bool, error) {
	block = strings.TrimSpace(block)
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	text := string(raw)
	var next string
	if start := strings.Index(text, StartMarker); start >= 0 {
		if end := strings.Index(text[start:], EndMarker); end >= 0 {
			next = text[:start] + block + text[start+end+len(EndMarker):]
		} else {
			next = strings.TrimRight(text, "\n") + "\n\n" + block + "\n"
		}
	} else if strings.TrimSpace(text) == "" {
		next = block + "\n"
	} else {
		next = strings.TrimRight(text, "\n") + "\n\n" + block + "\n"
	}
	if next == text {
		return false, nil
	}
	return true, fsutil.WriteString(path, next)
}

// ExtractBlock returns the text between the lore markers, markers included.
func ExtractBlock(text string) (string, bool) {
	start := strings.Index(text, StartMarker)
	if start < 0 {
		return "", false
	}
	end := strings.Index(text[start:], EndMarker)
	if end < 0 {
		return "", false
	}
	return text[start : start+end+len(EndMarker)], true
}

// Hash identifies a managed block, so an edit made outside Lore can be detected
// before the next sync replaces it.
func Hash(block string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(block)))
	return hex.EncodeToString(sum[:])
}

// Read returns a memory bank file.
func Read(root, name string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, name))
	return string(raw), err
}

// Exists reports whether a memory bank file is present.
func Exists(root, name string) bool {
	info, err := os.Stat(filepath.Join(root, name))
	return err == nil && !info.IsDir()
}
