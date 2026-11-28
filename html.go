package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"html/template"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// The issue's page, drawn in the pane by rex-linear-render (see graphics.go).

var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

type pageOpts struct {
	Colors *termColors     // the terminal theme's colours; nil uses Linear's look
	Light  bool            // light, when Colors is nil
	Teams  map[string]bool // team keys, to turn IDs in text into links
	Key    string          // API key, to inline images from uploads.linear.app
}

func renderPage(iss *Issue, jumps []string, o pageOpts) string {
	// IDs from the issue's own team are always linked, even when the
	// workspace's team keys aren't known.
	teams := map[string]bool{strings.ToUpper(iss.Team.Key): true}
	for k := range o.Teams {
		teams[k] = true
	}
	o.Teams = teams
	r := &pageRenderer{o: o, jumps: jumps}
	var b strings.Builder
	b.WriteString(r.head(iss.Identifier + " " + iss.Title))
	b.WriteString(r.bar(iss))
	b.WriteString(`<div class="page"><div class="title-area">`)
	if iss.Parent != nil {
		fmt.Fprintf(&b, `<a class="parent" href="%s"><span class="muted">Sub-issue of</span>%s<span class="ref-id">%s</span>%s</a>`,
			issueHref(iss.Parent.Identifier), stateIcon16(iss.Parent.State), esc(iss.Parent.Identifier), esc(iss.Parent.Title))
	}
	fmt.Fprintf(&b, `<h1>%s</h1></div>`, esc(iss.Title))
	b.WriteString(r.side(iss))
	b.WriteString(`<main>`)
	if strings.TrimSpace(iss.Description) != "" {
		b.WriteString(`<div class="prose">` + r.markdown(iss.Description) + `</div>`)
	} else {
		b.WriteString(`<p class="empty">No description</p>`)
	}
	b.WriteString(r.subIssues(iss))
	b.WriteString(r.relatedBlock(iss))
	b.WriteString(r.links(iss))
	b.WriteString(r.activity(iss))
	b.WriteString(`</main></div>`)
	b.WriteString(`</body></html>`)
	return r.inlineImages(b.String())
}

// renderMessage is a page with one message, for loading and errors.
func renderMessage(id, title, detail string, o pageOpts) string {
	r := &pageRenderer{o: o}
	var b strings.Builder
	b.WriteString(r.head(id))
	fmt.Fprintf(&b, `<header class="bar"><div class="crumbs"><span class="crumb-id">%s</span></div></header>`, esc(id))
	fmt.Fprintf(&b, `<div class="message"><div class="message-title">%s</div><div class="message-detail">%s</div></div>`, title, detail)
	b.WriteString(`</body></html>`)
	return b.String()
}

type pageRenderer struct {
	o     pageOpts
	jumps []string
}

func (r *pageRenderer) head(title string) string {
	light, vars := r.o.Light, ""
	if c := r.o.Colors; c != nil {
		light = c.Light
		vars = "--bg:" + c.Background
		if c.Foreground != "" {
			vars += ";--fg:" + c.Foreground
		}
		// Blue for links and the accent, red for code, as terminal themes use them.
		pick := func(name string, idx ...int) {
			for _, i := range idx {
				if v := c.Palette[i]; v != "" {
					vars += ";" + name + ":" + v
					return
				}
			}
		}
		pick("--accent", 4, 12)
		pick("--link", 12, 4)
		pick("--code", 1, 9)
	}
	class := "dark"
	if light {
		class = "light"
	}
	if r.o.Colors != nil {
		// Leave the background clear so the pane's own shows through: it
		// changes with focus and the theme, and the image can't.
		class += " clear"
	}
	return `<!doctype html><html class="` + class + `" style="` + esc(vars) + `"><head><meta charset="utf-8"><title>` + esc(title) +
		`</title><style>` + pageCSS + `</style></head><body>`
}

