// Package bank owns Lore's memory bank: the three Markdown files a project
// keeps at its root.
package bank

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	// ManagedSignature lets a hand-edited generated block stay identifiable
	// without treating arbitrary marker-looking prose as Lore's own.
	ManagedSignature = "<!-- lore:managed -->"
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
	return setBlock(path, block, false, "", false)
}

// SetBlockExpected is SetBlock for a block Lore already owns. expected is the
// hash recorded at the last write; choosing by hash means marker-looking prose
// earlier in the file is never mistaken for the generated section.
func SetBlockExpected(path, block, expected string) (bool, error) {
	return setBlock(path, block, true, expected, false)
}

// SetBlockExpectedAny is for a target file Lore has already installed. If the
// managed body was replaced by a bare marker pair, there is no generated
// heading left to recognize; with only that pair it is safe to treat it as the
// block and preserve the old bytes as a conflict first.
func SetBlockExpectedAny(path, block, expected string) (bool, error) {
	return setBlock(path, block, true, expected, true)
}

// MarkManaged adds the signature that tells a generated block apart from
// marker-looking prose. It is idempotent.
func MarkManaged(block string) string {
	if strings.Contains(block, ManagedSignature) {
		return block
	}
	return strings.Replace(block, StartMarker, StartMarker+"\n"+ManagedSignature, 1)
}

func setBlock(path, block string, managed bool, expected string, replaceAny bool) (bool, error) {
	block = strings.TrimSpace(block)
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	text := string(raw)
	var next string
	if managed {
		blockStart, blockEnd := -1, -1
		selector := SelectBlock
		if replaceAny {
			selector = SelectBlockAny
		}
		if _, start, end, ok := selector(text, expected); ok {
			blockStart, blockEnd = start, end
		}
		if blockStart >= 0 {
			next = text[:blockStart] + block + text[blockEnd:]
		} else if strings.Contains(text, StartMarker) || strings.Contains(text, EndMarker) {
			// A managed file with an unmatched marker is already malformed.
			// Appending another block would make the corruption worse.
			return false, fmt.Errorf("%s: managed block has an unmatched lore marker", path)
		} else {
			next = appendBlock(text, block)
		}
	} else if start, end, ok := blockBounds(text); ok {
		next = text[:start] + block + text[end:]
	} else if start := strings.Index(text, StartMarker); start >= 0 {
		// A start marker without a matching end marker is a malformed managed
		// block. Appending another copy would make the corruption worse, so
		// leave the file alone and let doctor report it.
		return false, fmt.Errorf("%s: managed block has a start marker but no end marker", path)
	} else {
		next = appendBlock(text, block)
	}
	if next == text {
		return false, nil
	}
	return true, fsutil.WriteString(path, next)
}

func appendBlock(text, block string) string {
	if strings.TrimSpace(text) == "" {
		return block + "\n"
	}
	return strings.TrimRight(text, "\n") + "\n\n" + block + "\n"
}

// RemoveBlock deletes a managed block a target no longer uses and keeps every
// byte outside it. It only selects a block by its recorded hash or Lore's own
// generated signature, so marker-looking prose is never deleted. The removed
// block is returned for a conflict copy.
func RemoveBlock(path, expected string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	text := string(raw)
	block, start, end, ok := SelectBlock(text, expected)
	if !ok {
		return "", false, nil
	}
	removeEnd := end
	if strings.HasPrefix(text[removeEnd:], "\r\n") {
		removeEnd += 2
	} else if strings.HasPrefix(text[removeEnd:], "\n") {
		removeEnd++
	}
	next := text[:start] + text[removeEnd:]
	if strings.TrimSpace(next) == "" {
		next = ""
	}
	if next == text {
		return "", false, nil
	}
	return block, true, fsutil.WriteString(path, next)
}

// ExtractBlock returns the text between the lore markers, markers included.
func ExtractBlock(text string) (string, bool) {
	start, end, ok := blockBounds(text)
	if !ok {
		return "", false
	}
	return text[start:end], true
}

