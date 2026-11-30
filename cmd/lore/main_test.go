package main

import (
	"strings"
	"testing"
)

func TestSplitRememberArgsAcceptsFlagsAnywhere(t *testing.T) {
	project, words, jsonOut := splitRememberArgs([]string{"A decision", "--project", `C:\work`, "--json"})
	if project != `C:\work` {
		t.Fatalf("project = %q", project)
	}
	if strings.Join(words, " ") != "A decision" {
		t.Fatalf("words = %v", words)
	}
	if !jsonOut {
		t.Fatal("--json was dropped")
	}
	project, words, jsonOut = splitRememberArgs([]string{"--project=C:/work", "Other", "decision"})
	if project != "C:/work" || strings.Join(words, " ") != "Other decision" || jsonOut {
		t.Fatalf("got %q %v %v", project, words, jsonOut)
	}
}
