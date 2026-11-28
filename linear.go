package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	apiURL          = "https://api.linear.app/graphql"
	keychainService = "rex-linear"
	keychainAccount = "linear"
)

var errNoKey = errors.New("no Linear API key: run `rex-linear auth` or set LINEAR_API_KEY")

// apiKey reads the key from LINEAR_API_KEY, then from the macOS Keychain.
func apiKey() (string, error) {
	if k := strings.TrimSpace(os.Getenv("LINEAR_API_KEY")); k != "" {
		return k, nil
	}
	out, err := exec.Command("security", "find-generic-password",
		"-s", keychainService, "-a", keychainAccount, "-w").Output()
	if err != nil {
		return "", errNoKey
	}
	k := strings.TrimSpace(string(out))
	if k == "" {
		return "", errNoKey
	}
	return k, nil
}

func saveKey(key string) error {
	cmd := exec.Command("security", "add-generic-password", "-U",
		"-s", keychainService, "-a", keychainAccount, "-l", "rex-linear (Linear API key)", "-w", key)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("keychain: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

type gqlError struct {
	Message string `json:"message"`
}

// query runs a GraphQL request. With partial set, field errors are ignored as
// long as some data came back (used for batched lookups where some IDs miss).
func query(ctx context.Context, key, q string, vars map[string]any, out any, partial bool) error {
	body, _ := json.Marshal(map[string]any{"query": q, "variables": vars})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", key)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("linear: %s", resp.Status)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("linear rejected the API key: run `rex-linear auth` again")
	}
	hasData := len(env.Data) > 0 && string(env.Data) != "null"
	if len(env.Errors) > 0 && (!partial || !hasData) {
		return errors.New("linear: " + env.Errors[0].Message)
	}
	if !hasData {
		return fmt.Errorf("linear: empty response (%s)", resp.Status)
	}
	return json.Unmarshal(env.Data, out)
}

type State struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Color string `json:"color"`
}

type User struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl"`
}

func (u *User) String() string {
	if u == nil {
		return ""
	}
	// Linear shows the full name ("Daniel Arbabian"); displayName is the username.
	if u.Name != "" {
		return u.Name
	}
	return u.DisplayName
}

type Label struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type Comment struct {
	ID        string    `json:"id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	User      *User     `json:"user"`
	BotActor  *struct {
		Name string `json:"name"`
	} `json:"botActor"`
	ExternalUser *struct {
		Name string `json:"name"`
	} `json:"externalUser"`
	Parent *struct {
		ID string `json:"id"`
	} `json:"parent"`
}

func (c Comment) Author() string {
	switch {
	case c.User != nil:
		return c.User.String()
	case c.BotActor != nil && c.BotActor.Name != "":
		return c.BotActor.Name
	case c.ExternalUser != nil && c.ExternalUser.Name != "":
		return c.ExternalUser.Name
	}
	return "Someone"
}

type IssueRef struct {
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
	State      *State `json:"state"`
}

type Issue struct {
	Identifier    string    `json:"identifier"`
	Title         string    `json:"title"`
	URL           string    `json:"url"`
	Description   string    `json:"description"`
	Priority      int       `json:"priority"`
	PriorityLabel string    `json:"priorityLabel"`
	BranchName    string    `json:"branchName"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	Estimate      *float64  `json:"estimate"`
	DueDate       string    `json:"dueDate"`
	State         State     `json:"state"`
	Assignee      *User     `json:"assignee"`
	Creator       *User     `json:"creator"`
	Team          struct{ Key, Name, Color string }
	Project       *struct{ Name, Color string }
	Cycle         *struct {
		Number int    `json:"number"`
		Name   string `json:"name"`
	} `json:"cycle"`
	Parent   *IssueRef                      `json:"parent"`
	History  struct{ Nodes []HistoryEntry } `json:"history"`
	Labels   struct{ Nodes []Label }        `json:"labels"`
	Children struct{ Nodes []IssueRef }     `json:"children"`
	Comments struct{ Nodes []Comment }      `json:"comments"`
	Attach   struct{ Nodes []Attachment }   `json:"attachments"`
	Rels     struct {
		Nodes []struct {
			Type    string   `json:"type"`
			Related IssueRef `json:"relatedIssue"`
		}
	} `json:"relations"`
	InvRels struct {
		Nodes []struct {
			Type  string   `json:"type"`
			Issue IssueRef `json:"issue"`
		}
	} `json:"inverseRelations"`
}

type Relation struct {
	Kind  string // "Blocks", "Blocked by", "Related", "Duplicate"
	Issue IssueRef
}

func (i *Issue) Relations() []Relation {
	var out []Relation
	name := func(t string, inverse bool) string {
		switch t {
		case "blocks":
			if inverse {
				return "Blocked by"
			}
			return "Blocks"
		case "duplicate":
			if inverse {
				return "Duplicated by"
			}
			return "Duplicate of"
		}
		return "Related"
	}
	seen := map[string]bool{}
	add := func(r Relation) {
		k := r.Kind + r.Issue.Identifier
		if r.Issue.Identifier == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, r)
	}
	for _, r := range i.Rels.Nodes {
		add(Relation{name(r.Type, false), r.Related})
	}
	for _, r := range i.InvRels.Nodes {
		add(Relation{name(r.Type, true), r.Issue})
	}
	return out
}

