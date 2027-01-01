package fzfx

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/kaliv0/go-fzfx/matching"
)

func matchedCmpOpts() cmp.Option {
	return cmpopts.IgnoreUnexported(matching.Matched{})
}

func matchOptsFrom(o opt) []matching.Option {
	return []matching.Option{
		matching.WithMode(matching.Mode(o.mode)),
		matching.WithMatchStrategy(matching.MatchStrategy(o.matchStrategy)),
	}
}

func allMatchedFor(items []string) []matching.Matched {
	return makeMatched(len(items))
}

func initTestFinder(t *testing.T, items []string, opt opt) *finder {
	t.Helper()
	f, _ := initTestFinderTerm(t, items, opt)
	return f
}

func initTestFinderTerm(t *testing.T, items []string, opt opt) (*finder, *terminalMock) {
	t.Helper()
	f, term := newMockedFinder()
	if err := f.initFinder(append([]string(nil), items...), allMatchedFor(items), opt); err != nil {
		t.Fatalf("initFinder: %v", err)
	}
	return f, term
}

func snapshotMatched(f *finder) []matching.Matched {
	f.stateMu.RLock()
	defer f.stateMu.RUnlock()
	return append([]matching.Matched(nil), f.state.matched...)
}

func TestOnFilter_exitPaths(t *testing.T) {
	t.Parallel()

	items := []string{"apple", "apricot", "banana", "grape"}

	cases := []struct {
		name        string
		query       string
		preselected func(i int) bool
		wantQuery   string
		wantCount   int
	}{
		{
			name:      "empty query",
			query:     "",
			wantQuery: "",
			wantCount: len(items),
		},
		{
			name:      "zero matches",
			query:     "zzz",
			wantQuery: "zzz",
			wantCount: 0,
		},
		{
			name:  "preselect return",
			query: "ap",
			preselected: func(i int) bool {
				return i == 1
			},
			wantQuery: "ap",
			wantCount: 3,
		},
		{
			name:      "fall-through",
			query:     "ap",
			wantQuery: "ap",
			wantCount: 3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var mu sync.Mutex
			var gotQuery string
			var gotCount int
			var calls int

			opt := defaultOption
			if tc.preselected != nil {
				opt.preselected = tc.preselected
			}
			opt.onFilter = func(query string, matchCount int) {
				mu.Lock()
				defer mu.Unlock()
				calls++
				gotQuery = query
				gotCount = matchCount
			}
			opt.query = tc.query

			f := initTestFinder(t, items, opt)
			if tc.query == "" {
				f.filter()
			}

			mu.Lock()
			defer mu.Unlock()
			if calls < 1 {
				t.Fatalf("onFilter calls = %d, want at least 1", calls)
			}
			if gotQuery != tc.wantQuery {
				t.Fatalf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			if gotCount != tc.wantCount {
				t.Fatalf("matchCount = %d, want %d", gotCount, tc.wantCount)
			}
		})
	}
}

func TestOnFilter_afterUnlock(t *testing.T) {
	t.Parallel()

	f, _ := newMockedFinder()
	opt := defaultOption
	done := make(chan struct{})
	opt.onFilter = func(query string, matchCount int) {
		locked := make(chan struct{})
		go func() {
			f.stateMu.Lock()
			close(locked)
			f.stateMu.Unlock()
		}()
		select {
		case <-locked:
			close(done)
		case <-time.After(2 * time.Second):
			t.Error("onFilter ran while stateMu was held")
			close(done)
		}
	}
	opt.query = "a"
	if err := f.initFinder([]string{"alpha", "beta"}, allMatchedFor([]string{"alpha", "beta"}), opt); err != nil {
		t.Fatalf("initFinder: %v", err)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for onFilter")
	}
}

func TestOnFilter_hotReloadAppend(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var calls []struct {
		q string
		n int
	}

	opt := defaultOption
	opt.onFilter = func(query string, matchCount int) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, struct {
			q string
			n int
		}{query, matchCount})
	}
	opt.query = "c"
	f := initTestFinder(t, []string{"cat", "dog"}, opt)

	grown := []string{"cat", "dog", "cow"}
	f.updateItems(grown, allMatchedFor(grown))
	f.filter()

	mu.Lock()
	defer mu.Unlock()
	if len(calls) < 2 {
		t.Fatalf("onFilter calls = %d, want at least 2", len(calls))
	}
	last := calls[len(calls)-1]
	if last.q != "c" || last.n != 2 {
		t.Fatalf("last onFilter = {%q, %d}, want {\"c\", 2}", last.q, last.n)
	}
}

type onCursorCall struct {
	q     string
	y     int
	n     int
	moved bool
}

func captureOnCursor(opt *opt) (*sync.Mutex, *[]onCursorCall) {
	var mu sync.Mutex
	var calls []onCursorCall
	opt.onCursor = func(query string, cursorIndex, matchCount int, moved bool) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, onCursorCall{query, cursorIndex, matchCount, moved})
	}
	return &mu, &calls
}

func readKeyEvent(t *testing.T, f *finder, term *terminalMock, key tcell.Key) {
	t.Helper()
	readKeyRune(t, f, term, key, 0)
}

func readKeyRune(t *testing.T, f *finder, term *terminalMock, key tcell.Key, ch rune) {
	t.Helper()
	str := ""
	if key == tcell.KeyRune {
		str = string(ch)
	}
	term.setEvents(tcell.NewEventKey(key, str, tcell.ModNone))
	if err := f.readKey(context.Background()); err != nil {
		t.Fatalf("readKey: %v", err)
	}
}

func assertOnCursorCalls(t *testing.T, mu *sync.Mutex, calls *[]onCursorCall, want int) []onCursorCall {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	if len(*calls) != want {
		t.Fatalf("onCursor calls = %d, want %d", len(*calls), want)
	}
	out := make([]onCursorCall, len(*calls))
	copy(out, *calls)
	return out
}

