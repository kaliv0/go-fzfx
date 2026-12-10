package fzfx

import (
	"maps"
	"slices"
	"strings"

	"github.com/kaliv0/go-fzfx/matching"
)

func (f *finder) updateItems(items []string, allMatched []matching.Matched) {
	f.stateMu.Lock()
	f.state.items = items
	f.state.allMatched = allMatched

	// Apply preselection to any new items
	if f.opt.multi {
		for i := range items {
			// Check if this item is not already in the selection and should be preselected
			if _, exists := f.state.selection[i]; !exists && f.opt.preselected(i) {
				f.state.selection[i] = f.state.selectionIdx
				f.state.selectionIdx++
			}
		}
	}

	n := len(items)
	// Clamp so append-only refilter will not treat a pruned prefix as fully scored past n.
	if f.itemCountAtLastFilter > n {
		f.itemCountAtLastFilter = n
	}
	// Clone before delete - filter may still read the prior matched backing unlocked.
	if slices.ContainsFunc(f.state.matched, func(m matching.Matched) bool { return m.Idx >= n }) {
		f.state.matched = slices.DeleteFunc(slices.Clone(f.state.matched), func(m matching.Matched) bool {
			return m.Idx >= n
		})
	}
	if len(f.state.matched) == 0 {
		f.state.y = 0
		f.state.cursorY = 0
	} else {
		last := len(f.state.matched) - 1
		f.state.y = min(f.state.y, last)
		f.state.cursorY = min(min(f.state.cursorY, last), f.state.y)
	}
	if f.opt.multi {
		maps.DeleteFunc(f.state.selection, func(idx, _ int) bool {
			return idx >= n
		})
	}

	f.stateMu.Unlock()
	f.requestRefilter()
}

// requestRefilter queues a refilter without blocking. A full queue already holds
// pending refilters, and each one reads the latest state, so dropping is safe.
func (f *finder) requestRefilter() {
	select {
	case f.eventCh <- struct{}{}:
	default:
		// Queue full -> drop instead of blocking, a queued refilter already covers this change.
	}
}

func (f *finder) notifyFilter(query string, matchCount int) {
	if f.opt == nil || f.opt.onFilter == nil {
		return
	}
	f.opt.onFilter(query, matchCount)
}

func (f *finder) notifyCursor(query string, cursorIndex, matchCount int, moved bool) {
	if f.opt == nil || f.opt.onCursor == nil {
		return
	}
	f.opt.onCursor(query, cursorIndex, matchCount, moved)
}

// sameItems reports whether a and b share length and, when non-empty, backing array.
func sameItems(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	return &a[0] == &b[0]
}

func makeMatched(n int) []matching.Matched {
	matched := make([]matching.Matched, n)
	for i := range n {
		matched[i] = matching.Matched{Idx: i}
	}
	return matched
}

func makeItems(sliceLen int, itemFunc func(int) string) ([]string, []matching.Matched) {
	items := make([]string, sliceLen)
	for i := range sliceLen {
		items[i] = itemFunc(i)
	}
	return items, makeMatched(sliceLen)
}

// syncHotReloadItems builds fresh items and allMatched for curr.
// Growth copies cached item strings for the prefix and calls itemFunc only for the suffix.
// Shrink rebuilds via itemFunc. Equal length is a no-op.
func syncHotReloadItems(cached []string, prev, curr int, itemFunc func(int) string) ([]string, []matching.Matched, bool) {
	if curr == prev {
		return nil, nil, false
	}
	if curr < prev {
		items, matched := makeItems(curr, itemFunc)
		return items, matched, true
	}
	items := make([]string, curr)
	copy(items, cached[:prev])
	for i := prev; i < curr; i++ {
		items[i] = itemFunc(i)
	}
	return items, makeMatched(curr), true
}

