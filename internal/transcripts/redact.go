package transcripts

import (
	"regexp"
	"strings"
)

// clean strips injected context, redacts credentials and collapses whitespace
// before any text can enter a digest.
func clean(text string) string {
	for _, tag := range []string{"system-reminder", "local-command-caveat", "command-name", "command-message", "local-command-stdout", "environment_context", "user_instructions"} {
		text = stripTag(text, tag)
	}
	lines := strings.Split(text, "\n")
	var kept []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Caveat:") {
			continue
		}
		kept = append(kept, line)
	}
	return redact(strings.Join(strings.Fields(strings.Join(kept, " ")), " "))
}

// Redaction is applied to every digest that reaches wiki.md and index.md. Those
// files are committed and read by every agent, while the provider's transcript
// is not, so a credential pasted into a chat must not be copied into them.
var (
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`sk-[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`sk_(?:live|test)_[A-Za-z0-9]{10,}`),
		regexp.MustCompile(`(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`AIza[0-9A-Za-z_-]{30,}`),
		regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]{16,}`),
		regexp.MustCompile(`(?is)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`),
		regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[_-]?key|apikey|client[_-]?secret|access[_-]?key)\b\s*[:=]\s*("[^"]{6,}"|'[^']{6,}'|[^\s,;]{12,})`),
	}
	redacted = "[redacted]"
)

func redact(text string) string {
	for _, pattern := range secretPatterns {
		text = pattern.ReplaceAllString(text, redacted)
	}
	return text
}

func stripTag(text, tag string) string {
	for {
		start := strings.Index(text, "<"+tag+">")
		if start < 0 {
			return text
		}
		end := strings.Index(text[start:], "</"+tag+">")
		if end < 0 {
			return text[:start]
		}
		text = text[:start] + " " + text[start+end+len(tag)+3:]
	}
}

// ignorable reports whether a message is injected context rather than something
// the user or the agent actually said.
func ignorable(text string) bool {
	if text == "" {
		return true
	}
	if strings.Contains(text, "<!-- lore:start -->") {
		return true
	}
	lower := strings.ToLower(text)
	for _, prefix := range []string{
		"lore keeps this project's memory",
		"<user_instructions>",
		"<environment_context>",
		"# agents.md instructions",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
