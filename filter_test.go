package fuzzyfinder

import (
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
	all := make([]matching.Matched, len(items))
	for i := range items {
		all[i] = matching.Matched{Idx: i}
	}
	return all
}

func initTestFinder(t *testing.T, items []string, opt opt) *finder {
	t.Helper()
	f, _ := NewWithMockedTerminal()
	if err := f.initFinder(append([]string(nil), items...), allMatchedFor(items), opt); err != nil {
		t.Fatalf("initFinder: %v", err)
	}
	return f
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
	for i := 0; i < 40; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			f.filter()
		}()
		go func(n int) {
			defer wg.Done()
			grown := make([]string, 0, len(base)+n)
			grown = append(grown, base...)
			for j := 0; j < n; j++ {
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
		t.Fatalf("fuzzyfinder MatchStrategy iota diverged from matching - fuzzy=%d/%d exact=%d/%d",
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