func (f *finder) filter() {
	f.stateMu.RLock()
	input := string(f.state.input)
	items := f.state.items
	prevMatched := f.state.matched
	allMatched := f.state.allMatched
	itemCountAtLast := f.itemCountAtLastFilter
	lastInput := f.lastFilterInput
	mode := matching.Mode(f.opt.mode)
	strategy := matching.MatchStrategy(f.opt.matchStrategy)
	f.stateMu.RUnlock()

	// Scoring runs without holding stateMu - FindAll may take a long time.
	var matchedItems []matching.Matched
	scoredLen := len(items)
	matchOpts := []matching.Option{matching.WithMode(mode), matching.WithMatchStrategy(strategy)}
	switch {
	case len(input) == 0:
		// Copy - matched must not share backing with allMatched.
		matchedItems = append([]matching.Matched(nil), allMatched...)
	case input == lastInput && len(items) > itemCountAtLast:
		suffix := matching.FindAllFrom(input, items, itemCountAtLast, matchOpts...)
		matchedItems = matching.MergeMatched(prevMatched, suffix)
	case lastInput != "" && strings.HasPrefix(input, lastInput) && len(input) > len(lastInput) && len(items) == itemCountAtLast:
		matchedItems = matching.FindAllMatched(input, items, prevMatched, matchOpts...)
	case lastInput != "" && strings.HasPrefix(input, lastInput) && len(input) > len(lastInput) && len(items) > itemCountAtLast:
		narrowed := matching.FindAllMatched(input, items, prevMatched, matchOpts...)
		suffix := matching.FindAllFrom(input, items, itemCountAtLast, matchOpts...)
		matchedItems = matching.MergeMatched(narrowed, suffix)
	default:
		matchedItems = matching.FindAll(input, items, matchOpts...)
	}

	f.stateMu.Lock()
	n := 0
	notify := false
	defer func() {
		f.stateMu.Unlock()
		if notify {
			f.notifyFilter(input, n)
		}
	}()

	// Drop stale scores if items or input changed while unlocked.
	if string(f.state.input) != input || !sameItems(f.state.items, items) {
		return
	}
	notify = true

	queryChanged := input != lastInput
	f.state.matched = matchedItems
	f.itemCountAtLastFilter = scoredLen
	f.lastFilterInput = input
	// Invalidate preview cache so the next draw refetches text for the current selection.
	f.previewCacheWidth = -1

	if len(f.state.matched) == 0 {
		f.state.cursorY = 0
		f.state.y = 0
		f.pendingCursorAdvance = 0
		f.pendingAdvanceAtCount = 0
		return
	}

	// Single-select - move cursor to the first preselected item still in matched.
	if !f.opt.multi {
		for i, m := range f.state.matched {
			if f.opt.preselected(m.Idx) {
				f.state.y = i
				f.state.cursorY = min(i, len(f.state.matched)-1)
				f.pendingCursorAdvance = 0
				f.pendingAdvanceAtCount = 0
				n = len(f.state.matched)
				return
			}
		}
	}

	switch {
	case queryChanged:
		// Fresh query - selection starts at the top of the new match list.
		f.state.y = 0
		f.state.cursorY = 0
		f.pendingCursorAdvance = 0
		f.pendingAdvanceAtCount = 0
	case f.state.cursorY >= len(f.state.matched):
		f.state.cursorY = len(f.state.matched) - 1
		f.state.y = len(f.state.matched) - 1
	case f.state.y >= len(f.state.matched):
		f.state.y = len(f.state.matched) - 1
	default:
	}

	// Honor toward-end overscroll once hot-reload append grows the match list.
	if f.pendingCursorAdvance > 0 && len(f.state.matched) > f.pendingAdvanceAtCount {
		last := len(f.state.matched) - 1
		if f.state.y < last {
			adv := min(f.pendingCursorAdvance, last-f.state.y)
			f.state.y += adv
			_, height := f.term.Size()
			lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, f.opt.borderedLayout)
			maxCursorY := min(lay.maxCursorY, last)
			if maxCursorY >= 0 {
				f.state.cursorY += min(adv, maxCursorY-f.state.cursorY)
			}
		}
		f.pendingCursorAdvance = 0
		f.pendingAdvanceAtCount = 0
	}

	n = len(f.state.matched)
}

func (f *finder) syncPendingFilter() {
	for {
		select {
		case <-f.eventCh:
			f.filter()
			f.draw(0)
		default:
			return
		}
	}
}
