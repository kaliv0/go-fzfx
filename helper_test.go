package fuzzyfinder

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func New() *finder {
	return &finder{}
}

func NewWithMockedTerminal() (*finder, *TerminalMock) {
	eventsChan := make(chan tcell.Event, 10)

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
