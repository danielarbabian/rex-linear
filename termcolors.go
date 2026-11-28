package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// termColors are the colours of the terminal's theme, as the terminal reports
// them. The page uses them so it looks like part of the pane, under whatever
// theme is in use.
type termColors struct {
	Background string         // #rrggbb
	Foreground string         // #rrggbb
	Palette    map[int]string // ANSI colours 0–15
	Light      bool
}

var oscColor = regexp.MustCompile(`\x1b\](10|11|4;(\d+));rgb:([0-9a-fA-F]+)/([0-9a-fA-F]+)/([0-9a-fA-F]+)`)
var schemeReport = regexp.MustCompile(`\x1b\[\?997;([12])n`)

var kittyReply = regexp.MustCompile(`\x1b_Gi=31;OK`)

// queryTerminal asks the terminal, with standard queries, for its colours
// (OSC 10 and 11 for foreground and background, OSC 4 for the palette, and
// the colour scheme report, CSI ? 996 n) and whether it shows Kitty graphics.
// Colours are nil if the terminal doesn't report them within the timeout.
// It must run before the UI starts reading the keyboard.
func queryTerminal(timeout time.Duration) (colors *termColors, kitty bool) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, false
	}
	defer tty.Close()
	fd := int(tty.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return nil, false
	}
	defer term.Restore(fd, old)

	var q strings.Builder
	q.WriteString("\x1b]10;?\x1b\\\x1b]11;?\x1b\\")
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&q, "\x1b]4;%d;?\x1b\\", i)
	}
	// A one-pixel Kitty graphics query: only terminals that show images answer.
	q.WriteString("\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\")
	// Device attributes last: every terminal answers it, so its reply means
	// the other replies, if any, have all arrived.
	q.WriteString("\x1b[?996n\x1b[c")
	if _, err := tty.WriteString(q.String()); err != nil {
		return nil, false
	}

	var buf []byte
	deadline := time.Now().Add(timeout)
	chunk := make([]byte, 1024)
	for time.Now().Before(deadline) {
		ms := int(time.Until(deadline).Milliseconds()) + 1
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, ms)
		if err != nil || n == 0 {
			break
		}
		r, err := tty.Read(chunk)
		if err != nil || r == 0 {
			break
		}
		buf = append(buf, chunk[:r]...)
		if regexp.MustCompile(`\x1b\[\?[0-9;]*c`).Match(buf) {
			break
		}
	}

	kitty = kittyReply.Match(buf)
	c := &termColors{Palette: map[int]string{}}
	for _, m := range oscColor.FindAllStringSubmatch(string(buf), -1) {
		hex := "#" + channel(m[3]) + channel(m[4]) + channel(m[5])
		switch {
		case m[1] == "10":
			c.Foreground = hex
		case m[1] == "11":
			c.Background = hex
		default:
			i, _ := strconv.Atoi(m[2])
			c.Palette[i] = hex
		}
	}
	if c.Background == "" {
		return nil, kitty
	}
	if m := schemeReport.FindStringSubmatch(string(buf)); m != nil {
		c.Light = m[1] == "2"
	} else {
		c.Light = luminance(c.Background) > 0.5
	}
	return c, kitty
}

// channel turns an X11 colour channel of 1–4 hex digits into two.
func channel(s string) string {
	v, _ := strconv.ParseUint(s, 16, 32)
	max := uint64(1)<<(4*len(s)) - 1
	return fmt.Sprintf("%02x", v*255/max)
}

func luminance(hex string) float64 {
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		return 0
	}
	r, g, b := float64(v>>16&0xff), float64(v>>8&0xff), float64(v&0xff)
	return (0.2126*r + 0.7152*g + 0.0722*b) / 255
}