func assertOnCursorPayload(t *testing.T, got onCursorCall, wantQ string, wantY, wantN int, wantMoved bool) {
	t.Helper()
	if got.q != wantQ || got.y != wantY || got.n != wantN || got.moved != wantMoved {
		t.Fatalf("onCursor = {%q, %d, %d, %v}, want {%q, %d, %d, %v}",
			got.q, got.y, got.n, got.moved, wantQ, wantY, wantN, wantMoved)
	}
}

func TestOnCursor_moveFires(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c", "d"}
	cases := []struct {
		name      string
		prompt    promptPosition
		towardEnd tcell.Key
		query     string
		wantY     int
	}{
		{name: "prompt bottom Up", prompt: PromptPositionBottom, towardEnd: tcell.KeyUp, wantY: 1},
		{name: "prompt top Down", prompt: PromptPositionTop, towardEnd: tcell.KeyDown, wantY: 1},
		{name: "non-empty query", prompt: PromptPositionBottom, towardEnd: tcell.KeyUp, query: "x", wantY: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opt := defaultOption
			opt.promptPosition = tc.prompt
			mu, calls := captureOnCursor(&opt)
			f, term := initTestFinderTerm(t, items, opt)

			if tc.query != "" {
				f.stateMu.Lock()
				f.state.input = []rune(tc.query)
				f.state.x = len(tc.query)
				f.state.cursorX = len(tc.query)
				f.stateMu.Unlock()
			}

			readKeyEvent(t, f, term, tc.towardEnd)

			got := assertOnCursorCalls(t, mu, calls, 1)[0]
			assertOnCursorPayload(t, got, tc.query, tc.wantY, len(items), true)
		})
	}
}

func TestOnCursor_afterUnlock(t *testing.T) {
	t.Parallel()

	items := []string{"alpha", "beta", "gamma"}
	opt := defaultOption
	f, term := newMockedFinder()
	done := make(chan struct{})
	opt.onCursor = func(query string, cursorIndex, matchCount int, moved bool) {
		locked := make(chan struct{})
		go func() {
			f.stateMu.Lock()
			close(locked)
			f.stateMu.Unlock()
		}()
		select {
		case <-locked:
			close(done)
		case <-time.After(2 * time.Second):
			t.Error("onCursor ran while stateMu was held")
			close(done)
		}
	}
	if err := f.initFinder(append([]string(nil), items...), allMatchedFor(items), opt); err != nil {
		t.Fatalf("initFinder: %v", err)
	}

	readKeyEvent(t, f, term, tcell.KeyUp)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for onCursor")
	}
}

func TestOnCursor_atEndStillFires(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c", "d"}
	cases := []struct {
		name      string
		prompt    promptPosition
		towardEnd tcell.Key
	}{
		{name: "prompt bottom Up", prompt: PromptPositionBottom, towardEnd: tcell.KeyUp},
		{name: "prompt bottom PgUp", prompt: PromptPositionBottom, towardEnd: tcell.KeyPgUp},
		{name: "prompt top Down", prompt: PromptPositionTop, towardEnd: tcell.KeyDown},
		{name: "prompt top PgDn", prompt: PromptPositionTop, towardEnd: tcell.KeyPgDn},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opt := defaultOption
			opt.promptPosition = tc.prompt
			mu, calls := captureOnCursor(&opt)
			f, term := initTestFinderTerm(t, items, opt)

			end := len(items) - 1
			f.stateMu.Lock()
			f.state.y = end
			f.state.cursorY = end
			f.stateMu.Unlock()

			readKeyEvent(t, f, term, tc.towardEnd)

			got := assertOnCursorCalls(t, mu, calls, 1)[0]
			assertOnCursorPayload(t, got, "", end, len(items), false)
		})
	}
}

func TestOnCursor_typingDoesNotFire(t *testing.T) {
	t.Parallel()

	items := []string{"apple", "banana"}
	opt := defaultOption
	mu, calls := captureOnCursor(&opt)
	f, term := initTestFinderTerm(t, items, opt)

	readKeyRune(t, f, term, tcell.KeyRune, 'a')
	assertOnCursorCalls(t, mu, calls, 0)

	readKeyEvent(t, f, term, tcell.KeyBackspace)
	assertOnCursorCalls(t, mu, calls, 0)
}

// Tab toggles the pin and leaves y and cursorY alone, so OnCursor must not run.
func TestReadKey_tabPins(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c"}
	opt := defaultOption
	opt.multi = true
	mu, calls := captureOnCursor(&opt)
	f, term := initTestFinderTerm(t, items, opt)

	f.stateMu.Lock()
	f.state.y = 2
	f.state.cursorY = 2
	f.stateMu.Unlock()

	readKeyEvent(t, f, term, tcell.KeyTab)

	f.stateMu.RLock()
	y, cy := f.state.y, f.state.cursorY
	_, pinned := f.state.selection[2]
	f.stateMu.RUnlock()
	if y != 2 || cy != 2 {
		t.Fatalf("y/cursorY=%d/%d, want 2/2", y, cy)
	}
	if !pinned {
		t.Fatal("expected current item pinned after Tab")
	}
	assertOnCursorCalls(t, mu, calls, 0)
}

