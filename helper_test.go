package fuzzyfinder

import (
	"testing"

	"github.com/gdamore/tcell/v2"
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
			promptY: 0, headerY: -1, countY: 1, itemBaseY: 2, itemDir: 1,
			maxCursorY: 7, pageScroll: 7, promptTop: true,
			item0Y: 2, item1Y: 3,
		},
		{
			name:   "top header h10",
			height: 10, hasHeader: true, pos: PromptPositionTop,
			promptY: 0, headerY: 1, countY: 2, itemBaseY: 3, itemDir: 1,
			maxCursorY: 6, pageScroll: 6, promptTop: true,
			item0Y: 3, item1Y: 4,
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
			promptY: 0, headerY: 1, countY: 2, itemBaseY: 3, itemDir: 1,
			maxCursorY: -1, pageScroll: 0, promptTop: true,
			item0Y: 3, item1Y: 4,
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