type markerPair struct {
	start, end int
	block      string
}

func markerPairs(text string) []markerPair {
	var pairs []markerPair
	start := -1
	for offset := 0; offset < len(text); {
		lineEnd := strings.IndexByte(text[offset:], '\n')
		if lineEnd < 0 {
			lineEnd = len(text) - offset
		} else {
			lineEnd++
		}
		line := strings.TrimRight(text[offset:offset+lineEnd], "\r\n")
		switch {
		case start < 0 && strings.TrimSpace(line) == StartMarker:
			start = offset
		case start >= 0 && strings.TrimSpace(line) == EndMarker:
			end := offset + len(line)
			pairs = append(pairs, markerPair{start: start, end: end, block: text[start:end]})
			start = -1
		}
		offset += lineEnd
	}
	return pairs
}

// SelectBlock returns the pair a strict managed write should replace. The
// recorded hash wins, then a block carrying Lore's signature or generated
// heading. Arbitrary marker-looking prose is never selected.
func SelectBlock(text, expected string) (block string, start, end int, ok bool) {
	return selectBlock(text, expected, false)
}

// SelectBlockAny is for a target file Lore owns and already installed. If its
// body was replaced by a bare marker pair, a single pair is the target block.
func SelectBlockAny(text, expected string) (block string, start, end int, ok bool) {
	return selectBlock(text, expected, true)
}

func selectBlock(text, expected string, allowSingle bool) (block string, start, end int, ok bool) {
	pairs := markerPairs(text)
	if expected != "" {
		for _, pair := range pairs {
			if Hash(pair.block) == expected {
				return pair.block, pair.start, pair.end, true
			}
		}
	}
	for _, pair := range pairs {
		if GeneratedBlock(pair.block) {
			return pair.block, pair.start, pair.end, true
		}
	}
	if allowSingle && len(pairs) == 1 {
		return pairs[0].block, pairs[0].start, pairs[0].end, true
	}
	return "", 0, 0, false
}

// GeneratedBlock distinguishes a Lore-generated section from prose that
// happens to contain the markers.
func GeneratedBlock(block string) bool {
	if strings.Contains(block, ManagedSignature) {
		return true
	}
	for _, marker := range []string{
		"Project memory (Lore)",
		"## Decisions and notes",
		"## Where we left off",
		"## Code map",
		"Lore keeps this project's memory",
		// index.md has carried this line since the Go engine, including
		// blocks written before the managed signature. Without it, a
		// schema-1 project whose index block has no recorded hash fails its
		// first sync after an upgrade.
		"_Generated by Lore on ",
	} {
		if strings.Contains(block, marker) {
			return true
		}
	}
	return false
}

// blockBounds finds the marker lines, never a marker-looking substring inside
// ordinary prose. A note can quote the marker without changing where the
// managed block starts or ends.
func blockBounds(text string) (start, end int, ok bool) {
	if pairs := markerPairs(text); len(pairs) > 0 {
		return pairs[0].start, pairs[0].end, true
	}
	return 0, 0, false
}

// EscapeMarkers keeps dynamic text from being mistaken for a managed marker
// when it is written into wiki.md, index.md or a session-start block.
func EscapeMarkers(text string) string {
	text = strings.ReplaceAll(text, StartMarker, "&lt;!-- lore:start --&gt;")
	return strings.ReplaceAll(text, EndMarker, "&lt;!-- lore:end --&gt;")
}

// Hash identifies a managed block, so an edit made outside Lore can be detected
// before the next sync replaces it.
func Hash(block string) string {
	// Git may check the same file out with CRLF on Windows and LF elsewhere.
	// The generated bytes are the same, so the conflict check compares a
	// newline-normalized block instead of reporting a phantom hand edit.
	block = strings.ReplaceAll(block, "\r\n", "\n")
	block = strings.ReplaceAll(block, "\r", "\n")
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
