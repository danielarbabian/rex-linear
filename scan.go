package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Matches ENG-123, eng-123 (branch names) and linear.app/…/issue/ENG-123.
var idPattern = regexp.MustCompile(`(?i)\b([a-z][a-z0-9]{0,6})-([0-9]{1,7})\b`)

const teamCacheTTL = 12 * time.Hour

type pickItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	State     string `json:"state,omitempty"`
	StateType string `json:"state_type,omitempty"`
}

// candidates returns issue-like identifiers in text, newest (last on screen)
// first, keeping only those whose prefix is one of the workspace's team keys.
func candidates(text string, teams map[string]bool, max int) []string {
	matches := idPattern.FindAllStringSubmatch(text, -1)
	seen := map[string]bool{}
	var out []string
	for i := len(matches) - 1; i >= 0 && len(out) < max; i-- {
		team := strings.ToUpper(matches[i][1])
		if !teams[team] {
			continue
		}
		id := team + "-" + strings.TrimLeft(matches[i][2], "0")
		if strings.HasSuffix(id, "-") || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func teamKeys(ctx context.Context, key string) (map[string]bool, error) {
	dir, _ := os.UserCacheDir()
	path := filepath.Join(dir, "rex-linear", "teams.json")

	var keys []string
	if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < teamCacheTTL {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &keys)
		}
	}
	if len(keys) == 0 {
		var err error
		if keys, err = fetchTeamKeys(ctx, key); err != nil {
			return nil, err
		}
		if b, err := json.Marshal(keys); err == nil {
			_ = os.MkdirAll(filepath.Dir(path), 0o755)
			_ = os.WriteFile(path, b, 0o644)
		}
	}
	set := map[string]bool{}
	for _, k := range keys {
		set[strings.ToUpper(k)] = true
	}
	return set, nil
}

// runScan reads text on stdin and prints the issues it mentions as JSON, for
// the Rex action's picker.
func runScan(ctx context.Context) error {
	key, err := apiKey()
	if err != nil {
		return err
	}
	b, err := readAllLimit(os.Stdin, 8<<20)
	if err != nil {
		return err
	}
	teams, err := teamKeys(ctx, key)
	if err != nil {
		return err
	}
	ids := candidates(string(b), teams, 25)
	found, err := lookupIssues(ctx, key, ids)
	if err != nil {
		return err
	}
	items := []pickItem{}
	for _, id := range ids {
		if r, ok := found[id]; ok {
			items = append(items, toPick(r))
		}
	}
	return json.NewEncoder(os.Stdout).Encode(items)
}

func runMine(ctx context.Context) error {
	key, err := apiKey()
	if err != nil {
		return err
	}
	refs, err := fetchMine(ctx, key)
	if err != nil {
		return err
	}
	items := make([]pickItem, 0, len(refs))
	for _, r := range refs {
		items = append(items, toPick(r))
	}
	return json.NewEncoder(os.Stdout).Encode(items)
}

func toPick(r IssueRef) pickItem {
	p := pickItem{ID: r.Identifier, Title: r.Title}
	if r.State != nil {
		p.State, p.StateType = r.State.Name, r.State.Type
	}
	return p
}

func readAllLimit(f *os.File, limit int64) ([]byte, error) {
	buf := make([]byte, 0, 64<<10)
	tmp := make([]byte, 64<<10)
	for {
		n, err := f.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if int64(len(buf)) > limit {
			buf = buf[int64(len(buf))-limit:]
		}
		if err != nil {
			return buf, nil
		}
	}
}
