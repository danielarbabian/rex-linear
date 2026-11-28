package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/aymanbagabas/go-osc52/v2"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const maxTextWidth = 100

var (
	dim     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#8a8a8a", Dark: "#6c6c6c"})
	faint   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#b0b0b0", Dark: "#4a4a4a"})
	bold    = lipgloss.NewStyle().Bold(true)
	idStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5e6ad2", Dark: "#8b93f8"}).Bold(true)
	keyHint = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#555", Dark: "#aaa"})
	errText = lipgloss.NewStyle().Foreground(lipgloss.Color("#eb5757"))
	okText  = lipgloss.NewStyle().Foreground(lipgloss.Color("#4cb782"))
)

type loadedMsg struct {
	id    string
	issue *Issue
	err   error
	html  string // the page to draw, when the pane can show images
}

type resizeMsg struct{ n int }

// dropPageMsg removes a page's images once the page that replaced it is on
// screen, so the pane never shows a missing image.
type dropPageMsg struct{ p *page }

type clearFlashMsg struct{ n int }

type model struct {
	key      string
	dark     bool
	id       string
	issue    *Issue
	err      error
	loading  bool
	history  []string
	comments bool

	width, height int
	vp            viewport.Model
	spin          spinner.Model
	input         textinput.Model
	prompting     bool

	flash  string
	flashN int

	md      *glamour.TermRenderer
	mdWidth int

	// The page drawn as images, when the terminal can show them.
	gfx     *graphics
	geom    geometry
	pg      *page
	job     int // the render being waited for
	scroll  int // in rows
	resizeN int
}

func newModel(key, id string, dark bool) model {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = dim
	in := textinput.New()
	in.Prompt = "Go to issue: "
	in.Placeholder = "ENG-123"
	in.CharLimit = 200
	return model{key: key, id: id, dark: dark, loading: true, comments: true, spin: sp, input: in, vp: viewport.New(0, 0)}
}

// load fetches an issue and, when the pane can show images, builds its page
// too, off the UI thread.
func load(key, id string, gfx *graphics) tea.Cmd {
	return func() tea.Msg {
		var iss *Issue
		var err error
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		switch {
		case os.Getenv("REX_LINEAR_FIXTURES") != "":
			iss, err = fixtureIssue(os.Getenv("REX_LINEAR_FIXTURES"), id)
		case key == "":
			err = errNoKey
		default:
			iss, err = fetchIssue(ctx, key, id)
		}
		msg := loadedMsg{id: id, issue: iss, err: err}
		if gfx != nil && iss != nil {
			o := gfx.opts
			if key != "" {
				o.Key = key
				o.Teams, _ = teamKeys(ctx, key)
			}
			msg.html = renderPage(iss, issueJumps(iss), o)
		}
		return msg
	}
}

func (m model) Init() tea.Cmd {
	if m.err != nil {
		return tea.SetWindowTitle(m.id)
	}
	return tea.Batch(load(m.key, m.id, m.gfx), m.spin.Tick, tea.SetWindowTitle(m.id))
}

func (m *model) startLoading(id string) tea.Cmd {
	m.loading, m.err = true, nil
	return tea.Batch(load(m.key, id, m.gfx), m.spin.Tick, tea.SetWindowTitle(id))
}

func (m *model) setFlash(s string) tea.Cmd {
	if !strings.Contains(s, "✕") { // errors bring their own mark
		s = okText.Render("✓ ") + s
	}
	m.flash = s
	m.flashN++
	n := m.flashN
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return clearFlashMsg{n} })
}

func (m *model) goTo(id string) tea.Cmd {
	if id == "" || (id == m.id && m.issue != nil) {
		return nil
	}
	if m.id != "" && m.issue != nil {
		m.history = append(m.history, m.id)
	}
	m.id = id
	return m.startLoading(id)
}

// openPrompt shows the go-to field, empty.
func (m *model) openPrompt() tea.Cmd {
	m.prompting = true
	m.input.SetValue("")
	return m.input.Focus()
}

func (m *model) closePrompt() {
	m.prompting = false
	m.input.Blur()
}

