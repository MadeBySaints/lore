package brief

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"lore/internal/archive"
)

// SearchArchive ranks the session digests in a Lore memory archive. It is the
// read-only counterpart to importing the archive into a scratch project: a
// pruned digest stays findable without putting it back into state.
func SearchArchive(path, rawQuery string, limit int) string {
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	q, err := parseQuery(rawQuery)
	if err != nil {
		return err.Error()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("Could not read the archive: %v", err)
	}
	a, err := archive.Decode(raw)
	if err != nil {
		return err.Error()
	}
	var sessions []scored
	for _, session := range a.Sessions {
		if session.Empty() {
			continue
		}
		if score, ok := q.scoreSession(session); ok {
			sessions = append(sessions, scored{session: session, score: score})
		}
	}
	sort.SliceStable(sessions, func(a, b int) bool {
		if sessions[a].score != sessions[b].score {
			return sessions[a].score > sessions[b].score
		}
		return sessionEnd(sessions[a].session).After(sessionEnd(sessions[b].session))
	})
	if len(sessions) > limit {
		sessions = sessions[:limit]
	}
	if len(sessions) == 0 {
		return "No archived session digests matched."
	}
	var b strings.Builder
	for _, hit := range sessions {
		writeSessionHit(&b, hit.session, q)
	}
	return strings.TrimSpace(b.String())
}