func (r *pageRenderer) bar(iss *Issue) string {
	var crumbs []string
	crumbs = append(crumbs, fmt.Sprintf(`<span class="crumb">%s%s</span>`, teamIcon(iss.Team.Color, iss.Team.Name), esc(iss.Team.Name)))
	if iss.Project != nil {
		crumbs = append(crumbs, fmt.Sprintf(`<span class="crumb">%s%s</span>`, projectIcon(iss.Project.Color), esc(iss.Project.Name)))
	}
	crumbs = append(crumbs, fmt.Sprintf(`<span class="crumb-id">%s</span>`, esc(iss.Identifier)))
	sep := `<span class="sep">›</span>`
	return `<header class="bar"><div class="crumbs">` + strings.Join(crumbs, sep) + `</div><div class="actions">` +
		`<span class="updated">Updated ` + ago(iss.UpdatedAt) + `</span>` +
		`<a class="btn" href="rexlinear://action/copy-url" title="Copy link (Y)">` + iconLink + `</a>` +
		`<a class="btn" href="rexlinear://action/copy-branch" title="Copy branch name (b)">` + iconBranch + `</a>` +
		`<a class="btn primary" href="rexlinear://action/open" title="Open in Linear (o)">Open in Linear</a>` +
		`</div></header>`
}

func (r *pageRenderer) side(iss *Issue) string {
	var b strings.Builder
	b.WriteString(`<aside class="side"><section><h3>Properties</h3>`)
	prop := func(icon, text string, muted bool) {
		cls := "prop"
		if muted {
			cls += " muted"
		}
		fmt.Fprintf(&b, `<div class="%s"><span class="prop-icon">%s</span><span>%s</span></div>`, cls, icon, text)
	}
	prop(stateIcon16(&iss.State), esc(iss.State.Name), false)
	if iss.Priority == 0 {
		prop(priorityIcon(0), "No priority", true)
	} else {
		prop(priorityIcon(iss.Priority), esc(iss.PriorityLabel), false)
	}
	if iss.Assignee != nil {
		prop(avatarHTML(iss.Assignee, 18), esc(iss.Assignee.String()), false)
	} else {
		prop(iconUnassigned, "Unassigned", true)
	}
	if iss.Estimate != nil {
		prop(iconEstimate, fmt.Sprintf("%g points", *iss.Estimate), false)
	}
	if iss.DueDate != "" {
		due := iss.DueDate
		if t, err := time.Parse("2006-01-02", iss.DueDate); err == nil {
			due = t.Format("Jan 2")
		}
		prop(iconCalendar, "Due "+esc(due), false)
	}
	if iss.Cycle != nil {
		prop(iconCycle, esc(cycleName(iss)), false)
	}
	b.WriteString(`</section>`)

	if len(iss.Labels.Nodes) > 0 {
		b.WriteString(`<section><h3>Labels</h3><div class="labels">`)
		for _, l := range iss.Labels.Nodes {
			fmt.Fprintf(&b, `<span class="label"><i style="background:%s"></i>%s</span>`, esc(l.Color), esc(l.Name))
		}
		b.WriteString(`</div></section>`)
	}
	if iss.Project != nil {
		fmt.Fprintf(&b, `<section><h3>Project</h3><div class="prop"><span class="prop-icon">%s</span><span>%s</span></div></section>`,
			projectIcon(iss.Project.Color), esc(iss.Project.Name))
	}
	if rels := iss.Relations(); len(rels) > 0 {
		b.WriteString(`<section class="wide-only"><h3>Related</h3>`)
		last := ""
		for _, rel := range rels {
			if rel.Kind != last && rel.Kind != "Related" {
				fmt.Fprintf(&b, `<div class="rel-kind">%s</div>`, esc(rel.Kind))
			}
			last = rel.Kind
			b.WriteString(r.issueRow(rel.Issue, false))
		}
		b.WriteString(`</section>`)
	}
	b.WriteString(`</aside>`)
	return b.String()
}

// issueRow is a sub-issue or related issue: its number key, state, ID and title.
func (r *pageRenderer) issueRow(ref IssueRef, showID bool) string {
	key := ""
	for i, j := range r.jumps {
		if j == ref.Identifier && i < 9 {
			key = fmt.Sprintf(`<kbd class="jump">%d</kbd>`, i+1)
		}
	}
	id := ""
	if showID {
		id = `<span class="ref-id">` + esc(ref.Identifier) + `</span>`
	}
	return fmt.Sprintf(`<a class="row" href="%s" title="%s %s">%s%s%s<span class="row-title">%s</span></a>`,
		issueHref(ref.Identifier), esc(ref.Identifier), esc(ref.Title), stateIcon16(ref.State), id, key, esc(ref.Title))
}