func TestReadKey_multiEmptyMatched(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		items []string
		query string
		key   tcell.Key
		want  error
	}{
		{name: "empty slice Tab", items: nil, key: tcell.KeyTab},
		{name: "zero-match query Tab", items: []string{"alpha", "beta"}, query: "zzz", key: tcell.KeyTab},
		{name: "empty slice Enter", items: nil, key: tcell.KeyEnter, want: errEntered},
		{name: "zero-match query Enter", items: []string{"alpha", "beta"}, query: "zzz", key: tcell.KeyEnter, want: errEntered},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opt := defaultOption
			opt.multi = true
			mu, calls := captureOnCursor(&opt)
			f, term := initTestFinderTerm(t, tc.items, opt)

			if tc.query != "" {
				f.stateMu.Lock()
				f.state.input = []rune(tc.query)
				f.state.x = len(tc.query)
				f.state.cursorX = len(tc.query)
				f.stateMu.Unlock()
				f.filter()
			}

			f.stateMu.RLock()
			if len(f.state.matched) != 0 {
				f.stateMu.RUnlock()
				t.Fatalf("matched len = %d, want 0", len(f.state.matched))
			}
			wantSel := maps.Clone(f.state.selection)
			wantSelIdx := f.state.selectionIdx
			wantY, wantCursorY := f.state.y, f.state.cursorY
			f.stateMu.RUnlock()

			term.setEvents(tcell.NewEventKey(tc.key, "", tcell.ModNone))
			err := f.readKey(context.Background())
			if !errors.Is(err, tc.want) {
				t.Fatalf("readKey = %v, want %v", err, tc.want)
			}

			assertOnCursorCalls(t, mu, calls, 0)

			f.stateMu.RLock()
			defer f.stateMu.RUnlock()
			if diff := cmp.Diff(wantSel, f.state.selection); diff != "" {
				t.Fatalf("selection changed (-want +got):\n%s", diff)
			}
			if f.state.selectionIdx != wantSelIdx {
				t.Fatalf("selectionIdx = %d, want %d", f.state.selectionIdx, wantSelIdx)
			}
			if f.state.y != wantY || f.state.cursorY != wantCursorY {
				t.Fatalf("cursor y/cursorY = %d/%d, want %d/%d", f.state.y, f.state.cursorY, wantY, wantCursorY)
			}
		})
	}
}

func TestOnCursor_nilOptionNoPanic(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c"}
	f, term := initTestFinderTerm(t, items, defaultOption)

	readKeyEvent(t, f, term, tcell.KeyUp)
	readKeyEvent(t, f, term, tcell.KeyPgUp)
}

func TestOnCursor_overscrollAdvancesAfterAppend(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c", "d"}
	cases := []struct {
		name      string
		prompt    promptPosition
		towardEnd tcell.Key
	}{
		{name: "prompt bottom Up", prompt: PromptPositionBottom, towardEnd: tcell.KeyUp},
		{name: "prompt top Down", prompt: PromptPositionTop, towardEnd: tcell.KeyDown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opt := defaultOption
			opt.promptPosition = tc.prompt
			f, term := initTestFinderTerm(t, items, opt)

			end := len(items) - 1
			f.stateMu.Lock()
			f.state.y = end
			f.state.cursorY = end
			f.stateMu.Unlock()

			readKeyEvent(t, f, term, tc.towardEnd)

			f.stateMu.RLock()
			if f.pendingCursorAdvance <= 0 {
				t.Fatalf("pendingCursorAdvance = %d, want > 0", f.pendingCursorAdvance)
			}
			if f.pendingAdvanceAtCount != len(items) {
				t.Fatalf("pendingAdvanceAtCount = %d, want %d", f.pendingAdvanceAtCount, len(items))
			}
			yBefore := f.state.y
			f.stateMu.RUnlock()

			grown := []string{"a", "b", "c", "d", "e", "f"}
			f.updateItems(grown, allMatchedFor(grown))
			f.filter()

			f.stateMu.RLock()
			defer f.stateMu.RUnlock()
			if f.state.y != yBefore+1 {
				t.Fatalf("y = %d, want %d after append", f.state.y, yBefore+1)
			}
			if f.pendingCursorAdvance != 0 || f.pendingAdvanceAtCount != 0 {
				t.Fatalf("pending = %d/%d, want 0/0", f.pendingCursorAdvance, f.pendingAdvanceAtCount)
			}
		})
	}
}

func TestOnCursor_landOnLastDoesNotQueueAdvance(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c", "d"}
	opt := defaultOption
	f, term := initTestFinderTerm(t, items, opt)

	f.stateMu.Lock()
	f.state.y = len(items) - 2
	f.state.cursorY = len(items) - 2
	f.stateMu.Unlock()

	readKeyEvent(t, f, term, tcell.KeyUp)

	f.stateMu.RLock()
	defer f.stateMu.RUnlock()
	if f.state.y != len(items)-1 {
		t.Fatalf("y = %d, want %d", f.state.y, len(items)-1)
	}
	if f.pendingCursorAdvance != 0 {
		t.Fatalf("pendingCursorAdvance = %d, want 0 on land", f.pendingCursorAdvance)
	}
}

func TestUpdateItems_preservesMatched(t *testing.T) {
	t.Parallel()

	f := initTestFinder(t, []string{"one", "two"}, defaultOption)

	f.stateMu.Lock()
	f.state.input = []rune("o")
	f.stateMu.Unlock()
	f.filter()

	before := snapshotMatched(f)
	if len(before) == 0 {
		t.Fatal("expected matches before updateItems")
	}

	grown := []string{"one", "two", "orange"}
	grownAll := allMatchedFor(grown)
	f.updateItems(grown, grownAll)

	f.stateMu.RLock()
	after := append([]matching.Matched(nil), f.state.matched...)
	allMatched := append([]matching.Matched(nil), f.state.allMatched...)
	f.stateMu.RUnlock()

	if diff := cmp.Diff(before, after, matchedCmpOpts()); diff != "" {
		t.Fatalf("matched changed after updateItems (-before +after):\n%s", diff)
	}
	if diff := cmp.Diff(grownAll, allMatched, matchedCmpOpts()); diff != "" {
		t.Fatalf("allMatched mismatch (-want +got):\n%s", diff)
	}
}

