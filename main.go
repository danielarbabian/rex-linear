// rex-linear shows a Linear issue in a terminal pane. It's built for Rex,
// where an action opens it beside the pane that mentioned the issue.
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

const usage = `rex-linear shows a Linear issue in the terminal.

Usage:
  rex-linear ENG-123        Show an issue (an issue link works too)
  rex-linear auth           Save your Linear API key in the Keychain
  rex-linear mine           List your open issues as JSON (for the Rex action)
  rex-linear scan           Read text on stdin, list the issues it mentions as JSON
  rex-linear html ENG-123   Print the issue's page as HTML

Keys:
  j k, space, d u, g G, the wheel   scroll
  1-9                               open a sub-issue or related issue
  p                                 open the parent issue
  :                                 go to another issue    ⌫  back
  o / O                             open in Linear / the browser
  y / Y / b                         copy the ID / link / branch name
  r                                 refresh                q  quit

On macOS, in terminals that show Kitty graphics (Rex, Ghostty, kitty), the
issue is drawn as a page in your terminal's colours. Elsewhere it's text.

Environment:
  LINEAR_API_KEY          used instead of the Keychain
  REX_LINEAR_THEME=linear use Linear's colours instead of the terminal's
  REX_LINEAR_GRAPHICS=0   always show text
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "rex-linear:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	case "auth":
		return runAuth()
	case "mine":
		return runMine(ctx)
	case "scan":
		return runScan(ctx)
	case "html":
		return runHTML(ctx, args[1:])
	}

	id := normalizeID(strings.Join(args, " "))
	if id == "" {
		return fmt.Errorf("%q doesn't look like an issue ID such as ENG-123", strings.Join(args, " "))
	}
	return view(id)
}

func view(id string) error {
	key, err := apiKey()
	colors, kitty := queryTerminal(500 * time.Millisecond)
	dark := lipgloss.HasDarkBackground()
	if colors != nil {
		dark = !colors.Light
	}
	m := newModel(key, id, dark)
	if err != nil && os.Getenv("REX_LINEAR_FIXTURES") == "" {
		m.err, m.loading = err, false
	}
	opts := pageOpts{Colors: colors, Light: !dark}
	if os.Getenv("REX_LINEAR_THEME") == "linear" {
		opts.Colors = nil // Linear's own colours instead of the terminal theme's
	}
	out := &lockedWriter{f: os.Stdout}
	m.gfx = startGraphics(out, opts, kitty)
	m.geom = paneGeometry()
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out))
	m.gfx.listen(p)
	defer m.gfx.close()
	_, err = p.Run()
	return err
}

func runAuth() error {
	fmt.Println("Create a personal API key in Linear: Settings → Security & access → Personal API keys.")
	fmt.Println("https://linear.app/settings/account/security")
	fmt.Print("\nPaste the key: ")
	var key string
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return err
		}
		key = string(b)
	} else {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		key = line
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("no key entered")
	}
	// Start the timeout only now: making the key can take a while.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	name, org, err := fetchViewer(ctx, key)
	if err != nil {
		return err
	}
	if err := saveKey(key); err != nil {
		return err
	}
	fmt.Printf("Saved. Signed in as %s (%s).\n", name, org)
	return nil
}

// runHTML prints an issue's page, for working on its design:
// rex-linear html [--light] [--bg '#rrggbb' --fg '#rrggbb'] ENG-123 > issue.html
func runHTML(ctx context.Context, args []string) error {
	o := pageOpts{}
	var id string
	for i := 0; i < len(args); i++ {
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch args[i] {
		case "--light":
			o.Light = true
		case "--bg", "--fg":
			if o.Colors == nil {
				o.Colors = &termColors{Palette: map[int]string{}}
			}
			if args[i] == "--bg" {
				o.Colors.Background = next()
				o.Colors.Light = luminance(o.Colors.Background) > 0.5
			} else {
				o.Colors.Foreground = next()
			}
		default:
			id = normalizeID(args[i])
		}
	}
	if id == "" {
		return fmt.Errorf("usage: rex-linear html [--light] [--bg COLOR --fg COLOR] ID")
	}
	var iss *Issue
	var err error
	if dir := os.Getenv("REX_LINEAR_FIXTURES"); dir != "" {
		iss, err = fixtureIssue(dir, id)
	} else {
		if o.Key, err = apiKey(); err != nil {
			return err
		}
		if o.Teams, err = teamKeys(ctx, o.Key); err != nil {
			return err
		}
		iss, err = fetchIssue(ctx, o.Key, id)
	}
	if err != nil {
		return err
	}
	fmt.Print(renderPage(iss, issueJumps(iss), o))
	return nil
}