func (r *pageRenderer) subIssues(iss *Issue) string {
	if len(iss.Children.Nodes) == 0 {
		return ""
	}
	done := 0
	for _, c := range iss.Children.Nodes {
		if c.State != nil && c.State.Type == "completed" {
			done++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="block"><h2>Sub-issues <span class="count">%d/%d</span></h2><div class="rows">`, done, len(iss.Children.Nodes))
	for _, c := range iss.Children.Nodes {
		b.WriteString(r.issueRow(c, true))
	}
	b.WriteString(`</div></section>`)
	return b.String()
}

func (r *pageRenderer) links(iss *Issue) string {
	if len(iss.Attach.Nodes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="block"><h2>Links</h2><div class="rows">`)
	for _, a := range iss.Attach.Nodes {
		t := a.Title
		if t == "" {
			t = a.URL
		}
		icon := iconLink
		if strings.Contains(a.SourceType, "github") || strings.Contains(a.URL, "github.com") {
			icon = iconGitHub
		}
		sub := ""
		if a.Subtitle != "" {
			sub = `<span class="row-sub">` + esc(a.Subtitle) + `</span>`
		}
		fmt.Fprintf(&b, `<a class="row" href="%s"><span class="prop-icon">%s</span><span class="row-title">%s</span>%s</a>`, esc(a.URL), icon, esc(t), sub)
	}
	b.WriteString(`</div></section>`)
	return b.String()
}

func (r *pageRenderer) activity(iss *Issue) string {
	type item struct {
		at   time.Time
		html string
	}
	var items []item
	event := func(u *User, text string, at time.Time) item {
		who := "Someone"
		if u != nil {
			who = u.String()
		}
		return item{at, fmt.Sprintf(`<div class="event">%s<span><b>%s</b> %s</span><span class="dot">·</span><time>%s</time></div>`,
			avatarHTML(u, 16), esc(who), text, ago(at))}
	}
	items = append(items, event(iss.Creator, "created the issue", iss.CreatedAt))
	for _, h := range iss.History.Nodes {
		switch {
		case h.ToState != nil && h.FromState != nil:
			items = append(items, event(h.Actor, fmt.Sprintf(`moved from %s%s to %s%s`,
				stateIcon12(h.FromState), esc(h.FromState.Name), stateIcon12(h.ToState), esc(h.ToState.Name)), h.CreatedAt))
		case h.ToAssignee != nil:
			text := "assigned to <b>" + esc(h.ToAssignee.String()) + "</b>"
			if h.Actor != nil && h.Actor.String() == h.ToAssignee.String() {
				text = "self-assigned the issue"
			}
			items = append(items, event(h.Actor, text, h.CreatedAt))
		case h.FromAssignee != nil:
			items = append(items, event(h.Actor, "removed the assignee", h.CreatedAt))
		}
	}

	replies := map[string][]Comment{}
	for _, c := range iss.Comments.Nodes {
		if c.Parent != nil {
			replies[c.Parent.ID] = append(replies[c.Parent.ID], c)
		}
	}
	for _, c := range iss.Comments.Nodes {
		if c.Parent != nil {
			continue
		}
		var b strings.Builder
		b.WriteString(`<article class="comment">` + r.comment(c))
		for _, rep := range replies[c.ID] {
			b.WriteString(`<div class="reply">` + r.comment(rep) + `</div>`)
		}
		b.WriteString(`</article>`)
		items = append(items, item{c.CreatedAt, b.String()})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].at.Before(items[j].at) })

	n := len(iss.Comments.Nodes)
	count := ""
	if n > 0 {
		count = fmt.Sprintf(`<span class="count">%d comment%s</span>`, n, map[bool]string{true: "", false: "s"}[n == 1])
	}
	var b strings.Builder
	b.WriteString(`<section class="activity"><h2>Activity ` + count + `</h2><div class="timeline">`)
	for _, it := range items {
		b.WriteString(it.html)
	}
	b.WriteString(`</div></section>`)
	return b.String()
}

func (r *pageRenderer) comment(c Comment) string {
	via := ""
	if c.User != nil && c.BotActor != nil && c.BotActor.Name != "" {
		via = ` <span class="muted">via ` + esc(c.BotActor.Name) + `</span>`
	}
	return fmt.Sprintf(`<header>%s<b>%s</b>%s<time>%s</time></header><div class="prose">%s</div>`,
		avatarHTML(c.User, 20), esc(c.Author()), via, ago(c.CreatedAt), r.markdown(c.Body))
}