func TestUpdateItems_shrinkStaleMatched(t *testing.T) {
	t.Parallel()

	t.Run("drop OOB high idxs", func(t *testing.T) {
		t.Parallel()

		items := []string{"aa", "ab", "ac", "ad", "ae"}
		f := initTestFinder(t, items, defaultOption)

		f.stateMu.Lock()
		f.state.y = 4
		f.state.cursorY = 8
		f.stateMu.Unlock()

		shrunk := []string{"aa", "ab"}
		f.updateItems(shrunk, allMatchedFor(shrunk))

		f.stateMu.RLock()
		defer f.stateMu.RUnlock()
		n := len(f.state.items)
		for _, m := range f.state.matched {
			if m.Idx >= n {
				t.Fatalf("matched idx %d >= len(items) %d", m.Idx, n)
			}
		}
		last := len(f.state.matched) - 1
		if f.state.y < 0 || f.state.y > last {
			t.Fatalf("y=%d out of range for matched len %d", f.state.y, len(f.state.matched))
		}
		if f.state.cursorY < 0 || f.state.cursorY > last {
			t.Fatalf("cursorY=%d out of range for matched len %d", f.state.cursorY, len(f.state.matched))
		}
		if f.state.cursorY > f.state.y {
			t.Fatalf("cursorY=%d > y=%d", f.state.cursorY, f.state.y)
		}
	})

	t.Run("draw no panic", func(t *testing.T) {
		t.Parallel()

		items := []string{"aa", "ab", "ac", "ad", "ae"}
		opt := defaultOption
		opt.previewFunc = func(i, width, height int) string {
			return ""
		}
		f := initTestFinder(t, items, opt)

		f.stateMu.Lock()
		f.state.y = 4
		f.state.cursorY = 3
		f.stateMu.Unlock()

		shrunk := []string{"aa", "ab"}
		f.updateItems(shrunk, allMatchedFor(shrunk))
		f.draw(0)
	})

	t.Run("multi selection prune", func(t *testing.T) {
		t.Parallel()

		items := []string{"a", "b", "c", "d", "e"}
		opt := defaultOption
		opt.multi = true
		f := initTestFinder(t, items, opt)

		f.stateMu.Lock()
		f.state.selection = map[int]int{0: 1, 1: 2, 4: 3}
		f.state.selectionIdx = 4
		f.stateMu.Unlock()

		shrunk := []string{"a", "b"}
		f.updateItems(shrunk, allMatchedFor(shrunk))

		f.stateMu.RLock()
		defer f.stateMu.RUnlock()
		n := len(f.state.items)
		for idx := range f.state.selection {
			if idx >= n {
				t.Fatalf("selection key %d >= n %d", idx, n)
			}
		}
		if _, ok := f.state.selection[0]; !ok {
			t.Fatal("expected selection key 0 kept")
		}
		if _, ok := f.state.selection[1]; !ok {
			t.Fatal("expected selection key 1 kept")
		}
		if f.state.selectionIdx != 4 {
			t.Fatalf("selectionIdx = %d, want 4", f.state.selectionIdx)
		}
	})

	t.Run("shrink to 0", func(t *testing.T) {
		t.Parallel()

		items := []string{"a", "b", "c"}
		opt := defaultOption
		opt.multi = true
		opt.previewFunc = func(i, width, height int) string {
			return ""
		}
		f := initTestFinder(t, items, opt)

		f.stateMu.Lock()
		f.state.y = 2
		f.state.cursorY = 1
		f.state.selection = map[int]int{0: 1, 2: 2}
		f.state.selectionIdx = 3
		f.stateMu.Unlock()

		f.updateItems(nil, allMatchedFor(nil))

		f.stateMu.RLock()
		if len(f.state.matched) != 0 {
			f.stateMu.RUnlock()
			t.Fatalf("matched len = %d, want 0", len(f.state.matched))
		}
		if f.state.y != 0 || f.state.cursorY != 0 {
			f.stateMu.RUnlock()
			t.Fatalf("y/cursorY = %d/%d, want 0/0", f.state.y, f.state.cursorY)
		}
		if len(f.state.selection) != 0 {
			f.stateMu.RUnlock()
			t.Fatalf("selection = %v, want empty", f.state.selection)
		}
		if f.state.selectionIdx != 3 {
			f.stateMu.RUnlock()
			t.Fatalf("selectionIdx = %d, want 3", f.state.selectionIdx)
		}
		f.stateMu.RUnlock()

		f.draw(0)
	})

	t.Run("shrink then grow keeps append-only filter sound", func(t *testing.T) {
		t.Parallel()

		base := []string{"apple", "apricot", "banana", "grape", "pineapple"}
		opt := defaultOption
		opt.query = "ap"
		f := initTestFinder(t, base, opt)

		grown := append(append([]string(nil), base...), "apex", "apricotx", "application", "approach", "apartment")
		f.updateItems(grown, allMatchedFor(grown))
		f.filter()

		preShrinkCount := len(grown)
		shrunk := append([]string(nil), grown[:len(base)+1]...)
		f.updateItems(shrunk, allMatchedFor(shrunk))

		f.stateMu.RLock()
		gotCount := f.itemCountAtLastFilter
		f.stateMu.RUnlock()
		if gotCount != len(shrunk) {
			t.Fatalf("itemCountAtLastFilter = %d, want %d after shrink", gotCount, len(shrunk))
		}

		regrown := append(append([]string(nil), grown...), "appliance", "approval")
		if len(regrown) <= preShrinkCount {
			t.Fatalf("regrown len %d must exceed pre-shrink count %d", len(regrown), preShrinkCount)
		}
		f.updateItems(regrown, allMatchedFor(regrown))
		f.filter()

		got := snapshotMatched(f)
		want := matching.FindAll("ap", regrown, matchOptsFrom(opt)...)
		if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
			t.Fatalf("shrink-then-grow matched != FindAll (-want +got):\n%s", diff)
		}
	})
}

