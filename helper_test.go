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

func TestPreviewFrameY(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		height   int
		maxLines int
		pos      promptPosition
		wantY0   int
		wantY1   int
	}{
		{name: "n 0 full height bottom", height: 10, maxLines: 0, pos: PromptPositionBottom, wantY0: 0, wantY1: 9},
		{name: "n negative full height top", height: 10, maxLines: -1, pos: PromptPositionTop, wantY0: 0, wantY1: 9},
		{name: "bottom n 3", height: 10, maxLines: 3, pos: PromptPositionBottom, wantY0: 5, wantY1: 9},
		{name: "top n 3", height: 10, maxLines: 3, pos: PromptPositionTop, wantY0: 0, wantY1: 4},
		{name: "bottom clamp n+2 > H", height: 10, maxLines: 20, pos: PromptPositionBottom, wantY0: 0, wantY1: 9},
		{name: "top clamp n+2 > H", height: 10, maxLines: 20, pos: PromptPositionTop, wantY0: 0, wantY1: 9},
		{name: "bottom n equals H-2", height: 10, maxLines: 8, pos: PromptPositionBottom, wantY0: 0, wantY1: 9},
		{name: "bottom n 1", height: 10, maxLines: 1, pos: PromptPositionBottom, wantY0: 7, wantY1: 9},
		{name: "top n 1", height: 10, maxLines: 1, pos: PromptPositionTop, wantY0: 0, wantY1: 2},
		{name: "small H 2 n 5 degenerate full", height: 2, maxLines: 5, pos: PromptPositionBottom, wantY0: 0, wantY1: 1},
		{name: "small H 2 n 1", height: 2, maxLines: 1, pos: PromptPositionTop, wantY0: 0, wantY1: 1},
		{name: "H 1 n 3 full span", height: 1, maxLines: 3, pos: PromptPositionBottom, wantY0: 0, wantY1: 0},
		{name: "H 0 n 1 full span", height: 0, maxLines: 1, pos: PromptPositionTop, wantY0: 0, wantY1: -1},
		{name: "zero-value position is bottom", height: 10, maxLines: 3, pos: 0, wantY0: 5, wantY1: 9},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			gotY0, gotY1 := previewFrameY(c.height, c.maxLines, c.pos)
			if gotY0 != c.wantY0 || gotY1 != c.wantY1 {
				t.Fatalf("previewFrameY(%d, %d, %v) = %d %d, want %d %d",
					c.height, c.maxLines, c.pos, gotY0, gotY1, c.wantY0, c.wantY1)
			}
		})
	}
}