// ---- markdown ----

// mdSection is part of an issue's markdown: plain text, or one of Linear's
// collapsible sections, written as +++ Title … +++.
type mdSection struct {
	title       string
	body        string
	collapsible bool
}

// splitSections splits markdown into its collapsible sections and the text
// between them. Sections titled "Agent notes" are left out: they hold notes
// for coding agents, not for people reading the issue.
func splitSections(src string) []mdSection {
	var out []mdSection
	var buf []string
	cur := mdSection{}
	flush := func() {
		cur.body = strings.Join(buf, "\n")
		if strings.TrimSpace(cur.body) != "" && !(cur.collapsible && strings.EqualFold(strings.TrimSpace(cur.title), "agent notes")) {
			out = append(out, cur)
		}
		buf = nil
	}
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "+++") {
			flush()
			if name := strings.TrimSpace(strings.TrimPrefix(t, "+++")); name != "" || !cur.collapsible {
				cur = mdSection{title: name, collapsible: true}
			} else {
				cur = mdSection{}
			}
			continue
		}
		buf = append(buf, l)
	}
	flush()
	return out
}

// markdown renders Linear's markdown. A page can't be clicked open, so
// collapsible sections are shown open. Links to issues and bare IDs become
// issue links.
func (r *pageRenderer) markdown(src string) string {
	var out strings.Builder
	for _, sec := range splitSections(src) {
		var b bytes.Buffer
		_ = md.Convert([]byte(sec.body), &b)
		if sec.collapsible {
			out.WriteString(`<details open><summary>` + esc(sec.title) + `</summary>` + b.String() + `</details>`)
		} else {
			out.WriteString(b.String())
		}
	}
	return r.linkIssues(out.String())
}

var (
	issueURL  = regexp.MustCompile(`href="https://linear\.app/[^/"]+/issue/([A-Za-z0-9]+-[0-9]+)[^"]*"`)
	tagOrText = regexp.MustCompile(`<[^>]*>|[^<]+`)
	uploadSrc = regexp.MustCompile(`src="(https://uploads\.linear\.app/[^"]+)"`)
)

func (r *pageRenderer) linkIssues(h string) string {
	h = issueURL.ReplaceAllStringFunc(h, func(m string) string {
		id := strings.ToUpper(issueURL.FindStringSubmatch(m)[1])
		return `class="ref" href="` + issueHref(id) + `"`
	})
	if len(r.o.Teams) == 0 {
		return h
	}
	// Link bare IDs in text, but not inside links or code.
	var b strings.Builder
	skip := 0
	for _, tok := range tagOrText.FindAllString(h, -1) {
		if strings.HasPrefix(tok, "<") {
			name := ""
			if f := strings.Fields(strings.Trim(tok, "<>/")); len(f) > 0 {
				name = strings.ToLower(f[0])
			}
			if name == "a" || name == "code" || name == "pre" {
				if strings.HasPrefix(tok, "</") {
					skip--
				} else {
					skip++
				}
			}
			b.WriteString(tok)
			continue
		}
		if skip > 0 {
			b.WriteString(tok)
			continue
		}
		b.WriteString(idPattern.ReplaceAllStringFunc(tok, func(m string) string {
			p := idPattern.FindStringSubmatch(m)
			if !r.o.Teams[strings.ToUpper(p[1])] || m != strings.ToUpper(m) {
				return m
			}
			return `<a class="ref" href="` + issueHref(m) + `">` + m + `</a>`
		}))
	}
	return b.String()
}

// inlineImages swaps Linear's upload URLs, which need the API key, for the
// image data, so they show in the page.
func (r *pageRenderer) inlineImages(h string) string {
	if r.o.Key == "" {
		return h
	}
	urls := map[string]string{}
	for _, m := range uploadSrc.FindAllStringSubmatch(h, 20) {
		urls[html.UnescapeString(m[1])] = ""
	}
	if len(urls) == 0 {
		return h
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for u := range urls {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			req.Header.Set("Authorization", r.o.Key)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
			if err != nil || resp.StatusCode != 200 {
				return
			}
			ct := resp.Header.Get("Content-Type")
			if !strings.HasPrefix(ct, "image/") {
				ct = http.DetectContentType(data)
			}
			mu.Lock()
			urls[u] = "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(data)
			mu.Unlock()
		}(u)
	}
	wg.Wait()
	return uploadSrc.ReplaceAllStringFunc(h, func(m string) string {
		u := html.UnescapeString(uploadSrc.FindStringSubmatch(m)[1])
		if d := urls[u]; d != "" {
			return `src="` + d + `"`
		}
		return m
	})
}