func TestFilter_itemGrowthMergeEqualsFullRescan(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "banana", "grape"}
	extra := []string{"apricot", "pineapple"}
	query := "ap"

	opt := defaultOption
	opt.query = query
	fInc := initTestFinder(t, base, opt)

	grown := append(append([]string(nil), base...), extra...)
	fInc.updateItems(grown, allMatchedFor(grown))
	fInc.filter()

	optFull := defaultOption
	optFull.query = query
	fFull := initTestFinder(t, grown, optFull)

	got := snapshotMatched(fInc)
	want := snapshotMatched(fFull)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("incremental matched != full rescan (-want +got):\n%s", diff)
	}
}

func TestFilter_shrinkAndQueryChangeFullRescan(t *testing.T) {
	t.Parallel()

	t.Run("item shrink", func(t *testing.T) {
		t.Parallel()

		items := []string{"cat", "cow", "dog", "car"}
		opt := defaultOption
		opt.query = "c"
		f := initTestFinder(t, items, opt)

		shrunk := []string{"cat", "cow"}
		f.updateItems(shrunk, allMatchedFor(shrunk))
		f.filter()

		got := snapshotMatched(f)
		want := matching.FindAll("c", shrunk, matchOptsFrom(opt)...)
		if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
			t.Fatalf("shrink path stale or wrong (-want +got):\n%s", diff)
		}
		for _, m := range got {
			if m.Idx >= len(shrunk) {
				t.Fatalf("stale idx %d after shrink to len %d", m.Idx, len(shrunk))
			}
		}
	})

	t.Run("query change", func(t *testing.T) {
		t.Parallel()

		items := []string{"cat", "cow", "dog", "car"}
		opt := defaultOption
		opt.query = "c"
		f := initTestFinder(t, items, opt)

		f.stateMu.Lock()
		f.state.input = []rune("d")
		f.stateMu.Unlock()
		f.filter()

		got := snapshotMatched(f)
		want := matching.FindAll("d", items, matchOptsFrom(opt)...)
		if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
			t.Fatalf("query-change path stale or wrong (-want +got):\n%s", diff)
		}
	})
}

func TestFilter_emptyQueryCopiesAllMatched(t *testing.T) {
	t.Parallel()

	items := []string{"alpha", "beta"}
	f := initTestFinder(t, items, defaultOption)
	f.filter()

	f.stateMu.Lock()
	if len(f.state.matched) == 0 {
		f.stateMu.Unlock()
		t.Fatal("expected matched items")
	}
	f.state.matched[0].Idx = -1
	allIdx := f.state.allMatched[0].Idx
	f.stateMu.Unlock()

	if allIdx == -1 {
		t.Fatal("empty query left matched sharing backing with allMatched")
	}
}

func TestFilter_updateItemsConcurrent(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "apricot", "banana", "grape", "pineapple"}
	opt := defaultOption
	opt.query = "ap"
	f := initTestFinder(t, base, opt)

	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-f.eventCh:
			case <-done:
				return
			}
		}
	}()
	defer close(done)

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			f.filter()
		}()
		go func(n int) {
			defer wg.Done()
			grown := make([]string, 0, len(base)+n)
			grown = append(grown, base...)
			for range n {
				grown = append(grown, "apex")
			}
			f.updateItems(grown, allMatchedFor(grown))
		}(1 + i%5)
	}
	wg.Wait()

	f.filter()

	f.stateMu.RLock()
	items := append([]string(nil), f.state.items...)
	itemCountAtLast := f.itemCountAtLastFilter
	f.stateMu.RUnlock()

	got := snapshotMatched(f)
	want := matching.FindAll("ap", items, matchOptsFrom(opt)...)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("after concurrent updateItems matched != full (-want +got):\n%s", diff)
	}
	if itemCountAtLast != len(items) {
		t.Fatalf("itemCountAtLastFilter = %d, want scored len %d", itemCountAtLast, len(items))
	}
}

func TestMatchStrategyIotaSync(t *testing.T) {
	t.Parallel()

	if MatchFuzzy != matchStrategy(matching.MatchFuzzy) || MatchExact != matchStrategy(matching.MatchExact) {
		t.Fatalf("fzfx MatchStrategy iota diverged from matching - fuzzy=%d/%d exact=%d/%d",
			MatchFuzzy, matching.MatchFuzzy, MatchExact, matching.MatchExact)
	}
}

func TestFilter_matchStrategyExact(t *testing.T) {
	t.Parallel()

	items := []string{"ab c", "xabcy", "aXbXc"}
	query := "abc"

	t.Run("full rescan", func(t *testing.T) {
		t.Parallel()

		opt := defaultOption
		opt.query = query
		opt.matchStrategy = MatchExact
		f := initTestFinder(t, items, opt)
		f.filter()

		got := snapshotMatched(f)
		want := matching.FindAll(query, items, matchOptsFrom(opt)...)
		if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
			t.Fatalf("exact strategy filter != FindAll (-want +got):\n%s", diff)
		}
		if len(got) != 1 || got[0].Idx != 1 {
			t.Fatalf("exact filter idxs=%v want only contiguous idx 1", idxsOf(got))
		}
	})

	t.Run("item growth merge", func(t *testing.T) {
		t.Parallel()

		base := items[:2]
		opt := defaultOption
		opt.query = query
		opt.matchStrategy = MatchExact
		fInc := initTestFinder(t, base, opt)

		grown := append([]string(nil), items...)
		fInc.updateItems(grown, allMatchedFor(grown))
		fInc.filter()

		optFull := defaultOption
		optFull.query = query
		optFull.matchStrategy = MatchExact
		fFull := initTestFinder(t, grown, optFull)

		got := snapshotMatched(fInc)
		want := snapshotMatched(fFull)
		if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
			t.Fatalf("exact incremental != full (-want +got):\n%s", diff)
		}
		direct := matching.FindAll(query, grown, matchOptsFrom(optFull)...)
		if diff := cmp.Diff(direct, got, matchedCmpOpts()); diff != "" {
			t.Fatalf("exact incremental != FindAll (-want +got):\n%s", diff)
		}
	})
}

