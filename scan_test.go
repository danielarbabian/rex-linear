package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestCandidates(t *testing.T) {
	teams := map[string]bool{"WEB": true, "ENG": true}
	text := `Fixed in ENG-12. See (ticket WEB-214) and https://linear.app/x/issue/WEB-7/slug.
UTF-8 and SHA-256 aren't issues. Branch danielarbabian/web-301-fix-it. Again WEB-214, ENG-012.`
	got := candidates(text, teams, 10)
	want := []string{"ENG-12", "WEB-214", "WEB-301", "WEB-7"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := candidates(text, teams, 2); len(got) != 2 {
		t.Fatalf("max not applied: %v", got)
	}
}

func TestNormalizeID(t *testing.T) {
	for in, want := range map[string]string{
		"web-214": "WEB-214",
		" ENG-1 ": "ENG-1",
		"https://linear.app/example/issue/WEB-214/fix-it": "WEB-214",
		"nothing here": "",
	} {
		if got := normalizeID(in); got != want {
			t.Errorf("normalizeID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitSectionsDropsAgentNotes(t *testing.T) {
	src := "Intro\n\n+++ Agent notes\n\nfor agents\n\n+++\n\n+++ Details\n\nfor people\n\n+++\n\nOutro"
	var got []string
	for _, s := range splitSections(src) {
		got = append(got, s.title+"|"+strings.TrimSpace(s.body))
	}
	want := []string{"|Intro", "Details|for people", "|Outro"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
