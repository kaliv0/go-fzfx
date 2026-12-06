package fzfx

import (
	"strings"
	"sync"
	"testing"
	"time"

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

func initTestFinderTerm(t *testing.T, items []string, opt opt) (*finder, *TerminalMock) {
	t.Helper()
	f, term := NewWithMockedTerminal()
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

	f, _ := NewWithMockedTerminal()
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

	// Same query must not force-reset to top; slot may point at a different Idx after re-sort.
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
				t.Fatalf("P1b matched != FindAll (-want +got):\n%s", diff)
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
		mustDiverge bool // FindAllMatched must differ from FindAll - catches length-only P1b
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

func TestFilter_sameTickQueryAppendAndItemGrowth(t *testing.T) {
	t.Parallel()

	base := []string{"apple", "apricot", "banana"}
	opt := defaultOption
	opt.query = "ap"
	f := initTestFinder(t, base, opt)

	grown := []string{"apple", "apricot", "banana", "apply"}
	f.updateItems(grown, allMatchedFor(grown))
	setInput(f, "app")
	f.filter()

	got := snapshotMatched(f)
	want := matching.FindAll("app", grown, matchOptsFrom(opt)...)
	if diff := cmp.Diff(want, got, matchedCmpOpts()); diff != "" {
		t.Fatalf("same-tick append != FindAll (-want +got):\n%s", diff)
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

func TestSyncHotReloadItems_growthFilterEqualsP1a(t *testing.T) {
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
		t.Fatalf("growth then filter != P1a full rescan (-want +got):\n%s", diff)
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
