package fzfx

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/mattn/go-runewidth"
)

// terminalMock is an in-memory terminal for package tests. Not part of the public API.
type terminalMock struct {
	buf      tcell.CellBuffer
	events   chan tcell.Event
	cx, cy   int
	resultMu sync.Mutex
}

var _ terminal = (*terminalMock)(nil)

func (m *terminalMock) setSize(w, h int) {
	m.buf.Resize(w, h)
	m.cx, m.cy = -1, -1
}

func (m *terminalMock) Init() error {
	m.buf.Resize(80, 25)
	m.buf.Fill(' ', tcell.StyleDefault)
	m.cx, m.cy = -1, -1
	return nil
}

func (m *terminalMock) Fini() {}

func (m *terminalMock) EnablePaste() {}

func (m *terminalMock) Clear() {
	m.buf.Fill(' ', tcell.StyleDefault)
}

func (m *terminalMock) Put(x, y int, str string, style tcell.Style) (string, int) {
	return m.buf.Put(x, y, str, style)
}

func (m *terminalMock) Show() {}

func (m *terminalMock) ShowCursor(x, y int) {
	m.cx, m.cy = x, y
}

func (m *terminalMock) Size() (int, int) {
	return m.buf.Size()
}

func (m *terminalMock) EventQ() chan tcell.Event {
	return m.events
}

func (m *terminalMock) pushEvent(ev tcell.Event) {
	select {
	case m.events <- ev:
	default:
	}
}

func (m *terminalMock) injectKey(k tcell.Key, str string, mod tcell.ModMask) {
	m.pushEvent(tcell.NewEventKey(k, str, mod))
}

// setEvents injects events into the mocked terminal.
// The escape key event must be last.
// Key events are pushed onto EventQ. Resize events only call setSize.
func (m *terminalMock) setEvents(events ...tcell.Event) {
	for _, event := range events {
		switch e := event.(type) {
		case *tcell.EventKey:
			m.pushEvent(e)
		case *tcell.EventResize:
			w, h := e.Size()
			m.setSize(w, h)
		default:
		}
	}
}

// getResult returns a flushed ANSI snapshot of the mock buffer for golden tests.
func (m *terminalMock) getResult() string {
	var s strings.Builder

	m.resultMu.Lock()
	defer m.resultMu.Unlock()

	width, height := m.buf.Size()
	if m.cx >= 0 && m.cy >= 0 && m.cx < width && m.cy < height {
		str, _, _ := m.buf.Get(m.cx, m.cy)
		if str == " " || str == "" {
			m.buf.Put(m.cx, m.cy, "\u2588", tcell.StyleDefault.Foreground(color.White).Background(color.Default))
		} else {
			r, _ := utf8.DecodeRuneInString(str)
			m.buf.Put(m.cx, m.cy, string(r), tcell.StyleDefault.Background(color.White))
		}
	}

	for h := range height {
		prevFg, prevBg := color.Default, color.Default

		// Three-clause loop - wide cells advance w by their cell width, which a range over int cannot skip.
		for w := 0; w < width; {
			str, style, cellWidth := m.buf.Get(w, h)
			fg := style.GetForeground()
			bg := style.GetBackground()
			if fg != prevFg || bg != prevBg {
				prevFg, prevBg = fg, bg

				s.WriteString("\x1b\x5b\x6d") // Reset previous color.
				s.WriteString(parseStyle(style))
			}

			s.WriteString(str)

			skip := cellWidth
			if r, _ := utf8.DecodeRuneInString(str); r != utf8.RuneError {
				if rw := runewidth.RuneWidth(r); rw > skip {
					skip = rw
				}
			}
			if skip < 1 {
				skip = 1
			}
			w += skip
		}
		s.WriteString("\n")
	}
	s.WriteString("\x1b\x5b\x6d") // Reset previous color.

	return s.String()
}

func (f *finder) useMockedTerminal() *terminalMock {
	m := &terminalMock{
		events: make(chan tcell.Event, 64),
		cx:     -1,
		cy:     -1,
	}
	if err := m.Init(); err != nil {
		panic(err)
	}
	f.term = m
	f.syncUI = true
	return m
}

// parseStyle converts a Style into an ANSI SGR sequence for snapshots.
func parseStyle(style tcell.Style) string {
	var params []string
	if style.HasBold() {
		params = append(params, "1")
	}
	if style.HasBlink() {
		params = append(params, "5")
	}
	if style.HasReverse() {
		params = append(params, "7")
	}
	if style.HasUnderline() {
		params = append(params, "4")
	}
	if style.HasDim() {
		params = append(params, "2")
	}
	if style.HasItalic() {
		params = append(params, "3")
	}
	if style.HasStrikeThrough() {
		params = append(params, "9")
	}

	fg := style.GetForeground()
	bg := style.GetBackground()

	switch {
	case fg == color.Default: // Ignore.
	case fg.IsRGB() || fg > color.XTerm255:
		r, g, b := fg.RGB()
		params = append(params, "38", "2", fmt.Sprint(r), fmt.Sprint(g), fmt.Sprint(b))
	default:
		// Cast to int - Color.String is not a palette index.
		params = append(params, "38", "5", fmt.Sprint(int(fg-color.IsValid)))
	}

	switch {
	case bg == color.Default: // Ignore.
	case bg.IsRGB() || bg > color.XTerm255:
		r, g, b := bg.RGB()
		params = append(params, "48", "2", fmt.Sprint(r), fmt.Sprint(g), fmt.Sprint(b))
	default:
		params = append(params, "48", "5", fmt.Sprint(int(bg-color.IsValid)))
	}

	return fmt.Sprintf("\x1b[%sm", strings.Join(params, ";"))
}