type Attachment struct {
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle"`
	URL        string `json:"url"`
	SourceType string `json:"sourceType"`
}

const issueQuery = `query($id: String!) {
  issue(id: $id) {
    identifier title url description priority priorityLabel branchName
    createdAt updatedAt estimate dueDate
    state { name type color }
    assignee { name displayName avatarUrl }
    creator { name displayName avatarUrl }
    team { key name color }
    project { name color }
    cycle { number name }
    parent { identifier title state { name type color } }
    labels { nodes { name color } }
    children(first: 50) { nodes { identifier title state { name type color } } }
    comments(first: 100) { nodes { id body createdAt user { name displayName avatarUrl } botActor { name } externalUser { name } parent { id } } }
    history(first: 100) { nodes { createdAt actor { name displayName avatarUrl } fromState { name type color } toState { name type color } fromAssignee { name } toAssignee { name } } }
    attachments(first: 20) { nodes { title subtitle url sourceType } }
    relations(first: 30) { nodes { type relatedIssue { identifier title state { name type color } } } }
    inverseRelations(first: 30) { nodes { type issue { identifier title state { name type color } } } }
  }
}`

func fetchIssue(ctx context.Context, key, id string) (*Issue, error) {
	var out struct {
		Issue *Issue `json:"issue"`
	}
	if err := query(ctx, key, issueQuery, map[string]any{"id": id}, &out, false); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil, fmt.Errorf("%s not found", id)
		}
		return nil, err
	}
	if out.Issue == nil {
		return nil, fmt.Errorf("%s not found", id)
	}
	sort.SliceStable(out.Issue.Comments.Nodes, func(i, j int) bool {
		return out.Issue.Comments.Nodes[i].CreatedAt.Before(out.Issue.Comments.Nodes[j].CreatedAt)
	})
	return out.Issue, nil
}

// fixtureIssue reads dir/ID.json instead of calling Linear, for working on
// the viewer without an API key (REX_LINEAR_FIXTURES=testdata).
func fixtureIssue(dir, id string) (*Issue, error) {
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return nil, fmt.Errorf("%s not found", id)
	}
	var iss Issue
	if err := json.Unmarshal(b, &iss); err != nil {
		return nil, err
	}
	return &iss, nil
}

func fetchTeamKeys(ctx context.Context, key string) ([]string, error) {
	var out struct {
		Teams struct {
			Nodes []struct{ Key string }
		}
	}
	if err := query(ctx, key, `{ teams(first: 250) { nodes { key } } }`, nil, &out, false); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(out.Teams.Nodes))
	for _, t := range out.Teams.Nodes {
		keys = append(keys, t.Key)
	}
	return keys, nil
}

// lookupIssues fetches the title and state of each identifier in one request.
// Identifiers that don't exist are left out.
func lookupIssues(ctx context.Context, key string, ids []string) (map[string]IssueRef, error) {
	// One request per ID, in parallel: in a single batched request, one
	// missing issue makes Linear drop the whole response.
	type result struct {
		id  string
		ref *IssueRef
		err error
	}
	ch := make(chan result, len(ids))
	for _, id := range ids {
		go func(id string) {
			var out struct {
				Issue *IssueRef `json:"issue"`
			}
			err := query(ctx, key, `query($id: String!) { issue(id: $id) { identifier title state { name type color } } }`,
				map[string]any{"id": id}, &out, false)
			ch <- result{id, out.Issue, err}
		}(id)
	}
	res := map[string]IssueRef{}
	var firstErr error
	for range ids {
		r := <-ch
		switch {
		case r.err == nil && r.ref != nil:
			res[r.id] = *r.ref
		case r.err != nil && !strings.Contains(strings.ToLower(r.err.Error()), "not found") && firstErr == nil:
			firstErr = r.err
		}
	}
	// Only fail when nothing came back, such as when the key is bad.
	if len(res) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return res, nil
}

func fetchMine(ctx context.Context, key string) ([]IssueRef, error) {
	var out struct {
		Viewer struct {
			AssignedIssues struct{ Nodes []IssueRef } `json:"assignedIssues"`
		}
	}
	q := `{ viewer { assignedIssues(first: 100, orderBy: updatedAt,
	  filter: { state: { type: { nin: ["completed", "canceled", "duplicate"] } } }) {
	    nodes { identifier title state { name type color } } } } }`
	if err := query(ctx, key, q, nil, &out, false); err != nil {
		return nil, err
	}
	return out.Viewer.AssignedIssues.Nodes, nil
}

func fetchViewer(ctx context.Context, key string) (string, string, error) {
	var out struct {
		Viewer struct {
			Name         string
			Email        string
			Organization struct{ Name string }
		}
	}
	if err := query(ctx, key, `{ viewer { name organization { name } } }`, nil, &out, false); err != nil {
		return "", "", err
	}
	return out.Viewer.Name, out.Viewer.Organization.Name, nil
}

// HistoryEntry is one change in an issue's history. Only state and assignee
// changes are shown, as Linear's Activity does.
type HistoryEntry struct {
	CreatedAt    time.Time `json:"createdAt"`
	Actor        *User     `json:"actor"`
	FromState    *State    `json:"fromState"`
	ToState      *State    `json:"toState"`
	FromAssignee *User     `json:"fromAssignee"`
	ToAssignee   *User     `json:"toAssignee"`
}
