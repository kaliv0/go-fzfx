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
	snap := f.filterSnapshot()
	// Scoring runs without holding stateMu - FindAll may take a long time.
	matched := scoreMatches(snap)

	f.stateMu.Lock()
	applied := f.applyMatchesLocked(snap, matched)
	n := len(f.state.matched)
	f.stateMu.Unlock()

	if applied {
		f.notifyFilter(snap.input, n)
	}
}

// filterSnapshot is the state a filter pass scores against.
type filterSnapshot struct {
	input           string
	lastInput       string
	items           []string
	prevMatched     []matching.Matched
	allMatched      []matching.Matched
	itemCountAtLast int
	opts            []matching.Option
}

func (f *finder) filterSnapshot() filterSnapshot {
	f.stateMu.RLock()
	defer f.stateMu.RUnlock()
	return filterSnapshot{
		input:           string(f.state.input),
		lastInput:       f.lastFilterInput,
		items:           f.state.items,
		prevMatched:     f.state.matched,
		allMatched:      f.state.allMatched,
		itemCountAtLast: f.itemCountAtLastFilter,
		opts: []matching.Option{
			matching.WithMode(matching.Mode(f.opt.mode)),
			matching.WithMatchStrategy(matching.MatchStrategy(f.opt.matchStrategy)),
		},
	}
}

// scoreMatches scores the snapshot, reusing the previous pass when only items were appended or the query grew.
func scoreMatches(s filterSnapshot) []matching.Matched {
	grown := len(s.items) > s.itemCountAtLast
	narrowed := s.lastInput != "" && len(s.input) > len(s.lastInput) && strings.HasPrefix(s.input, s.lastInput)
	switch {
	case s.input == "":
		// Copy - matched must not share backing with allMatched.
		return append([]matching.Matched(nil), s.allMatched...)
	case s.input == s.lastInput && grown:
		suffix := matching.FindAllFrom(s.input, s.items, s.itemCountAtLast, s.opts...)
		return matching.MergeMatched(s.prevMatched, suffix)
	case narrowed && len(s.items) == s.itemCountAtLast:
		return matching.FindAllMatched(s.input, s.items, s.prevMatched, s.opts...)
	case narrowed && grown:
		narrowedMatched := matching.FindAllMatched(s.input, s.items, s.prevMatched, s.opts...)
		suffix := matching.FindAllFrom(s.input, s.items, s.itemCountAtLast, s.opts...)
		return matching.MergeMatched(narrowedMatched, suffix)
	default:
		return matching.FindAll(s.input, s.items, s.opts...)
	}
}

// applyMatchesLocked stores matched unless items or input changed while scoring.
func (f *finder) applyMatchesLocked(s filterSnapshot, matched []matching.Matched) bool {
	if string(f.state.input) != s.input || !sameItems(f.state.items, s.items) {
		return false
	}
	f.state.matched = matched
	f.itemCountAtLastFilter = len(s.items)
	f.lastFilterInput = s.input
	// Invalidate preview cache so the next draw refetches text for the current selection.
	f.previewCacheWidth = -1
	f.placeCursorLocked(s.input != s.lastInput)
	return true
}

// placeCursorLocked keeps the cursor valid for the new match list.
func (f *finder) placeCursorLocked(queryChanged bool) {
	count := len(f.state.matched)
	if count == 0 {
		f.state.cursorY = 0
		f.state.y = 0
		f.clearPendingAdvanceLocked()
		return
	}

	// Single-select - move cursor to the first preselected item still in matched.
	if !f.opt.multi {
		if i := slices.IndexFunc(f.state.matched, func(m matching.Matched) bool { return f.opt.preselected(m.Idx) }); i >= 0 {
			f.state.y = i
			f.state.cursorY = i
			f.clearPendingAdvanceLocked()
			return
		}
	}

	switch {
	case queryChanged:
		// Fresh query - selection starts at the top of the new match list.
		f.state.y = 0
		f.state.cursorY = 0
		f.clearPendingAdvanceLocked()
	case f.state.cursorY >= count:
		f.state.cursorY = count - 1
		f.state.y = count - 1
	case f.state.y >= count:
		f.state.y = count - 1
	}
	f.applyPendingAdvanceLocked()
}

// applyPendingAdvanceLocked honors toward-end overscroll once hot-reload append grows the match list.
func (f *finder) applyPendingAdvanceLocked() {
	if f.pendingCursorAdvance <= 0 || len(f.state.matched) <= f.pendingAdvanceAtCount {
		return
	}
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
	f.clearPendingAdvanceLocked()
}

func (f *finder) clearPendingAdvanceLocked() {
	f.pendingCursorAdvance = 0
	f.pendingAdvanceAtCount = 0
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