func idxsOf(m []matching.Matched) []int {
	out := make([]int, len(m))
	for i := range m {
		out[i] = m[i].Idx
	}
	return out
}

func idxSetOf(m []matching.Matched) map[int]bool {
	out := make(map[int]bool, len(m))
	for _, x := range m {
		out[x.Idx] = true
	}
	return out
}

func setInput(f *finder, query string) {
	f.stateMu.Lock()
	f.state.input = []rune(query)
	f.state.x = len(f.state.input)
	f.stateMu.Unlock()
}

func TestFilter_queryChangeResetsCursor(t *testing.T) {
	t.Parallel()

	items := []string{"alpha", "alpine", "beta", "delta", "gamma", "gape"}
	opt := defaultOption
	f := initTestFinder(t, items, opt)
	f.filter()

	f.stateMu.Lock()
	f.state.y = 4
	f.state.cursorY = 3
	f.stateMu.Unlock()

	setInput(f, "a")
	f.filter()

	f.stateMu.RLock()
	y, cursorY := f.state.y, f.state.cursorY
	matched := append([]matching.Matched(nil), f.state.matched...)
	f.stateMu.RUnlock()

	if y != 0 || cursorY != 0 {
		t.Fatalf("after query change y=%d cursorY=%d, want 0,0", y, cursorY)
	}
	if len(matched) == 0 {
		t.Fatal("expected matches for query \"a\"")
	}
}

func TestFilter_sameQueryGrowthKeepsCursor(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "apricot", "banana", "grape"}
	opt := defaultOption
	opt.query = "ap"
	f := initTestFinder(t, base, opt)

	f.stateMu.Lock()
	if len(f.state.matched) < 2 {
		f.stateMu.Unlock()
		t.Fatal("need at least 2 matches")
	}
	f.state.y = 1
	f.state.cursorY = 1
	f.stateMu.Unlock()

	grown := append(append([]string(nil), base...), "application", "apex")
	f.updateItems(grown, allMatchedFor(grown))
	f.filter()

	f.stateMu.RLock()
	y, cursorY := f.state.y, f.state.cursorY
	f.stateMu.RUnlock()

	// Same query must not force-reset to top. The slot may point at a different Idx after re-sort.
	if y != 1 || cursorY != 1 {
		t.Fatalf("same-query growth y=%d cursorY=%d, want 1,1 (no force reset)", y, cursorY)
	}
}

func TestFilter_queryChangePreselectedWins(t *testing.T) {
	t.Parallel()

	items := []string{"alpha", "alpine", "beta", "delta"}
	opt := defaultOption
	opt.preselected = func(i int) bool { return i == 2 } // beta
	f := initTestFinder(t, items, opt)

	f.stateMu.Lock()
	f.state.y = 3
	f.state.cursorY = 2
	f.stateMu.Unlock()

	setInput(f, "b")
	f.filter()

	f.stateMu.RLock()
	y := f.state.y
	idx := f.state.matched[y].Idx
	f.stateMu.RUnlock()

	if idx != 2 {
		t.Fatalf("preselected should win after query change: Idx=%d y=%d, want Idx=2", idx, y)
	}
}

func TestFilter_querySuffixAppend(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		items    []string
		from     string
		to       string
		strategy matchStrategy
	}{
		{
			name:  "fuzzy",
			items: []string{"apple", "apricot", "banana", "grape", "pineapple", "apply"},
			from:  "ap",
			to:    "app",
		},
		{
			name:     "exact",
			items:    []string{"ab c", "xabcy", "aXbXc", "xabcyz"},
			from:     "abc",
			to:       "abcy",
			strategy: MatchExact,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if !hasPrefixLonger(tc.to, tc.from) {
				t.Fatalf("test shape broken - %q must be HasPrefix of %q and longer", tc.to, tc.from)
			}

			opt := defaultOption
			opt.query = tc.from
			opt.matchStrategy = tc.strategy
			f := initTestFinder(t, tc.items, opt)
			prior := snapshotMatched(f)
			priorSet := idxSetOf(prior)

			setInput(f, tc.to)
			f.filter()

			got := snapshotMatched(f)
			want := matching.FindAll(tc.to, tc.items, matchOptsFrom(opt)...)
			if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
				t.Fatalf("query-suffix matched != FindAll (-want +got):\n%s", diff)
			}
			for _, m := range got {
				if !priorSet[m.Idx] {
					t.Fatalf("idx %d not subset of prior %v", m.Idx, idxsOf(prior))
				}
			}
		})
	}
}

