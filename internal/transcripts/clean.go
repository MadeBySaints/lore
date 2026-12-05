package transcripts

import "strings"

// CleanSession normalizes a session digest that came from an untrusted archive.
// The collector already produces bounded digests for live transcripts; this is
// the second line for imported content. It removes the provider path (which is
// local to the exporting machine), scrubs every free-text field again, and caps
// values that would otherwise make a hand-written archive unbounded.
func CleanSession(session Session) Session {
	clean := session
	clean.ID = cleanClip(strings.TrimSpace(session.ID), 200)
	clean.Source = cleanClip(strings.TrimSpace(session.Source), 80)
	clean.File = ""
	clean.Title = cleanClip(session.Title, 90)
	// Prompts and paths are not prose lists: preserve internal whitespace so a
	// path such as `C:\Program Files\...` survives a round trip.
	clean.Asked = cleanValues(session.Asked, 4, 220)
	clean.Did = cleanClip(session.Did, 600)
	clean.Files = cleanValues(session.Files, 50, 300)
	clean.Changed = cleanValues(session.Changed, 50, 300)
	clean.Read = cleanValues(session.Read, 50, 300)
	if clean.ChangedMore < 0 {
		clean.ChangedMore = 0
	}
	if clean.ReadMore < 0 {
		clean.ReadMore = 0
	}
	clean.Model = cleanClip(session.Model, 100)
	clean.Execution = cleanClip(session.Execution, 40)
	clean.Commit = cleanClip(session.Commit, 40)
	clean.CommitSubject = cleanClip(session.CommitSubject, 200)
	clean.Records = max(clean.Records, 0)
	return clean
}

func cleanValues(values []string, maxItems, maxChars int) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = cleanClip(strings.TrimSpace(value), maxChars)
		if value == "" {
			continue
		}
		out = append(out, value)
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func cleanClip(text string, maxChars int) string {
	text = Redact(text)
	if maxChars <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	return strings.TrimSpace(string(runes[:maxChars-1])) + "…"
}