func TestNewScreenLayout(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		height       int
		hasHeader    bool
		pos          promptPosition
		bordered     bool
		promptY      int
		headerY      int
		countY       int
		itemBaseY    int
		itemDir      int
		maxCursorY   int
		pageScroll   int
		promptTop    bool
		item0Y       int
		item1Y       int
		promptBoxOK  bool
		promptBoxY0  int
		promptBoxY1  int
		listBoxOK    bool
		listBoxY0    int
		listBoxY1    int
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
		{
			name:   "bordered bottom no header h10",
			height: 10, hasHeader: false, pos: PromptPositionBottom, bordered: true,
			promptY: 8, headerY: -1, countY: -1, itemBaseY: 5, itemDir: -1,
			maxCursorY: 4, pageScroll: 4, promptTop: false,
			item0Y: 5, item1Y: 4,
			promptBoxOK: true, promptBoxY0: 7, promptBoxY1: 9,
			listBoxOK: true, listBoxY0: 0, listBoxY1: 6,
		},
		{
			name:   "bordered bottom header h10",
			height: 10, hasHeader: true, pos: PromptPositionBottom, bordered: true,
			promptY: 8, headerY: 6, countY: -1, itemBaseY: 4, itemDir: -1,
			maxCursorY: 3, pageScroll: 3, promptTop: false,
			item0Y: 4, item1Y: 3,
			promptBoxOK: true, promptBoxY0: 7, promptBoxY1: 9,
			listBoxOK: true, listBoxY0: 0, listBoxY1: 5,
		},
		{
			name:   "bordered top no header h10",
			height: 10, hasHeader: false, pos: PromptPositionTop, bordered: true,
			promptY: 1, headerY: -1, countY: -1, itemBaseY: 4, itemDir: 1,
			maxCursorY: 4, pageScroll: 4, promptTop: true,
			item0Y: 4, item1Y: 5,
			promptBoxOK: true, promptBoxY0: 0, promptBoxY1: 2,
			listBoxOK: true, listBoxY0: 3, listBoxY1: 9,
		},
		{
			name:   "bordered top header h10",
			height: 10, hasHeader: true, pos: PromptPositionTop, bordered: true,
			promptY: 1, headerY: 3, countY: -1, itemBaseY: 5, itemDir: 1,
			maxCursorY: 3, pageScroll: 3, promptTop: true,
			item0Y: 5, item1Y: 6,
			promptBoxOK: true, promptBoxY0: 0, promptBoxY1: 2,
			listBoxOK: true, listBoxY0: 4, listBoxY1: 9,
		},
		{
			name:   "bordered bottom clamp h5",
			height: 5, hasHeader: false, pos: PromptPositionBottom, bordered: true,
			promptY: 3, headerY: -1, countY: -1, itemBaseY: 0, itemDir: -1,
			maxCursorY: -1, pageScroll: 0, promptTop: false,
			item0Y: 0, item1Y: -1,
			promptBoxOK: true, promptBoxY0: 2, promptBoxY1: 4,
			listBoxOK: false,
		},
		{
			name:   "bordered bottom tiny h2",
			height: 2, hasHeader: false, pos: PromptPositionBottom, bordered: true,
			promptY: 1, headerY: -1, countY: 0, itemBaseY: -1, itemDir: -1,
			maxCursorY: -1, pageScroll: 0, promptTop: false,
			item0Y: -1, item1Y: -2,
			promptBoxOK: false, listBoxOK: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := newScreenLayout(c.height, c.hasHeader, c.pos, c.bordered)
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
			if got.bordered != c.bordered {
				t.Fatalf("bordered=%v, want %v", got.bordered, c.bordered)
			}
			if got.itemY(0) != c.item0Y || got.itemY(1) != c.item1Y {
				t.Fatalf("itemY 0=%d 1=%d, want %d %d", got.itemY(0), got.itemY(1), c.item0Y, c.item1Y)
			}
			py0, py1, pok := got.promptBoxY(c.height)
			if pok != c.promptBoxOK || (pok && (py0 != c.promptBoxY0 || py1 != c.promptBoxY1)) {
				t.Fatalf("promptBoxY ok=%v %d-%d, want ok=%v %d-%d",
					pok, py0, py1, c.promptBoxOK, c.promptBoxY0, c.promptBoxY1)
			}
			ly0, ly1, lok := got.listBoxY(c.height)
			if lok != c.listBoxOK || (lok && (ly0 != c.listBoxY0 || ly1 != c.listBoxY1)) {
				t.Fatalf("listBoxY ok=%v %d-%d, want ok=%v %d-%d",
					lok, ly0, ly1, c.listBoxOK, c.listBoxY0, c.listBoxY1)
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

func TestCountBoxX(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		width   int
		wantOK  bool
		wantX0  int
		wantX1  int
		wantPX0 int
		wantPX1 int
	}{
		{name: "wide", width: 60, wantOK: true, wantX0: 0, wantX1: 14, wantPX0: 16, wantPX1: 59},
		{name: "exact min", width: countBoxCols + countBoxGap + 3, wantOK: true, wantX0: 0, wantX1: countBoxCols - 1, wantPX0: countBoxCols + countBoxGap, wantPX1: countBoxCols + countBoxGap + 2},
		{name: "too narrow", width: countBoxCols + countBoxGap + 2, wantOK: false, wantPX0: 0, wantPX1: countBoxCols + countBoxGap + 1},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x0, x1, ok := countBoxX(c.width)
			if ok != c.wantOK {
				t.Fatalf("countBoxX ok=%v, want %v", ok, c.wantOK)
			}
			if ok && (x0 != c.wantX0 || x1 != c.wantX1) {
				t.Fatalf("countBoxX = %d-%d, want %d-%d", x0, x1, c.wantX0, c.wantX1)
			}
			px0, px1 := promptBoxX(c.width)
			if px0 != c.wantPX0 || px1 != c.wantPX1 {
				t.Fatalf("promptBoxX = %d-%d, want %d-%d", px0, px1, c.wantPX0, c.wantPX1)
			}
		})
	}
}

func TestPromptInputMaxWidth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		width    int
		height   int
		bordered bool
		preview  bool
		percent  int
		want     int
	}{
		{name: "flat", width: 60, height: 10, want: 57},
		{name: "bordered leaves room for count box", width: 60, height: 10, bordered: true, want: 39},
		{name: "bordered preview same prompt band", width: 60, height: 10, bordered: true, preview: true, percent: 50, want: 39},
		{name: "bordered tiny H keeps flat budget", width: 60, height: 2, bordered: true, want: 57},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o := &opt{borderedLayout: c.bordered, previewWidthPercent: c.percent}
			if c.preview {
				o.previewFunc = func(i, w, h int) string { return "" }
			}
			lay := newScreenLayout(c.height, false, PromptPositionBottom, c.bordered)
			got := promptInputMaxWidth(c.width, c.height, o, lay)
			if got != c.want {
				t.Fatalf("promptInputMaxWidth = %d, want %d", got, c.want)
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
