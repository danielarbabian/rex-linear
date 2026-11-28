package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"
)

// The issue page is drawn inside the pane with the Kitty graphics protocol.
// rex-linear-render draws it with WebKit and cuts it into strips, each a
// whole number of terminal rows tall. Each strip is uploaded once and shown
// with Unicode placeholders: characters the terminal draws as pieces of the
// image. Scrolling then only changes which rows of placeholders are printed,
// and the page moves, resizes and reaches remote clients like any text.

// tileRows is how many terminal rows each strip covers.
const tileRows = 32

// lockedWriter lets image commands share the terminal with the UI's own
// output without the two interleaving. It passes the rest of the terminal
// file through, so the UI still sees a terminal: its size and colours.
type lockedWriter struct {
	mu sync.Mutex
	f  *os.File
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Write(p)
}

func (l *lockedWriter) Read(p []byte) (int, error) { return l.f.Read(p) }
func (l *lockedWriter) Close() error               { return nil }
func (l *lockedWriter) Fd() uintptr                { return l.f.Fd() }

// geometry is the pane's size in cells and the size of one cell in pixels.
type geometry struct {
	cols, rows   int
	cellW, cellH float64
	scale        float64 // device pixels per CSS pixel
}

func paneGeometry() geometry {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 || ws.Ypixel == 0 {
		return geometry{}
	}
	g := geometry{cols: int(ws.Col), rows: int(ws.Row),
		cellW: float64(ws.Xpixel) / float64(ws.Col), cellH: float64(ws.Ypixel) / float64(ws.Row)}
	// Cells this tall are on a high-density display; draw the page at 2x so
	// its text is as sharp as the terminal's.
	g.scale = 1
	if g.cellH >= 22 {
		g.scale = 2
	}
	return g
}

func (g geometry) ok() bool { return g.cols > 0 && g.cellW > 0 && g.cellH > 0 }

type pageLink struct {
	Href string  `json:"href"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

type renderedMsg struct {
	ID    int        `json:"id"`
	Tiles []string   `json:"tiles"`
	Rows  int        `json:"rows"`
	Links []pageLink `json:"links"`
	Error string     `json:"error"`
}

// page is a rendered issue page that has been uploaded to the terminal.
type page struct {
	issue  string // identifier
	ids    []uint32
	rows   int
	links  []pageLink
	geom   geometry
	render int
}

type graphics struct {
	out     *lockedWriter
	cmd     *exec.Cmd
	in      io.WriteCloser
	stdout  io.ReadCloser
	dir     string
	live    map[uint32]bool // images in the terminal
	opts    pageOpts
	nextJob int
	nextImg uint32
}

// startGraphics starts the page renderer when the terminal supports Kitty
// graphics and the renderer is installed beside this binary.
func startGraphics(out *lockedWriter, opts pageOpts, kitty bool) *graphics {
	if !kitty || runtime.GOOS != "darwin" || os.Getenv("REX_LINEAR_GRAPHICS") == "0" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	exe, _ = filepath.EvalSymlinks(exe)
	bin := filepath.Join(filepath.Dir(exe), "rex-linear-render")
	if _, err := os.Stat(bin); err != nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "rex-linear-")
	if err != nil {
		return nil
	}
	g := &graphics{out: out, dir: dir, opts: opts, nextImg: 1, live: map[uint32]bool{}}
	g.cmd = exec.Command(bin)
	g.in, err = g.cmd.StdinPipe()
	if err == nil {
		g.stdout, err = g.cmd.StdoutPipe()
	}
	if err != nil || g.cmd.Start() != nil {
		os.RemoveAll(dir)
		return nil
	}
	return g
}

// listen passes each page the renderer finishes to the program.
func (g *graphics) listen(p *tea.Program) {
	if g == nil {
		return
	}
	go func() {
		sc := bufio.NewScanner(g.stdout)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			var m renderedMsg
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				p.Send(m)
			}
		}
	}()
}

// render asks for a page to be drawn and returns the job's ID.
func (g *graphics) render(html string, geom geometry) int {
	g.nextJob++
	job := map[string]any{"id": g.nextJob, "html": html, "cols": geom.cols, "cellW": geom.cellW,
		"cellH": geom.cellH, "scale": geom.scale, "tileRows": tileRows, "dir": g.dir}
	b, _ := json.Marshal(job)
	g.in.Write(append(b, '\n'))
	return g.nextJob
}

// upload sends the strips to the terminal as images, each with a virtual
// placement the placeholders refer to, and returns their IDs.
func (g *graphics) upload(tiles []string, cols int) []uint32 {
	var b strings.Builder
	ids := make([]uint32, len(tiles))
	for i, path := range tiles {
		id := g.nextImg
		g.nextImg++
		if g.nextImg >= 1<<24 {
			g.nextImg = 1
		}
		ids[i] = id
		g.live[id] = true
		// t=f: the terminal reads the file itself (Rex sends it on to remote
		// clients), so only the path goes through the terminal.
		fmt.Fprintf(&b, "\x1b_Ga=t,t=f,f=100,i=%d,q=2;%s\x1b\\", id, base64.StdEncoding.EncodeToString([]byte(path)))
		fmt.Fprintf(&b, "\x1b_Ga=p,U=1,i=%d,c=%d,r=%d,q=2\x1b\\", id, cols, tileRows)
	}
	g.out.Write([]byte(b.String()))
	return ids
}

// remove deletes images from the terminal and their files.
func (g *graphics) remove(p *page) {
	if p == nil {
		return
	}
	var b strings.Builder
	for _, id := range p.ids {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
		delete(g.live, id)
	}
	g.out.Write([]byte(b.String()))
	files, _ := filepath.Glob(filepath.Join(g.dir, fmt.Sprintf("%d-*.png", p.render)))
	for _, f := range files {
		os.Remove(f)
	}
}

// close removes every image this program put in the terminal and stops the
// renderer.
func (g *graphics) close() {
	if g == nil {
		return
	}
	var b strings.Builder
	for id := range g.live {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	g.out.Write([]byte(b.String()))
	g.in.Close()
	if g.cmd.Process != nil {
		g.cmd.Process.Kill()
		g.cmd.Wait()
	}
	os.RemoveAll(g.dir)
}

// placeholderRow is one terminal row of a page: placeholder characters whose
// colour names the image and whose marks name the row and first column.
func placeholderRow(id uint32, row, cols int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
	b.WriteRune(placeholder)
	b.WriteRune(diacritics[row])
	b.WriteRune(diacritics[0])
	for i := 1; i < cols; i++ {
		b.WriteRune(placeholder) // the column follows from the cell before
	}
	b.WriteString("\x1b[39m")
	return b.String()
}

const placeholder = '\U0010EEEE'

// diacritics are the marks that number rows and columns, from the Kitty
// graphics protocol's rowcolumn-diacritics.txt. Only the first tileRows are
// needed.
var diacritics = []rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
}