// ---- small pieces ----

func esc(s string) string { return template.HTMLEscapeString(s) }

func issueHref(id string) string { return "rexlinear://issue/" + esc(id) }

func initials(name string) string {
	var ini []rune
	for _, f := range strings.Fields(name) {
		ini = append(ini, []rune(strings.ToUpper(f))[0])
		if len(ini) == 2 {
			break
		}
	}
	if len(ini) == 0 {
		return "?"
	}
	return string(ini)
}

func avatarHTML(u *User, size int) string {
	name := "?"
	if u != nil {
		name = u.String()
	}
	h := 0
	for _, r := range name {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	color := avatarColors[h%len(avatarColors)]
	fallback := fmt.Sprintf(`<span class="avatar" style="width:%dpx;height:%dpx;font-size:%dpx;background:%s">%s</span>`,
		size, size, size*9/20, color, esc(initials(name)))
	if u == nil || u.AvatarURL == "" {
		return fallback
	}
	return fmt.Sprintf(`<span class="avatar" style="width:%dpx;height:%dpx;background:%s;font-size:%dpx">%s<img src="%s" onerror="this.remove()"></span>`,
		size, size, color, size*9/20, esc(initials(name)), esc(u.AvatarURL))
}

// Status icons drawn the way Linear draws them.
func stateIconSized(s *State, size int) string {
	color, typ := "#95a2b3", "unstarted"
	if s != nil {
		if s.Color != "" {
			color = s.Color
		}
		typ = s.Type
	}
	c := esc(color)
	if luminance(color) > 0.85 {
		// Very light colours, like Linear's default for Todo, would vanish
		// on a light background.
		c = "var(--fg3)"
	}
	var inner string
	switch typ {
	case "backlog":
		inner = `<circle cx="7" cy="7" r="6" fill="none" stroke="` + c + `" stroke-width="1.5" stroke-dasharray="1.4 1.65"/>`
	case "triage":
		inner = `<circle cx="7" cy="7" r="6" fill="none" stroke="` + c + `" stroke-width="1.5"/><path d="M4.5 7h5M7.5 5l2 2-2 2" stroke="` + c + `" stroke-width="1.3" fill="none" stroke-linecap="round" stroke-linejoin="round"/>`
	case "started":
		inner = `<circle cx="7" cy="7" r="6" fill="none" stroke="` + c + `" stroke-width="1.5"/><path d="M7 3.5a3.5 3.5 0 0 1 0 7z" fill="` + c + `"/>`
	case "completed":
		inner = `<circle cx="7" cy="7" r="6.5" fill="` + c + `"/><path d="M4.4 7.2l1.8 1.8 3.5-3.7" stroke="var(--bg)" stroke-width="1.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/>`
	case "canceled", "duplicate":
		inner = `<circle cx="7" cy="7" r="6.5" fill="` + c + `"/><path d="M5 5l4 4M9 5l-4 4" stroke="var(--bg)" stroke-width="1.5" stroke-linecap="round"/>`
	default:
		inner = `<circle cx="7" cy="7" r="6" fill="none" stroke="` + c + `" stroke-width="1.5"/>`
	}
	return fmt.Sprintf(`<svg class="state" width="%d" height="%d" viewBox="0 0 14 14">%s</svg>`, size, size, inner)
}

func stateIcon16(s *State) string { return stateIconSized(s, 14) }
func stateIcon12(s *State) string { return stateIconSized(s, 12) }

func priorityIcon(p int) string {
	if p == 1 {
		return `<svg width="14" height="14" viewBox="0 0 14 14"><rect x="1" y="1" width="12" height="12" rx="3" fill="#f2994a"/><path d="M7 3.8v4" stroke="#fff" stroke-width="1.6" stroke-linecap="round"/><circle cx="7" cy="10.2" r=".95" fill="#fff"/></svg>`
	}
	if p == 0 {
		return `<svg width="14" height="14" viewBox="0 0 14 14" class="faint"><rect x="1.5" y="6.25" width="3" height="1.5" rx=".5" fill="currentColor"/><rect x="5.5" y="6.25" width="3" height="1.5" rx=".5" fill="currentColor"/><rect x="9.5" y="6.25" width="3" height="1.5" rx=".5" fill="currentColor"/></svg>`
	}
	filled := map[int]int{2: 3, 3: 2, 4: 1}[p]
	var b strings.Builder
	b.WriteString(`<svg width="14" height="14" viewBox="0 0 14 14">`)
	for i, h := range []float64{5, 8, 11} {
		op := "1"
		if i >= filled {
			op = ".3"
		}
		fmt.Fprintf(&b, `<rect x="%g" y="%g" width="3" height="%g" rx="1" fill="currentColor" opacity="%s"/>`, 1.5+float64(i)*4, 12.5-h, h, op)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func teamIcon(color, name string) string {
	if color == "" {
		color = "#5e6ad2"
	}
	return fmt.Sprintf(`<span class="team-icon" style="background:%s">%s</span>`, esc(color), esc(string([]rune(strings.ToUpper(name + "?"))[0])))
}

func projectIcon(color string) string {
	if color == "" {
		color = "#95a2b3"
	}
	return `<svg width="14" height="14" viewBox="0 0 14 14"><path d="M2.5 2.5h9v9h-9z" fill="none" stroke="` + esc(color) + `" stroke-width="1.5" stroke-linejoin="round"/><path d="M5 5h4v4H5z" fill="` + esc(color) + `"/></svg>`
}

const (
	iconLink       = `<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M6.5 9.5l3-3M7 4.5l1.2-1.2a2.8 2.8 0 0 1 4 4L11 8.5M9 11.5l-1.2 1.2a2.8 2.8 0 0 1-4-4L5 7.5"/></svg>`
	iconBranch     = `<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="4.5" cy="3.5" r="1.5"/><circle cx="4.5" cy="12.5" r="1.5"/><circle cx="11.5" cy="5" r="1.5"/><path d="M4.5 5v6M11.5 6.5c0 3-7 2-7 4.5"/></svg>`
	iconGitHub     = `<svg width="14" height="14" viewBox="0 0 16 16" fill="currentColor"><path d="M8 .2a8 8 0 0 0-2.5 15.6c.4 0 .5-.2.5-.4v-1.5c-2.2.5-2.7-1-2.7-1-.4-.9-.9-1.2-.9-1.2-.7-.5.1-.5.1-.5.8.1 1.2.8 1.2.8.7 1.3 1.9.9 2.3.7.1-.5.3-.9.5-1.1-1.8-.2-3.6-.9-3.6-4 0-.9.3-1.6.8-2.1-.1-.2-.4-1 .1-2.1 0 0 .7-.2 2.2.8a7.4 7.4 0 0 1 4 0c1.5-1 2.2-.8 2.2-.8.4 1.1.2 1.9.1 2.1.5.6.8 1.3.8 2.1 0 3.1-1.9 3.7-3.6 3.9.3.3.5.8.5 1.5v2.2c0 .2.1.5.6.4A8 8 0 0 0 8 .2z"/></svg>`
	iconUnassigned = `<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3"><circle cx="8" cy="8" r="6.5" stroke-dasharray="2 2"/><circle cx="8" cy="6.5" r="2"/><path d="M4.5 12.2c.8-1.5 2-2.2 3.5-2.2s2.7.7 3.5 2.2"/></svg>`
	iconEstimate   = `<svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M7 1.5l5 3v5l-5 3-5-3v-5z"/></svg>`
	iconCalendar   = `<svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="1.5" y="2.5" width="11" height="10" rx="2"/><path d="M1.5 5.5h11M4.5 1v3M9.5 1v3"/></svg>`
	iconCycle      = `<svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><path d="M12 7a5 5 0 1 1-1.5-3.6M12 1.8v2.4H9.6"/></svg>`
)

// relatedBlock lists related issues under the description; narrow panes show
// it in place of the sidebar's list.
func (r *pageRenderer) relatedBlock(iss *Issue) string {
	rels := iss.Relations()
	if len(rels) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="block narrow-only"><h2>Related <span class="count">%d</span></h2><div class="rows">`, len(rels))
	for _, rel := range rels {
		b.WriteString(r.issueRow(rel.Issue, true))
	}
	b.WriteString(`</div></section>`)
	return b.String()
}
