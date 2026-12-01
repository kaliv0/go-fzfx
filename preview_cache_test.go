package fuzzyfinder

import (
	"testing"
)

func TestDrawPreview_cache(t *testing.T) {
	t.Parallel()

	items := []string{"alpha", "beta", "gamma"}

	wantEmptyIdx := -1
	cases := []struct {
		name      string
		steps     []func(t *testing.T, f *finder, term *TerminalMock, opt *opt)
		wantCalls int
		wantIdx   *int
	}{
		{
			name: "hit same key",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
			},
			wantCalls: 1,
		},
		{
			name: "idx miss",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.stateMu.Lock()
					f.state.y = 1
					f.stateMu.Unlock()
					f.draw(0)
				},
			},
			wantCalls: 2,
		},
		{
			name: "width miss",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					term.SetSize(80, 10)
					f.draw(0)
				},
			},
			wantCalls: 2,
		},
		{
			name: "height miss",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					term.SetSize(60, 24)
					f.draw(0)
				},
			},
			wantCalls: 2,
		},
		{
			name: "idx -1 hit",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.stateMu.Lock()
					f.state.matched = nil
					f.stateMu.Unlock()
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
			},
			wantCalls: 1,
			wantIdx:   &wantEmptyIdx,
		},
		{
			name: "initFinder clears",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					if err := f.initFinder(append([]string(nil), items...), allMatchedFor(items), *opt); err != nil {
						t.Fatalf("initFinder: %v", err)
					}
					f.draw(0)
				},
			},
			wantCalls: 2,
		},
		{
			name: "updateItems keeps cache",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					grown := append(append([]string(nil), items...), "delta")
					f.updateItems(grown, allMatchedFor(grown))
					f.draw(0)
				},
			},
			wantCalls: 1,
		},
		{
			name: "zero size first paint misses",
			steps: []func(t *testing.T, f *finder, term *TerminalMock, opt *opt){
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					term.SetSize(0, 0)
					f.draw(0)
				},
				func(t *testing.T, f *finder, term *TerminalMock, opt *opt) {
					f.draw(0)
				},
			},
			wantCalls: 1,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var calls int
			var lastIdx, lastW, lastH int
			f, term := NewWithMockedTerminal()
			opt := defaultOption
			opt.previewFunc = func(i, width, height int) string {
				calls++
				lastIdx, lastW, lastH = i, width, height
				return "preview"
			}
			if err := f.initFinder(append([]string(nil), items...), allMatchedFor(items), opt); err != nil {
				t.Fatalf("initFinder: %v", err)
			}

			for _, step := range c.steps {
				step(t, f, term, &opt)
			}

			if calls != c.wantCalls {
				t.Fatalf("previewFunc calls = %d, want %d", calls, c.wantCalls)
			}
			if c.wantIdx != nil && lastIdx != *c.wantIdx {
				t.Fatalf("previewFunc idx = %d, want %d", lastIdx, *c.wantIdx)
			}
			w, h := term.Size()
			if lastW != w || lastH != h {
				t.Fatalf("previewFunc size = %d,%d, want term.Size %d,%d", lastW, lastH, w, h)
			}
		})
	}
}
