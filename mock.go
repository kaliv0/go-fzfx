package fzfx

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/mattn/go-runewidth"
)

// TerminalMock is a mocked terminal for testing.
// Most users should use it by calling UseMockedTerminal.
type TerminalMock struct {
	buf      tcell.CellBuffer
	events   chan tcell.Event
	cx, cy   int
	resultMu sync.Mutex
}

var _ terminal = (*TerminalMock)(nil)

// SetSize changes the pseudo-size of the window.
// Overlapping cells are kept. The cursor position is reset.
func (m *TerminalMock) SetSize(w, h int) {
	m.buf.Resize(w, h)
	m.cx, m.cy = -1, -1
}

// Init resizes the buffer to the default 80x25 simulation size.
func (m *TerminalMock) Init() error {
	m.buf.Resize(80, 25)
	m.buf.Fill(' ', tcell.StyleDefault)
	m.cx, m.cy = -1, -1
	return nil
}

// Fini leaves the buffer available for GetResult.
func (m *TerminalMock) Fini() {}

// Clear fills the buffer with spaces.
func (m *TerminalMock) Clear() {
	m.buf.Fill(' ', tcell.StyleDefault)
}

// SetContent writes a cell via CellBuffer.Put.
func (m *TerminalMock) SetContent(x, y int, primary rune, combining []rune, style tcell.Style) {
	s := string(primary)
	if len(combining) > 0 {
		s += string(combining)
	}
	m.buf.Put(x, y, s, style)
}

// Show is a no-op for the in-memory mock.
func (m *TerminalMock) Show() {}

// ShowCursor stores the cursor coordinates for GetResult.
func (m *TerminalMock) ShowCursor(x, y int) {
	m.cx, m.cy = x, y
}

// Size returns the buffer dimensions.
func (m *TerminalMock) Size() (int, int) {
	return m.buf.Size()
}

// EventQ returns the mock event channel.
func (m *TerminalMock) EventQ() chan tcell.Event {
	return m.events
}

// PushEvent sends an event onto EventQ without blocking.
// Drops the event when the channel is full.
func (m *TerminalMock) PushEvent(ev tcell.Event) {
	select {
	case m.events <- ev:
	default:
	}
}

// InjectKey constructs a key event and pushes it onto EventQ without blocking.
func (m *TerminalMock) InjectKey(k tcell.Key, str string, mod tcell.ModMask) {
	m.PushEvent(tcell.NewEventKey(k, str, mod))
}

// SetEventsV2 injects events into the mocked terminal.
// The escape key event must be last.
// Key events are pushed onto EventQ. Resize events only call SetSize.
func (m *TerminalMock) SetEventsV2(events ...tcell.Event) {
	for _, event := range events {
		switch e := event.(type) {
		case *tcell.EventKey:
			m.PushEvent(e)
		case *tcell.EventResize:
			w, h := e.Size()
			m.SetSize(w, h)
		default:
		}
	}
}

// GetResult returns a flushed string that is displayed to the actual terminal.
// It contains all escape sequences such that ANSI escape code.
func (m *TerminalMock) GetResult() string {
	var s strings.Builder

	m.resultMu.Lock()
	defer m.resultMu.Unlock()

	width, height := m.buf.Size()
	if m.cx >= 0 && m.cy >= 0 && m.cx < width && m.cy < height {
		str, _, _ := m.buf.Get(m.cx, m.cy)
		if str == " " || str == "" {
			m.buf.Put(m.cx, m.cy, "\u2588", tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(tcell.ColorDefault))
		} else {
			r, _ := utf8.DecodeRuneInString(str)
			m.buf.Put(m.cx, m.cy, string(r), tcell.StyleDefault.Background(tcell.ColorWhite))
		}
	}

	for h := range height {
		prevFg, prevBg := tcell.ColorDefault, tcell.ColorDefault

		for w := 0; w < width; w++ {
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
			if skip > 1 {
				w += skip - 1
			}
		}
		s.WriteString("\n")
	}
	s.WriteString("\x1b\x5b\x6d") // Reset previous color.

	return s.String()
}

// UseMockedTerminal switches the terminal, which is used from
// this package to a mocked one.
func UseMockedTerminal() *TerminalMock {
	return UseMockedTerminalV2()
}

// UseMockedTerminalV2 switches the terminal, which is used from
// this package to a mocked one.
func UseMockedTerminalV2() *TerminalMock {
	f := newFinder()
	return f.UseMockedTerminalV2()
}

func (f *finder) UseMockedTerminal() *TerminalMock {
	return f.UseMockedTerminalV2()
}

func (f *finder) UseMockedTerminalV2() *TerminalMock {
	m := &TerminalMock{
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
	case fg == 0: // Ignore.
	case fg == tcell.ColorDefault:
		params = append(params, "39")
	case fg&tcell.ColorIsRGB != 0 || fg > tcell.Color255:
		r, g, b := fg.RGB()
		params = append(params, "38", "2", fmt.Sprint(r), fmt.Sprint(g), fmt.Sprint(b))
	default:
		// Cast to int - Color.String is not a palette index.
		params = append(params, "38", "5", fmt.Sprint(int(fg-tcell.ColorValid)))
	}

	switch {
	case bg == 0: // Ignore.
	case bg == tcell.ColorDefault:
		params = append(params, "49")
	case bg&tcell.ColorIsRGB != 0 || bg > tcell.Color255:
		r, g, b := bg.RGB()
		params = append(params, "48", "2", fmt.Sprint(r), fmt.Sprint(g), fmt.Sprint(b))
	default:
		params = append(params, "48", "5", fmt.Sprint(int(bg-tcell.ColorValid)))
	}

	return fmt.Sprintf("\x1b[%sm", strings.Join(params, ";"))
}