func TestFilter_midEditFullRescan(t *testing.T) {
	t.Parallel()

	fuzzyItems := []string{"apple", "apricot", "banana", "grape", "pineapple", "apply", "app"}
	deleteItems := []string{"apex", "apx", "approx", "apple"}
	// Exact mid-insert - contiguous hits can appear that fuzzy-prior narrowing would miss.
	exactItems := []string{"apple", "taxp", "apply", "tape"}

	cases := []struct {
		name        string
		items       []string
		from        string
		to          string
		strategy    matchStrategy
		mustDiverge bool // FindAllMatched must differ from FindAll - catches length-only query-suffix narrowing
	}{
		{name: "backspace", items: fuzzyItems, from: "app", to: "ap", mustDiverge: true},
		{name: "delete at index", items: deleteItems, from: "apex", to: "apx", mustDiverge: true},
		{name: "insert at index", items: fuzzyItems, from: "ap", to: "axp"},
		{name: "mid edit longer", items: fuzzyItems, from: "ap", to: "axpp"},
		{name: "replace", items: fuzzyItems, from: "ap", to: "ba", mustDiverge: true},
		{name: "replace longer", items: fuzzyItems, from: "ap", to: "ban", mustDiverge: true},
		{
			name:        "exact insert at index longer",
			items:       exactItems,
			from:        "ap",
			to:          "axp",
			strategy:    MatchExact,
			mustDiverge: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opt := defaultOption
			opt.query = tc.from
			opt.matchStrategy = tc.strategy
			f := initTestFinder(t, tc.items, opt)
			prior := snapshotMatched(f)

			if hasPrefixLonger(tc.to, tc.from) {
				t.Fatalf("%s must not be suffix-append shape - HasPrefix(%q,%q) and longer", tc.name, tc.to, tc.from)
			}
			if tc.mustDiverge {
				narrow := matching.FindAllMatched(tc.to, tc.items, prior, matchOptsFrom(opt)...)
				full := matching.FindAll(tc.to, tc.items, matchOptsFrom(opt)...)
				if cmp.Equal(narrow, full, matchedCmpOpts()) {
					t.Fatalf("%s fixture weak - FindAllMatched equals FindAll so wrong path would pass", tc.name)
				}
			}

			setInput(f, tc.to)
			f.filter()

			got := snapshotMatched(f)
			want := matching.FindAll(tc.to, tc.items, matchOptsFrom(opt)...)
			if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
				t.Fatalf("%s != FindAll (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestFilter_emptyToCharFullRescan(t *testing.T) {
	t.Parallel()

	items := []string{"apple", "banana", "apricot"}
	f := initTestFinder(t, items, defaultOption)
	f.filter()

	setInput(f, "a")
	f.filter()

	got := snapshotMatched(f)
	want := matching.FindAll("a", items, matchOptsFrom(defaultOption)...)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("empty->char != FindAll (-want +got):\n%s", diff)
	}
}

func TestFilter_shrinkThenQueryAppend(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "apricot", "banana", "grape", "pineapple", "apply"}
	opt := defaultOption
	opt.query = "ap"
	f := initTestFinder(t, base, opt)

	shrunk := []string{"apple", "apricot", "banana", "apply"}
	f.updateItems(shrunk, allMatchedFor(shrunk))

	f.stateMu.RLock()
	count := f.itemCountAtLastFilter
	f.stateMu.RUnlock()
	if count != len(shrunk) {
		t.Fatalf("itemCountAtLastFilter = %d, want %d after shrink clamp", count, len(shrunk))
	}

	prior := snapshotMatched(f)
	priorSet := idxSetOf(prior)

	setInput(f, "app")
	f.filter()

	got := snapshotMatched(f)
	want := matching.FindAll("app", shrunk, matchOptsFrom(opt)...)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("shrink then query-append != FindAll (-want +got):\n%s", diff)
	}
	for _, m := range got {
		if !priorSet[m.Idx] {
			t.Fatalf("idx %d not subset of prior %v", m.Idx, idxsOf(prior))
		}
	}
}

func TestFilter_sameTickQueryAppendAndItemGrowth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		base     []string
		grown    []string
		from     string
		to       string
		strategy matchStrategy
	}{
		{
			name:  "default ModeSmart",
			base:  []string{"apple", "apricot", "banana"},
			grown: []string{"apple", "apricot", "banana", "apply"},
			from:  "ap",
			to:    "app",
		},
		{
			name:     "MatchExact",
			base:     []string{"apple", "apricot", "banana"},
			grown:    []string{"apple", "apricot", "banana", "apply"},
			from:     "ap",
			to:       "app",
			strategy: MatchExact,
		},
		{
			name:  "ModeSmart uppercase",
			base:  []string{"Hello", "Helmet", "help"},
			grown: []string{"Hello", "Helmet", "help", "Hellish"},
			from:  "Hel",
			to:    "Hell",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if !hasPrefixLonger(tc.to, tc.from) {
				t.Fatalf("test shape broken - %q must be HasPrefix of %q and longer", tc.to, tc.from)
			}
			if len(tc.grown) <= len(tc.base) {
				t.Fatalf("test shape broken - grown len %d must exceed base len %d", len(tc.grown), len(tc.base))
			}

			opt := defaultOption
			opt.query = tc.from
			opt.matchStrategy = tc.strategy
			f := initTestFinder(t, tc.base, opt)
			prior := snapshotMatched(f)
			priorSet := idxSetOf(prior)
			mopts := matchOptsFrom(opt)

			narrowed := matching.FindAllMatched(tc.to, tc.grown, prior, mopts...)
			suffix := matching.FindAllFrom(tc.to, tc.grown, len(tc.base), mopts...)
			merged := matching.MergeMatched(narrowed, suffix)
			want := matching.FindAll(tc.to, tc.grown, mopts...)
			if cmp.Equal(narrowed, want, matchedCmpOpts()) {
				t.Fatal("fixture weak - FindAllMatched equals FindAll so suffix hits missing")
			}
			if cmp.Equal(suffix, want, matchedCmpOpts()) {
				t.Fatal("fixture weak - FindAllFrom equals FindAll so prefix hits missing")
			}
			if diff := cmp.Diff(want, merged, matchedCmpOpts()); diff != "" {
				t.Fatalf("MergeMatched != FindAll (-want +got):\n%s", diff)
			}

			f.updateItems(tc.grown, allMatchedFor(tc.grown))
			setInput(f, tc.to)
			f.filter()

			got := snapshotMatched(f)
			if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
				t.Fatalf("same-tick merge != FindAll (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(merged, got, matchedCmpOpts()); diff != "" {
				t.Fatalf("same-tick merge != MergeMatched (-want +got):\n%s", diff)
			}
			for _, m := range narrowed {
				if !priorSet[m.Idx] {
					t.Fatalf("prefix-side idx %d not subset of prior %v", m.Idx, idxsOf(prior))
				}
			}
		})
	}
}