// action runs one of the page's buttons, or the same key in the pane.
func (m *model) action(name string) tea.Cmd {
	iss := m.issue
	if iss == nil {
		return nil
	}
	switch name {
	case "open", "open-browser":
		if err := openURL(iss.URL, name == "open"); err != nil {
			return m.setFlash(errText.Render("✕ " + err.Error()))
		}
		if name == "open" {
			return m.setFlash("Opened " + iss.Identifier + " in Linear")
		}
		return m.setFlash("Opened " + iss.Identifier + " in the browser")
	case "copy-id":
		copyText(iss.Identifier)
		return m.setFlash("Copied " + iss.Identifier)
	case "copy-url":
		copyText(iss.URL)
		return m.setFlash("Copied link")
	case "copy-branch":
		copyText(iss.BranchName)
		return m.setFlash("Copied " + iss.BranchName)
	}
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		if m.gfx == nil {
			return m, nil
		}
		// Redraw the page for the new width once resizing settles.
		m.resizeN++
		n := m.resizeN
		return m, tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return resizeMsg{n} })

	case resizeMsg:
		if msg.n != m.resizeN || m.gfx == nil {
			return m, nil
		}
		g := paneGeometry()
		if g.ok() && (m.pg == nil || g.cols != m.pg.geom.cols || g.cellW != m.pg.geom.cellW) && m.issue != nil {
			m.geom = g
			m.loading = true
			return m, tea.Batch(load(m.key, m.id, m.gfx), m.spin.Tick)
		}
		m.geom = g
		m.clampScroll()
		return m, nil

	case renderedMsg:
		if msg.ID != m.job {
			return m, nil
		}
		m.loading = false
		if msg.Error != "" {
			return m, m.setFlash(errText.Render("✕ " + msg.Error))
		}
		ids := m.gfx.upload(msg.Tiles, m.geom.cols)
		old := m.pg
		same := old != nil && m.issue != nil && old.issue == m.issue.Identifier
		m.pg = &page{issue: m.issue.Identifier, ids: ids, rows: msg.Rows, links: msg.Links, geom: m.geom, render: msg.ID}
		if !same {
			m.scroll = 0
		}
		m.clampScroll()
		if old == nil {
			return m, nil
		}
		return m, tea.Tick(300*time.Millisecond, func(time.Time) tea.Msg { return dropPageMsg{old} })

	case dropPageMsg:
		m.gfx.remove(msg.p)
		return m, nil

	case tea.MouseMsg:
		if m.pg == nil {
			break
		}
		switch {
		case msg.Button == tea.MouseButtonWheelUp:
			m.scrollBy(-3)
			return m, nil
		case msg.Button == tea.MouseButtonWheelDown:
			m.scrollBy(3)
			return m, nil
		case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
			return m, m.click(msg.X, msg.Y)
		}
		return m, nil

	case loadedMsg:
		if msg.id != m.id {
			return m, nil
		}
		if msg.err != nil {
			m.loading = false
			m.err = msg.err
			// Leave the previous issue on screen if there was one.
			if m.issue != nil {
				m.err = nil
				if m.id != m.issue.Identifier && len(m.history) > 0 {
					m.id = m.history[len(m.history)-1]
					m.history = m.history[:len(m.history)-1]
				}
				m.layout()
				return m, tea.Batch(m.setFlash(errText.Render("✕ "+msg.err.Error())), tea.SetWindowTitle(m.id))
			}
			m.layout()
			return m, nil
		}
		refresh := m.issue != nil && m.issue.Identifier == msg.issue.Identifier
		m.issue = msg.issue
		m.id = msg.issue.Identifier
		m.layout()
		if !refresh {
			m.vp.GotoTop()
		}
		if msg.html != "" {
			if !m.geom.ok() {
				m.geom = paneGeometry()
			}
			if m.geom.ok() {
				// Still loading until the page is drawn.
				m.job = m.gfx.render(msg.html, m.geom)
				return m, tea.SetWindowTitle(m.id + " " + m.issue.Title)
			}
		}
		m.loading = false
		return m, tea.SetWindowTitle(m.id + " " + m.issue.Title)

	case spinner.TickMsg:
		if !m.loading {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case clearFlashMsg:
		if msg.n == m.flashN {
			m.flash = ""
		}
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+g" {
			// Sent by the Rex action to reuse this pane: always start fresh.
			return m, m.openPrompt()
		}
		if m.prompting {
			switch msg.String() {
			case "enter":
				m.closePrompt()
				id := normalizeID(m.input.Value())
				if id == "" {
					return m, nil
				}
				return m, m.goTo(id)
			case "esc", "ctrl+c":
				m.closePrompt()
				return m, nil
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}
		return m.handleKey(msg)
	}

	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	iss := m.issue
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "backspace", "[", "h", "left":
		if len(m.history) == 0 {
			if msg.String() == "esc" {
				return m, tea.Quit
			}
			return m, nil
		}
		prev := m.history[len(m.history)-1]
		m.history = m.history[:len(m.history)-1]
		m.id = prev
		return m, m.startLoading(prev)
	case ":", "/":
		return m, m.openPrompt()
	case "r":
		if m.key == "" && os.Getenv("REX_LINEAR_FIXTURES") == "" {
			// Pick up a key saved with `rex-linear auth` since this started.
			k, err := apiKey()
			if err != nil {
				m.err = err
				m.layout()
				return m, nil
			}
			m.key = k
		}
		return m, m.startLoading(m.id)
	case "g", "home":
		m.vp.GotoTop()
		m.scroll = 0
		return m, nil
	case "G", "end":
		m.vp.GotoBottom()
		m.scroll = 1 << 30
		m.clampScroll()
		return m, nil
	case "c":
		m.comments = !m.comments
		m.layout()
		return m, nil
	}
	if iss == nil {
		return m, nil
	}
	switch s := msg.String(); s {
	case "o":
		return m, m.action("open")
	case "O":
		return m, m.action("open-browser")
	case "y":
		return m, m.action("copy-id")
	case "Y":
		return m, m.action("copy-url")
	case "b":
		return m, m.action("copy-branch")
	case "p":
		if iss.Parent != nil {
			return m, m.goTo(iss.Parent.Identifier)
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		n := int(s[0] - '1')
		if j := m.jumps(); n < len(j) {
			return m, m.goTo(j[n])
		}
	}
	if m.pg != nil {
		view := m.pageRows()
		switch msg.String() {
		case "j", "down", "ctrl+n":
			m.scrollBy(2)
		case "k", "up", "ctrl+p":
			m.scrollBy(-2)
		case " ", "f", "pgdown", "ctrl+f":
			m.scrollBy(view - 2)
		case "pgup", "ctrl+b":
			m.scrollBy(-(view - 2))
		case "d", "ctrl+d":
			m.scrollBy(view / 2)
		case "u", "ctrl+u":
			m.scrollBy(-view / 2)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

// Panes at least this wide get Linear's properties sidebar on the right;
// narrower ones show the properties under the title.
const (
	wideWidth    = 96
	sidebarWidth = 34
)

func (m model) wide() bool { return m.width >= wideWidth && m.issue != nil }

func (m model) mainWidth() int {
	if m.wide() {
		return m.width - sidebarWidth
	}
	return m.width
}

// textWidth is the wrap width for text in the main column.
func (m model) textWidth() int {
	return max(20, min(m.mainWidth()-4, maxTextWidth))
}

// jumps are the issues the number keys open: sub-issues, then related ones.
func (m model) jumps() []string {
	if m.issue == nil {
		return nil
	}
	return issueJumps(m.issue)
}

func issueJumps(iss *Issue) []string {
	ids := []string{}
	for _, c := range iss.Children.Nodes {
		ids = append(ids, c.Identifier)
	}
	for _, r := range iss.Relations() {
		ids = append(ids, r.Issue.Identifier)
	}
	return ids
}

func (m model) jumpKey(id string) string {
	for i, j := range m.jumps() {
		if j == id && i < 9 {
			return keyHint.Render(fmt.Sprint(i + 1))
		}
	}
	return " "
}

// layout sizes the viewport around the header and footer and re-renders the
// body for the current width.
func (m *model) layout() {
	if m.width == 0 {
		return
	}
	header := lipgloss.Height(m.headerView())
	footer := lipgloss.Height(m.footerView())
	m.vp.Width = m.mainWidth()
	m.vp.Height = max(1, m.height-header-footer)
	m.vp.SetContent(m.bodyView())
}

func (m *model) markdown(src string, width int) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}
	if m.md == nil || m.mdWidth != width {
		style := styles.DarkStyleConfig
		if !m.dark {
			style = styles.LightStyleConfig
		}
		// The column has its own padding, so drop glamour's margins.
		zero := uint(0)
		style.Document.Margin = &zero
		style.Document.BlockPrefix, style.Document.BlockSuffix = "", ""
		style.CodeBlock.Margin = &zero
		r, err := glamour.NewTermRenderer(
			glamour.WithStyles(style),
			glamour.WithWordWrap(width),
			glamour.WithEmoji(),
		)
		if err != nil {
			return src
		}
		m.md, m.mdWidth = r, width
	}
	out, err := m.md.Render(linearMarkdown(src))
	if err != nil {
		return src
	}
	return strings.Trim(out, "\n")
}

// headerView is the breadcrumb bar: Team › Project › ID, like Linear's.
func (m model) headerView() string {
	w := m.width - 4
	crumbs := []string{}
	if m.issue != nil {
		crumbs = append(crumbs, dim.Render(m.issue.Team.Name))
		if m.issue.Project != nil {
			crumbs = append(crumbs, dim.Render(m.issue.Project.Name))
		}
		crumbs = append(crumbs, idStyle.Render(hyperlink(m.issue.URL, m.issue.Identifier)))
	} else {
		crumbs = append(crumbs, idStyle.Render(m.id))
	}
	left := strings.Join(crumbs, faint.Render(" › "))

	right := ""
	switch {
	case m.loading:
		right = m.spin.View() + dim.Render(" Loading "+m.id+"…")
	case m.issue != nil:
		right = dim.Render("updated " + ago(m.issue.UpdatedAt))
	}
	if lipgloss.Width(left)+lipgloss.Width(right)+2 > w {
		left = ansiTruncate(left, max(10, w-lipgloss.Width(right)-2))
	}
	gap := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	bar := left + strings.Repeat(" ", gap) + right
	return lipgloss.NewStyle().Padding(0, 2).Render(bar) + "\n" + faint.Render(strings.Repeat("─", m.width))
}

func (m model) propertyLines() (status, priority, assignee string) {
	iss := m.issue
	status = stateBadge(iss.State)
	priority = priorityBadge(iss.Priority, iss.PriorityLabel)
	if priority == "" {
		priority = faint.Render("---") + dim.Render(" No priority")
	}
	if iss.Assignee != nil {
		assignee = avatar(iss.Assignee.String()) + " " + iss.Assignee.String()
	} else {
		assignee = faint.Render("◯") + dim.Render(" Unassigned")
	}
	return
}

func labelChips(ls []Label) []string {
	var out []string
	for _, l := range ls {
		out = append(out, lipgloss.NewStyle().Foreground(lipgloss.Color(l.Color)).Render("●")+" "+l.Name)
	}
	return out
}

// sidebarView is the Properties column shown in wide panes.
func (m model) sidebarView(height int) string {
	iss := m.issue
	w := sidebarWidth - 5 // border and padding
	head := func(s string) string { return dim.Render(s) }
	trunc := func(s string) string { return ansiTruncate(s, w) }

	status, priority, assignee := m.propertyLines()
	blocks := []string{head("Properties") + "\n\n" + trunc(status) + "\n" + trunc(priority) + "\n" + trunc(assignee)}

	var extra []string
	if iss.Estimate != nil {
		extra = append(extra, dim.Render("◇ ")+fmt.Sprintf("%g points", *iss.Estimate))
	}
	if iss.DueDate != "" {
		extra = append(extra, dim.Render("◷ ")+"Due "+iss.DueDate)
	}
	if len(extra) > 0 {
		blocks[0] += "\n" + strings.Join(extra, "\n")
	}

	if len(iss.Labels.Nodes) > 0 {
		blocks = append(blocks, head("Labels")+"\n\n"+wrapJoin(labelChips(iss.Labels.Nodes), "  ", w))
	}
	if iss.Project != nil {
		blocks = append(blocks, head("Project")+"\n\n"+trunc(dim.Render("▣ ")+iss.Project.Name))
	}
	if iss.Cycle != nil {
		blocks = append(blocks, head("Cycle")+"\n\n"+trunc(dim.Render("↻ ")+cycleName(iss)))
	}
	if rels := iss.Relations(); len(rels) > 0 {
		var b strings.Builder
		b.WriteString(head("Related"))
		last := ""
		for _, r := range rels {
			if r.Kind != last && r.Kind != "Related" {
				b.WriteString("\n" + faint.Render(r.Kind))
			}
			last = r.Kind
			b.WriteString("\n" + trunc(m.jumpKey(r.Issue.Identifier)+" "+refTitle(r.Issue)))
		}
		blocks = append(blocks, strings.Replace(b.String(), "\n", "\n\n", 1))
	}

	body := strings.Join(blocks, "\n\n\n")
	return lipgloss.NewStyle().
		Width(sidebarWidth-1).Height(height).MaxHeight(height).
		Padding(1, 2, 0, 2).
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(faint.GetForeground()).
		Render(body)
}

func (m *model) bodyView() string {
	if m.err != nil {
		msg := errText.Render("✕ " + m.err.Error())
		if m.err == errNoKey || strings.Contains(m.err.Error(), "API key") {
			msg += "\n\n" + dim.Render("Create a personal API key in Linear: Settings → Security & access.") +
				"\n" + dim.Render("Then run ") + bold.Render("rex-linear auth") + dim.Render(" in any pane, and press r here.")
		}
		return lipgloss.NewStyle().Padding(1, 2).Render(msg)
	}
	if m.issue == nil {
		return ""
	}
	iss := m.issue
	tw := m.textWidth()
	col := lipgloss.NewStyle().PaddingLeft(2)
	var parts []string

	top := ""
	if iss.Parent != nil {
		top = dim.Render("Sub-issue of ") + refLine(*iss.Parent) + "  " + keyHint.Render("p") + "\n\n"
	}
	parts = append(parts, col.PaddingTop(1).Render(top+titleStyle.Width(tw).Render(iss.Title)))

	if !m.wide() {
		status, priority, assignee := m.propertyLines()
		props := []string{status, priority, assignee}
		if iss.Cycle != nil {
			props = append(props, dim.Render("↻ ")+cycleName(iss))
		}
		if iss.Estimate != nil {
			props = append(props, fmt.Sprintf("%g pts", *iss.Estimate))
		}
		if iss.DueDate != "" {
			props = append(props, dim.Render("due ")+iss.DueDate)
		}
		line := wrapJoin(props, "   ", tw)
		if len(iss.Labels.Nodes) > 0 {
			line += "\n" + wrapJoin(labelChips(iss.Labels.Nodes), "   ", tw)
		}
		parts = append(parts, col.Render(line))
	}

	if desc := m.markdown(iss.Description, tw); desc != "" {
		parts = append(parts, col.Render(desc))
	} else {
		parts = append(parts, col.Render(faint.Italic(true).Render("No description")))
	}

	if n := len(iss.Children.Nodes); n > 0 {
		var b strings.Builder
		b.WriteString(section("Sub-issues", n, tw))
		for _, c := range iss.Children.Nodes {
			b.WriteString("\n" + m.jumpKey(c.Identifier) + " " + ansiTruncate(refLine(c), tw-2))
		}
		parts = append(parts, col.Render(b.String()))
	}

	if rels := iss.Relations(); len(rels) > 0 && !m.wide() {
		var b strings.Builder
		b.WriteString(section("Related", len(rels), tw))
		for _, r := range rels {
			kind := ""
			if r.Kind != "Related" {
				kind = faint.Render(r.Kind + " ")
			}
			b.WriteString("\n" + m.jumpKey(r.Issue.Identifier) + " " + kind + ansiTruncate(refLine(r.Issue), tw-2-lipgloss.Width(kind)))
		}
		parts = append(parts, col.Render(b.String()))
	}

	if n := len(iss.Attach.Nodes); n > 0 {
		var b strings.Builder
		b.WriteString(section("Links", n, tw))
		for _, a := range iss.Attach.Nodes {
			t := a.Title
			if t == "" {
				t = a.URL
			}
			line := dim.Render("↗ ") + hyperlink(a.URL, t)
			if a.Subtitle != "" {
				line += dim.Render("  " + a.Subtitle)
			}
			b.WriteString("\n" + ansiTruncate(line, tw))
		}
		parts = append(parts, col.Render(b.String()))
	}

	parts = append(parts, m.activityView(tw))
	return strings.Join(parts, "\n\n") + "\n"
}

// activityView is the "Activity" feed: who created the issue, then each
// comment as a card with its replies inside.
func (m *model) activityView(tw int) string {
	iss := m.issue
	col := lipgloss.NewStyle().PaddingLeft(2)
	n := len(iss.Comments.Nodes)

	head := titleStyle.Render("Activity")
	if n > 0 {
		toggle := "c hide"
		if !m.comments {
			toggle = "c show"
		}
		label := fmt.Sprintf("%d comment", n)
		if n != 1 {
			label += "s"
		}
		right := dim.Render(label+" · ") + keyHint.Render(toggle)
		head += strings.Repeat(" ", max(1, tw-lipgloss.Width(head)-lipgloss.Width(right))) + right
	}
	out := []string{faint.Render(strings.Repeat("─", tw)) + "\n\n" + head}

	if iss.Creator != nil {
		out = append(out, avatar(iss.Creator.String())+" "+dim.Render(iss.Creator.String()+" created · "+ago(iss.CreatedAt)))
	}
	if n == 0 || !m.comments {
		return col.Render(strings.Join(out, "\n\n"))
	}

	replies := map[string][]Comment{}
	var roots []Comment
	for _, c := range iss.Comments.Nodes {
		if c.Parent != nil {
			replies[c.Parent.ID] = append(replies[c.Parent.ID], c)
		} else {
			roots = append(roots, c)
		}
	}
	inner := tw - 4 // card border and padding
	byline := func(c Comment) string {
		s := avatar(c.Author()) + " " + bold.Render(c.Author())
		if c.User != nil && c.BotActor != nil && c.BotActor.Name != "" {
			s += dim.Render(" via " + c.BotActor.Name)
		}
		return s + dim.Render("  "+ago(c.CreatedAt))
	}
	for _, c := range roots {
		card := []string{byline(c) + "\n" + m.markdown(c.Body, inner)}
		for _, r := range replies[c.ID] {
			card = append(card, faint.Render(strings.Repeat("┄", inner))+"\n"+byline(r)+"\n"+m.markdown(r.Body, inner))
		}
		out = append(out, cardStyle.Width(tw-2).Render(strings.Join(card, "\n\n")))
	}
	return col.Render(strings.Join(out, "\n\n"))
}

func (m model) footerView() string {
	if m.prompting {
		return lipgloss.NewStyle().Padding(0, 2).Width(m.width).Render(m.input.View())
	}
	if m.flash != "" {
		return lipgloss.NewStyle().Padding(0, 2).Width(m.width).Render(m.flash)
	}
	keys := [][2]string{{"o", "open"}, {"y", "copy id"}, {"b", "branch"}, {":", "go to"}, {"r", "refresh"}, {"q", "quit"}}
	if len(m.jumps()) > 0 {
		keys = append([][2]string{{"1-9", "jump"}}, keys...)
	}
	if len(m.history) > 0 {
		keys = append([][2]string{{"⌫", "back"}}, keys...)
	}
	var hs []string
	for _, k := range keys {
		hs = append(hs, keyHint.Render(k[0])+" "+dim.Render(k[1]))
	}
	w := m.width - 4
	pct := ""
	if m.issue != nil && m.vp.TotalLineCount() > m.vp.Height {
		pct = fmt.Sprintf("%3.0f%%", m.vp.ScrollPercent()*100)
	}
	// Drop hints from the end until they fit on one line.
	for len(hs) > 1 && lipgloss.Width(strings.Join(hs, "  "))+len(pct)+2 > w {
		hs = hs[:len(hs)-1]
	}
	help := strings.Join(hs, "  ")
	if pct != "" {
		help += strings.Repeat(" ", max(1, w-lipgloss.Width(help)-len(pct))) + dim.Render(pct)
	}
	return faint.Render(strings.Repeat("─", m.width)) + "\n" + lipgloss.NewStyle().Padding(0, 2).Render(help)
}

func (m model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.gfx != nil && (m.pg != nil || m.err == nil) {
		return m.pageView()
	}
	mid := m.vp.View()
	if m.wide() {
		mid = lipgloss.JoinHorizontal(lipgloss.Top, mid, m.sidebarView(m.vp.Height))
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.headerView(), mid, m.footerView())
}

// ---- pieces ----

func stateIcon(t string) string {
	switch t {
	case "triage":
		return "◇"
	case "backlog":
		return "◌"
	case "unstarted":
		return "○"
	case "started":
		return "◐"
	case "completed":
		return "●"
	case "canceled", "duplicate":
		return "⊘"
	}
	return "○"
}

func stateBadge(s State) string {
	st := lipgloss.NewStyle()
	if s.Color != "" {
		st = st.Foreground(lipgloss.Color(s.Color))
	}
	return st.Render(stateIcon(s.Type)) + " " + s.Name
}

func priorityBadge(p int, label string) string {
	switch p {
	case 1:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#f2994a")).Bold(true).Render("!") + " " + label
	case 2:
		return "▮▮▮ " + label
	case 3:
		return "▮▮" + faint.Render("▮") + " " + label
	case 4:
		return "▮" + faint.Render("▮▮") + " " + label
	}
	return ""
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#111", Dark: "#f5f5f5"})
	cardStyle  = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: "#d8d8d8", Dark: "#333333"}).
			Padding(0, 1)
	avatarColors = []string{"#0f83c4", "#5e6ad2", "#d4508e", "#26a269", "#c2660e", "#8e44ad", "#1b998b", "#b5472f"}
)

