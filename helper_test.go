package fuzzyfinder

import (
	"context"
	"testing"

	"github.com/gdamore/tcell/v2"
	runewidth "github.com/mattn/go-runewidth"
)

func New() *finder {
	return &finder{}
}

func NewWithMockedTerminal() (*finder, *TerminalMock) {
	eventsChan := make(chan tcell.Event, 64)

	f := New()
	f.termEventsChan = eventsChan

	m := f.UseMockedTerminalV2()
	go m.ChannelEvents(eventsChan, nil)

	w, h := 60, 10 // A normally value.
	m.SetSize(w, h)
	return f, m
}

func TestPreviewSplitX(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		width   int
		percent int
		want    int
	}{
		{name: "default 50 equals width/2", width: 60, percent: 50, want: 30},
		{name: "50 odd width", width: 61, percent: 50, want: 30},
		{name: "percent 0 clamps to 1", width: 60, percent: 0, want: 56},
		{name: "percent 100 clamps to 99", width: 60, percent: 100, want: 2},
		{name: "percent negative clamps to 1", width: 60, percent: -10, want: 56},
		{name: "30 percent", width: 60, percent: 30, want: 42},
		{name: "70 percent", width: 60, percent: 70, want: 18},
		{name: "narrow width below mins", width: 5, percent: 50, want: 2},
		{name: "narrow width percent 99", width: 5, percent: 99, want: 1},
		{name: "narrow width percent 1", width: 5, percent: 1, want: 4},
		{name: "width 10 percent 99 clamps list", width: 10, percent: 99, want: 2},
		{name: "width 10 percent 1 clamps preview", width: 10, percent: 1, want: 6},
		{name: "width 6 boundary", width: 6, percent: 50, want: 2},
		{name: "width 1", width: 1, percent: 50, want: 1},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := previewSplitX(c.width, c.percent)
			if got != c.want {
				t.Fatalf("previewSplitX(%d, %d) = %d, want %d", c.width, c.percent, got, c.want)
			}
			if c.width > 1 && (got < 1 || got > c.width-1) {
				t.Fatalf("splitX %d out of bounds for width %d", got, c.width)
			}
		})
	}
}

func TestNewScreenLayout(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		height     int
		hasHeader  bool
		pos        promptPosition
		promptY    int
		headerY    int
		countY     int
		itemBaseY  int
		itemDir    int
		maxCursorY int
		pageScroll int
		promptTop  bool
		item0Y     int
		item1Y     int
	}{
		{
			name:   "bottom no header h10",
			height: 10, hasHeader: false, pos: PromptPositionBottom,
			promptY: 9, headerY: -1, countY: 8, itemBaseY: 7, itemDir: -1,
			maxCursorY: 7, pageScroll: 7, promptTop: false,
			item0Y: 7, item1Y: 6,
		},
		{
			name:   "bottom header h10",
			height: 10, hasHeader: true, pos: PromptPositionBottom,
			promptY: 9, headerY: 8, countY: 7, itemBaseY: 6, itemDir: -1,
			maxCursorY: 6, pageScroll: 6, promptTop: false,
			item0Y: 6, item1Y: 5,
		},
		{
			name:   "top no header h10",
			height: 10, hasHeader: false, pos: PromptPositionTop,
			promptY: 0, headerY: -1, countY: 9, itemBaseY: 1, itemDir: 1,
			maxCursorY: 7, pageScroll: 7, promptTop: true,
			item0Y: 1, item1Y: 2,
		},
		{
			name:   "top header h10",
			height: 10, hasHeader: true, pos: PromptPositionTop,
			promptY: 0, headerY: 1, countY: 9, itemBaseY: 2, itemDir: 1,
			maxCursorY: 6, pageScroll: 6, promptTop: true,
			item0Y: 2, item1Y: 3,
		},
		{
			name:   "bottom no header h2",
			height: 2, hasHeader: false, pos: PromptPositionBottom,
			promptY: 1, headerY: -1, countY: 0, itemBaseY: -1, itemDir: -1,
			maxCursorY: -1, pageScroll: 0, promptTop: false,
			item0Y: -1, item1Y: -2,
		},
		{
			name:   "top header h3",
			height: 3, hasHeader: true, pos: PromptPositionTop,
			promptY: 0, headerY: 1, countY: 2, itemBaseY: 2, itemDir: 1,
			maxCursorY: -1, pageScroll: 0, promptTop: true,
			item0Y: 2, item1Y: 3,
		},
		{
			name:   "zero-value position is bottom",
			height: 10, hasHeader: false, pos: 0,
			promptY: 9, headerY: -1, countY: 8, itemBaseY: 7, itemDir: -1,
			maxCursorY: 7, pageScroll: 7, promptTop: false,
			item0Y: 7, item1Y: 6,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := newScreenLayout(c.height, c.hasHeader, c.pos)
			if got.promptY != c.promptY || got.headerY != c.headerY || got.countY != c.countY {
				t.Fatalf("chrome rows prompt=%d header=%d count=%d, want %d %d %d",
					got.promptY, got.headerY, got.countY, c.promptY, c.headerY, c.countY)
			}
			if got.itemBaseY != c.itemBaseY || got.itemDir != c.itemDir {
				t.Fatalf("itemBaseY=%d itemDir=%d, want %d %d", got.itemBaseY, got.itemDir, c.itemBaseY, c.itemDir)
			}
			if got.maxCursorY != c.maxCursorY || got.pageScrollBy != c.pageScroll {
				t.Fatalf("maxCursorY=%d pageScrollBy=%d, want %d %d",
					got.maxCursorY, got.pageScrollBy, c.maxCursorY, c.pageScroll)
			}
			if got.promptTop != c.promptTop {
				t.Fatalf("promptTop=%v, want %v", got.promptTop, c.promptTop)
			}
			if got.itemY(0) != c.item0Y || got.itemY(1) != c.item1Y {
				t.Fatalf("itemY 0=%d 1=%d, want %d %d", got.itemY(0), got.itemY(1), c.item0Y, c.item1Y)
			}
		})
	}
}