func hasPrefixLonger(input, last string) bool {
	return last != "" && strings.HasPrefix(input, last) && len(input) > len(last)
}

func spyItemFunc(src []string) (func(int) string, []int) {
	calls := make([]int, len(src))
	return func(i int) string {
		calls[i]++
		return src[i]
	}, calls
}

func TestSyncHotReloadItems(t *testing.T) {
	t.Parallel()

	full := []string{"alpha", "beta", "gamma", "delta", "epsilon"}

	cases := []struct {
		name      string
		cachedLen int
		curr      int
		wantCalls []int
	}{
		{
			name:      "equal length no-op",
			cachedLen: 3,
			curr:      3,
			wantCalls: []int{0, 0, 0, 0, 0},
		},
		{
			name:      "growth suffix only",
			cachedLen: 3,
			curr:      5,
			wantCalls: []int{0, 0, 0, 1, 1},
		},
		{
			name:      "shrink full rebuild",
			cachedLen: 5,
			curr:      2,
			wantCalls: []int{1, 1, 0, 0, 0},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cached := append([]string(nil), full[:tc.cachedLen]...)
			itemFunc, calls := spyItemFunc(full)
			got, gotMatched, changed := syncHotReloadItems(cached, tc.cachedLen, tc.curr, itemFunc)

			if tc.curr == tc.cachedLen {
				if changed {
					t.Fatal("equal length reported changed")
				}
				if got != nil || gotMatched != nil {
					t.Fatalf("equal length returned slices items=%v matched=%v", got, gotMatched)
				}
			} else {
				if !changed {
					t.Fatal("length change reported unchanged")
				}
				wantItems, wantMatched := makeItems(tc.curr, func(i int) string { return full[i] })
				if diff := cmp.Diff(wantItems, got); diff != "" {
					t.Fatalf("items != full rebuild (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff(wantMatched, gotMatched, matchedCmpOpts()); diff != "" {
					t.Fatalf("allMatched != full rebuild (-want +got):\n%s", diff)
				}
				if len(got) > 0 && len(cached) > 0 && &got[0] == &cached[0] {
					t.Fatal("growth or shrink reused live cached backing")
				}
			}

			if diff := cmp.Diff(tc.wantCalls, calls); diff != "" {
				t.Fatalf("itemFunc call counts (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSyncHotReloadItems_growthFilterEqualsFullRescan(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "banana", "grape"}
	full := []string{"apple", "banana", "grape", "apricot", "pineapple"}
	query := "ap"

	itemFunc, _ := spyItemFunc(full)
	extended, extendedAll, changed := syncHotReloadItems(base, len(base), len(full), itemFunc)
	if !changed {
		t.Fatal("growth reported unchanged")
	}

	opt := defaultOption
	opt.query = query
	fInc := initTestFinder(t, base, opt)
	fInc.updateItems(extended, extendedAll)
	fInc.filter()

	optFull := defaultOption
	optFull.query = query
	fFull := initTestFinder(t, full, optFull)

	got := snapshotMatched(fInc)
	want := snapshotMatched(fFull)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("growth then filter != full rescan (-want +got):\n%s", diff)
	}
}

func TestSyncHotReloadItems_concurrentWithFilter(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "apricot", "banana", "grape"}
	full := []string{"apple", "apricot", "banana", "grape", "apex", "apply"}
	opt := defaultOption
	opt.query = "ap"
	f := initTestFinder(t, base, opt)

	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-f.eventCh:
			case <-done:
				return
			}
		}
	}()
	defer close(done)

	var wg sync.WaitGroup
	for range 30 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			f.filter()
		}()
		go func() {
			defer wg.Done()
			itemFunc, _ := spyItemFunc(full)
			next, nextAll, changed := syncHotReloadItems(base, len(base), len(full), itemFunc)
			if changed {
				f.updateItems(next, nextAll)
			}
		}()
	}
	wg.Wait()

	f.filter()
	got := snapshotMatched(f)
	f.stateMu.RLock()
	items := append([]string(nil), f.state.items...)
	f.stateMu.RUnlock()
	want := matching.FindAll("ap", items, matchOptsFrom(opt)...)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("after concurrent hot-reload sync matched != full (-want +got):\n%s", diff)
	}
}

func TestUpdateItems_preselectsOnlyNewItems(t *testing.T) {
	f, _ := newMockedFinder()
	opt := defaultOption
	opt.multi = true
	opt.preselected = func(i int) bool { return i != 1 }
	if err := f.initFinder([]string{"a", "b"}, makeMatched(2), opt); err != nil {
		t.Fatal(err)
	}
	f.toggleSelectionLocked() // deselects a

	for _, step := range []struct {
		name  string
		items []string
		want  []int
	}{
		{"new items", []string{"a", "b", "c", "d"}, []int{2, 3}},
		{"fewer items", []string{"a", "b", "c"}, []int{2}},
		{"item added again", []string{"a", "b", "c", "d"}, []int{2, 3}},
	} {
		f.updateItems(step.items, makeMatched(len(step.items)))
		if got := slices.Sorted(maps.Keys(f.state.selection)); !slices.Equal(got, step.want) {
			t.Errorf("%s: selected %v, want %v", step.name, got, step.want)
		}
	}
}