// avatar draws someone's initials on a colour picked from their name, like
// Linear's avatar circles.
func avatar(name string) string {
	var ini []rune
	for _, f := range strings.Fields(name) {
		ini = append(ini, []rune(strings.ToUpper(f))[0])
		if len(ini) == 2 {
			break
		}
	}
	if len(ini) == 0 {
		ini = []rune{'?'}
	}
	h := 0
	for _, r := range name {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return lipgloss.NewStyle().
		Background(lipgloss.Color(avatarColors[h%len(avatarColors)])).
		Foreground(lipgloss.Color("#ffffff")).Bold(true).
		Render(string(ini))
}

func cycleName(iss *Issue) string {
	if iss.Cycle.Name != "" {
		return iss.Cycle.Name
	}
	return fmt.Sprintf("Cycle %d", iss.Cycle.Number)
}

// refTitle is an issue's state icon and title, as Linear lists related issues.
func refTitle(r IssueRef) string {
	icon := "○"
	st := lipgloss.NewStyle()
	if r.State != nil {
		icon = stateIcon(r.State.Type)
		if r.State.Color != "" {
			st = st.Foreground(lipgloss.Color(r.State.Color))
		}
	}
	return st.Render(icon) + " " + r.Title
}

func ansiTruncate(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}

func refLine(r IssueRef) string {
	s := idStyle.Render(r.Identifier) + " " + r.Title
	if r.State != nil {
		st := lipgloss.NewStyle()
		if r.State.Color != "" {
			st = st.Foreground(lipgloss.Color(r.State.Color))
		}
		s = st.Render(stateIcon(r.State.Type)) + " " + s
	}
	return s
}

func section(name string, n, width int) string {
	label := bold.Render(name) + dim.Render(fmt.Sprintf(" %d ", n))
	return label + faint.Render(strings.Repeat("─", max(0, width-lipgloss.Width(label)-2)))
}

// wrapJoin joins items with sep, starting a new line instead of splitting an
// item when the line would pass width.
func wrapJoin(items []string, sep string, width int) string {
	var lines []string
	cur := ""
	for _, it := range items {
		switch {
		case cur == "":
			cur = it
		case lipgloss.Width(cur+sep+it) > width:
			lines = append(lines, cur)
			cur = it
		default:
			cur += sep + it
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}

func hyperlink(url, text string) string {
	if url == "" {
		return text
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// linearMarkdown turns Linear's collapsible sections (+++ Title … +++) into
// something glamour can show.
func linearMarkdown(src string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "+++") {
			if title := strings.TrimSpace(strings.TrimPrefix(t, "+++")); title != "" {
				lines[i] = "**▸ " + title + "**"
			} else {
				lines[i] = ""
			}
		}
	}
	return strings.Join(lines, "\n")
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case t.Year() == time.Now().Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

func normalizeID(s string) string {
	if m := idPattern.FindStringSubmatch(s); m != nil {
		return strings.ToUpper(m[1]) + "-" + m[2]
	}
	return ""
}

// openURL opens an issue in the Linear app when inApp is set and the app is
// installed, otherwise in the browser.
func openURL(url string, inApp bool) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("opening links only works on macOS")
	}
	if inApp && strings.HasPrefix(url, "https://linear.app/") {
		if _, err := os.Stat("/Applications/Linear.app"); err == nil {
			return exec.Command("open", "linear://"+strings.TrimPrefix(url, "https://linear.app/")).Run()
		}
	}
	return exec.Command("open", url).Run()
}

// copyText copies with OSC 52 so it lands on the clipboard of the Rex app
// you're using, even when the server is another machine.
func copyText(s string) {
	if s == "" {
		return
	}
	_, _ = osc52.New(s).WriteTo(os.Stderr)
}

// ---- the page drawn as images ----

// pageRows is how many rows show the page: all but the footer.
func (m model) pageRows() int { return max(1, m.height-1) }

func (m *model) scrollBy(n int) {
	m.scroll += n
	m.clampScroll()
}

func (m *model) clampScroll() {
	if m.pg == nil {
		m.scroll = 0
		return
	}
	m.scroll = max(0, min(m.scroll, m.pg.rows-m.pageRows()))
}

// click follows the link under a cell of the page.
func (m *model) click(col, row int) tea.Cmd {
	if m.pg == nil || row >= m.pageRows() {
		return nil
	}
	g := m.pg.geom
	x := (float64(col) + 0.5) * g.cellW / g.scale
	y := (float64(m.scroll+row) + 0.5) * g.cellH / g.scale
	for _, l := range m.pg.links {
		if x >= l.X && x <= l.X+l.W && y >= l.Y && y <= l.Y+l.H {
			return m.follow(l.Href)
		}
	}
	return nil
}

func (m *model) follow(href string) tea.Cmd {
	switch {
	case strings.HasPrefix(href, "rexlinear://issue/"):
		return m.goTo(normalizeID(strings.TrimPrefix(href, "rexlinear://issue/")))
	case strings.HasPrefix(href, "rexlinear://action/"):
		return m.action(strings.TrimPrefix(href, "rexlinear://action/"))
	case strings.HasPrefix(href, "https://linear.app/") && strings.Contains(href, "/issue/"):
		if id := normalizeID(href); id != "" {
			return m.goTo(id)
		}
	}
	if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "mailto:") {
		if err := openURL(href, false); err != nil {
			return m.setFlash(errText.Render("✕ " + err.Error()))
		}
	}
	return nil
}

func (m model) pageView() string {
	rows := m.pageRows()
	lines := make([]string, 0, rows+1)
	if m.pg != nil {
		for y := 0; y < rows; y++ {
			g := m.scroll + y
			t := g / tileRows
			if t >= len(m.pg.ids) {
				lines = append(lines, "")
				continue
			}
			lines = append(lines, placeholderRow(m.pg.ids[t], g%tileRows, min(m.pg.geom.cols, m.width)))
		}
	} else {
		msg := m.spin.View() + dim.Render(" Loading "+m.id+"…")
		for y := 0; y < rows; y++ {
			if y == rows/2 {
				lines = append(lines, lipgloss.PlaceHorizontal(m.width, lipgloss.Center, msg))
			} else {
				lines = append(lines, "")
			}
		}
	}
	return strings.Join(append(lines, m.pageFooter()), "\n")
}

// pageFooter is the bottom row: the go-to field, a message, or key hints.
func (m model) pageFooter() string {
	pad := lipgloss.NewStyle().PaddingLeft(2).MaxWidth(m.width)
	if m.prompting {
		return pad.Render(m.input.View())
	}
	if m.flash != "" {
		return pad.Render(m.flash)
	}
	right := ""
	switch {
	case m.loading:
		right = m.spin.View() + dim.Render(" Loading "+m.id+"…")
	case m.pg != nil && m.pg.rows > m.pageRows():
		right = dim.Render(fmt.Sprintf("%d%%", 100*m.scroll/max(1, m.pg.rows-m.pageRows())))
	}
	keys := [][2]string{{"1-9", "open"}, {":", "go to"}, {"o", "open in Linear"}, {"y", "copy ID"}, {"b", "branch"}, {"r", "refresh"}, {"q", "close"}}
	if len(m.history) > 0 {
		keys = append([][2]string{{"⌫", "back"}}, keys...)
	}
	var hs []string
	for _, k := range keys {
		hs = append(hs, keyHint.Render(k[0])+" "+dim.Render(k[1]))
	}
	w := m.width - 4
	for len(hs) > 1 && lipgloss.Width(strings.Join(hs, "  "))+lipgloss.Width(right)+2 > w {
		hs = hs[:len(hs)-1]
	}
	left := strings.Join(hs, "  ")
	gap := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return pad.Render(left + strings.Repeat(" ", gap) + right)
}