func TestTruncateRunesToWidth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		input    string
		maxWidth int
		want     string
	}{
		{name: "negative clears", input: "abc", maxWidth: -1, want: ""},
		{name: "ascii fills budget", input: "abcdefg", maxWidth: 5, want: "abcde"},
		{name: "ascii already fits", input: "abc", maxWidth: 5, want: "abc"},
		{name: "cjk drops last wide rune", input: "あああ", maxWidth: 5, want: "ああ"},
		{name: "cjk exact width", input: "ああ", maxWidth: 4, want: "ああ"},
		{name: "emoji near budget", input: "😀😀", maxWidth: 3, want: "😀"},
		{name: "mixed old slice over-keeps", input: "abあc", maxWidth: 3, want: "ab"},
		{name: "zero budget", input: "あ", maxWidth: 0, want: ""},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := truncateRunesToWidth([]rune(c.input), c.maxWidth)
			if c.maxWidth < 0 {
				if got != nil {
					t.Fatalf("truncateRunesToWidth(%q, %d) = %q, want nil", c.input, c.maxWidth, string(got))
				}
				return
			}
			if string(got) != c.want {
				t.Fatalf("truncateRunesToWidth(%q, %d) = %q, want %q", c.input, c.maxWidth, string(got), c.want)
			}
			if runewidth.StringWidth(string(got)) > c.maxWidth {
				t.Fatalf("StringWidth(%q) = %d > maxWidth %d", string(got), runewidth.StringWidth(string(got)), c.maxWidth)
			}
		})
	}
}

func TestInputFitsRune(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		input    string
		r        rune
		maxWidth int
		want     bool
	}{
		{name: "ascii fills same budget", input: "abcdef", r: 'g', maxWidth: 7, want: true},
		{name: "ascii reject past budget", input: "abcdefg", r: 'h', maxWidth: 7, want: false},
		{name: "cjk near budget reject", input: "ああ", r: 'あ', maxWidth: 5, want: false},
		{name: "cjk near budget accept", input: "あ", r: 'あ', maxWidth: 5, want: true},
		{name: "emoji near budget reject", input: "😀", r: '😀', maxWidth: 3, want: false},
		{name: "emoji exact fit", input: "😀", r: '😀', maxWidth: 4, want: true},
		{name: "mid insert uses whole width", input: "aあb", r: 'あ', maxWidth: 5, want: false},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := inputFitsRune([]rune(c.input), c.r, c.maxWidth)
			if got != c.want {
				t.Fatalf("inputFitsRune(%q, %q, %d) = %v, want %v", c.input, string(c.r), c.maxWidth, got, c.want)
			}
		})
	}
}

func TestReadKey_inputLineWidth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		termWidth   int
		resizeFrom  int
		input       string
		x           int
		keyRune     rune
		resizeTo    int
		wantInput   string
		wantX       int
		wantCursorX int
	}{
		{
			name:        "cjk insert rejected near budget",
			termWidth:   8,
			input:       "ああ",
			x:           2,
			keyRune:     'あ',
			wantInput:   "ああ",
			wantX:       2,
			wantCursorX: 4,
		},
		{
			name:        "emoji insert rejected near budget",
			termWidth:   6,
			input:       "😀",
			x:           1,
			keyRune:     '😀',
			wantInput:   "😀",
			wantX:       1,
			wantCursorX: 2,
		},
		{
			name:        "ascii fills cell budget",
			termWidth:   10,
			input:       "abcdef",
			x:           6,
			keyRune:     'g',
			wantInput:   "abcdefg",
			wantX:       7,
			wantCursorX: 7,
		},
		{
			name:        "ascii reject past cell budget",
			termWidth:   10,
			input:       "abcdefg",
			x:           7,
			keyRune:     'h',
			wantInput:   "abcdefg",
			wantX:       7,
			wantCursorX: 7,
		},
		{
			name:        "resize prefix clamp cjk over-keep",
			resizeFrom:  60,
			resizeTo:    8,
			input:       "あああ",
			x:           3,
			wantInput:   "ああ",
			wantX:       2,
			wantCursorX: 4,
		},
		{
			name:        "resize prefix clamp emoji over-keep",
			resizeFrom:  60,
			resizeTo:    6,
			input:       "😀😀",
			x:           2,
			wantInput:   "😀",
			wantX:       1,
			wantCursorX: 2,
		},
		{
			name:        "resize prefix clamp mixed over-keep",
			resizeFrom:  60,
			resizeTo:    6,
			input:       "abあc",
			x:           4,
			wantInput:   "ab",
			wantX:       2,
			wantCursorX: 2,
		},
		{
			name:        "resize negative budget clears",
			resizeFrom:  60,
			resizeTo:    2,
			input:       "abc",
			x:           3,
			wantInput:   "",
			wantX:       0,
			wantCursorX: 0,
		},
		{
			name:        "mid insert reject keeps prior cursor",
			termWidth:   8,
			input:       "aあb",
			x:           1,
			keyRune:     'あ',
			wantInput:   "aあb",
			wantX:       1,
			wantCursorX: 1,
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			f, term := NewWithMockedTerminal()
			if err := f.initFinder([]string{"item"}, allMatchedFor([]string{"item"}), defaultOption); err != nil {
				t.Fatalf("initFinder: %v", err)
			}

			if c.resizeFrom > 0 {
				term.SetSize(c.resizeFrom, 10)
			} else {
				term.SetSize(c.termWidth, 10)
			}

			f.stateMu.Lock()
			f.state.input = []rune(c.input)
			f.state.x = c.x
			f.state.cursorX = runewidth.StringWidth(string([]rune(c.input)[:c.x]))
			f.stateMu.Unlock()

			switch {
			case c.keyRune != 0:
				term.SetEventsV2(tcell.NewEventKey(tcell.KeyRune, c.keyRune, tcell.ModNone))
			case c.resizeTo > 0:
				term.SetSize(c.resizeTo, 10)
				if err := term.PostEvent(tcell.NewEventResize(c.resizeTo, 10)); err != nil {
					t.Fatalf("PostEvent: %v", err)
				}
			default:
				t.Fatal("case needs keyRune or resizeTo")
			}

			if err := f.readKey(context.Background()); err != nil {
				t.Fatalf("readKey: %v", err)
			}

			f.stateMu.RLock()
			gotInput := string(f.state.input)
			gotRunes := append([]rune(nil), f.state.input...)
			gotX := f.state.x
			gotCursorX := f.state.cursorX
			f.stateMu.RUnlock()

			if gotInput != c.wantInput {
				t.Fatalf("input = %q, want %q", gotInput, c.wantInput)
			}
			if gotX != c.wantX {
				t.Fatalf("x = %d, want %d", gotX, c.wantX)
			}
			if gotCursorX != c.wantCursorX {
				t.Fatalf("cursorX = %d, want %d", gotCursorX, c.wantCursorX)
			}
			if gotX < 0 || gotX > len(gotRunes) {
				t.Fatalf("x = %d out of range for input %q", gotX, gotInput)
			}
			wantCursorX := runewidth.StringWidth(string(gotRunes[:gotX]))
			if gotCursorX != wantCursorX {
				t.Fatalf("cursorX = %d, want prefix StringWidth %d", gotCursorX, wantCursorX)
			}
		})
	}
}
