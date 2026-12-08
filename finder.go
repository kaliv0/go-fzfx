// Package fzfx provides terminal user interfaces for fuzzy-finding.
//
// Note that, all functions are not goroutine-safe.
package fzfx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/mattn/go-runewidth"

	"github.com/kaliv0/go-fzfx/matching"
)

var (
	// ErrAbort is returned from Find* functions if there are no selections.
	ErrAbort = errors.New("abort")
	// ErrUnsupportedPlatform is returned when Find* runs on an unsupported OS.
	ErrUnsupportedPlatform = fmt.Errorf("go-fzfx requires Linux or macOS (running on %s)", runtime.GOOS)
	errEntered             = errors.New("entered")
)

type state struct {
	items      []string           // All item names.
	allMatched []matching.Matched // All items.
	matched    []matching.Matched // Matched items against the input.

	// x is the current index of the prompt line.
	x int
	// cursorX is the position of prompt line.
	// Note that cursorX is the actual width of input runes.
	cursorX int

	// The current index of filtered items (matched).
	// The initial value is 0.
	y int
	// cursorY is the position of item line.
	// Note that the max size of cursorY depends on max height.
	cursorY int

	input []rune

	// selections holds whether a key is selected or not. Each key is
	// an index of an item (Matched.Idx). Each value represents the position
	// which it is selected.
	selection map[int]int
	// selectionIdx holds the next index, which is used to a selection's value.
	selectionIdx int
}

type finder struct {
	term      terminal
	stateMu   sync.RWMutex
	state     state
	drawTimer *time.Timer
	eventCh   chan struct{}
	opt       *opt

	termEventsChan <-chan tcell.Event

	itemCountAtLastFilter int
	lastFilterInput       string

	// pendingCursorAdvance is a matched-index step queued on toward-end overscroll.
	// Applied once matched grows past pendingAdvanceAtCount (avoids cursor jumps when the
	// matched list changes without actually growing, e.g. due to app-level re-ranking or
	// other hot-reload updates).
	pendingCursorAdvance  int
	pendingAdvanceAtCount int

	previewCacheIdx    int
	previewCacheWidth  int
	previewCacheHeight int
	previewCacheText   string

	// syncUI is true when a mocked terminal is installed. Draw and event filter run inline.
	syncUI bool
}

func newFinder() *finder {
	return &finder{}
}

func (f *finder) initFinder(items []string, matched []matching.Matched, opt opt) error {
	if f.term == nil {
		switch runtime.GOOS {
		case "linux", "darwin":
		default:
			return ErrUnsupportedPlatform
		}
		screen, err := tcell.NewScreen()
		if err != nil {
			return fmt.Errorf("failed to new screen: %w", err)
		}
		f.term = screen
		if err := f.term.Init(); err != nil {
			return fmt.Errorf("failed to initialize screen: %w", err)
		}
		f.termEventsChan = f.term.EventQ()
	}

	f.opt = &opt
	f.state = state{}
	f.itemCountAtLastFilter = 0
	f.lastFilterInput = ""
	f.pendingCursorAdvance = 0
	f.pendingAdvanceAtCount = 0
	f.previewCacheIdx = 0
	f.previewCacheWidth = -1
	f.previewCacheHeight = -1
	f.previewCacheText = ""

	var cursorPositioned bool
	if opt.multi {
		f.state.selection = map[int]int{}
		f.state.selectionIdx = 1

		// Apply preselection
		for i := range items {
			if opt.preselected(i) {
				f.state.selection[i] = f.state.selectionIdx
				f.state.selectionIdx++
			}
		}
	} else {
		// In non-multi mode, set the cursor position to the first preselected item
		for i := range items {
			if opt.preselected(i) {
				cursorPositioned = true
				// Find the matched item index
				for j, m := range matched {
					if m.Idx == i {
						f.state.y = j
						f.state.cursorY = min(j, len(matched)-1)
						break
					}
				}
				break // Only use the first preselected item
			}
		}
	}

	f.state.items = items
	f.state.allMatched = matched
	// Copy so later in-place matched edits cannot corrupt allMatched.
	f.state.matched = append([]matching.Matched(nil), matched...)

	// If no preselected item is found and beginAtTop is true, set the cursor to the last item.
	// Clamp cursorY to the item band so the far-from-prompt row stays on screen.
	if !cursorPositioned && opt.beginAtTop && len(f.state.matched) > 0 {
		last := len(f.state.matched) - 1
		f.state.y = last
		_, height := f.term.Size()
		lay := newScreenLayout(height, len(opt.header) > 0, opt.promptPosition, opt.borderedLayout)
		if lay.maxCursorY < 0 {
			f.state.cursorY = 0
		} else {
			f.state.cursorY = min(last, lay.maxCursorY)
		}
	}

	if !f.syncUI {
		f.drawTimer = time.AfterFunc(0, func() {
			f.stateMu.Lock()
			f.drawLocked()
			f.drawPreviewLocked()
			f.stateMu.Unlock()
			f.term.Show()
		})
		f.drawTimer.Stop()
	}
	f.eventCh = make(chan struct{}, 30) // A large value

	if opt.query != "" {
		f.state.input = []rune(opt.query)
		f.state.cursorX = runewidth.StringWidth(opt.query)
		f.state.x = len(opt.query)
		f.filter()
	}

	return nil
}

// promptInputMaxWidth is the max StringWidth for the query line.
// Flat mode keeps the full-terminal budget. Bordered mode uses the prompt
// frame width when drawn, and stays flat when the prompt frame is skipped.
func promptInputMaxWidth(width, height int, o *opt, lay screenLayout) int {
	maxLineWidth := width - 2 - 1
	if o == nil || !o.borderedLayout {
		return maxLineWidth
	}
	if _, _, ok := lay.promptBoxY(height); !ok {
		return maxLineWidth
	}
	px0, px1 := promptBoxX(width)
	return px1 - px0 + 1 - 2 - 1 - 2
}

// truncateRunesToWidth keeps the longest prefix with per-rune width at most maxWidth.
// Negative maxWidth returns nil. Walks runes like cursorX - not grapheme Truncate.
func truncateRunesToWidth(input []rune, maxWidth int) []rune {
	if maxWidth < 0 {
		return nil
	}
	out := make([]rune, 0, len(input))
	w := 0
	for _, r := range input {
		rw := runewidth.RuneWidth(r)
		if w+rw > maxWidth {
			break
		}
		out = append(out, r)
		w += rw
	}
	return out
}

// inputFitsRune reports whether adding r keeps StringWidth at most maxWidth.
func inputFitsRune(input []rune, r rune, maxWidth int) bool {
	return runewidth.StringWidth(string(input))+runewidth.RuneWidth(r) <= maxWidth
}

// readKey reads a key input.
// It returns ErrAbort if esc, CTRL-C or CTRL-D keys are inputted,
// errEntered in case of enter key, and a context error when the passed
// context is cancelled.
func (f *finder) readKey(ctx context.Context) error {
	f.stateMu.RLock()
	prevInputLen := len(f.state.input)
	f.stateMu.RUnlock()
	defer func() {
		f.stateMu.RLock()
		currentInputLen := len(f.state.input)
		f.stateMu.RUnlock()
		if prevInputLen != currentInputLen {
			f.eventCh <- struct{}{}
		}
	}()

	var e tcell.Event

	select {
	case ee := <-f.termEventsChan:
		e = ee
	case <-ctx.Done():
		return ctx.Err()
	}

	f.stateMu.Lock()
	notify := false
	var q string
	var cursorIdx, matchCount int
	var moved bool
	defer func() {
		f.stateMu.Unlock()
		if notify {
			f.notifyCursor(q, cursorIdx, matchCount, moved)
		}
	}()

	_, screenHeight := f.term.Size()
	matchedLinesCount := len(f.state.matched)
	lay := newScreenLayout(screenHeight, len(f.opt.header) > 0, f.opt.promptPosition, f.opt.borderedLayout)
	pageScrollBy := lay.pageScrollBy
	snapCursor := func(didMove bool) {
		notify = true
		moved = didMove
		q = string(f.state.input)
		cursorIdx = f.state.y
		matchCount = len(f.state.matched)
	}
	moveAndSnap := func(screenDelta int) {
		prevY := f.state.y
		f.moveCursorScreen(screenDelta, matchedLinesCount, lay)
		didMove := f.state.y != prevY
		snapCursor(didMove)
		f.pendingCursorAdvance = 0
		f.pendingAdvanceAtCount = 0
		if didMove {
			return
		}
		step := screenDelta
		if lay.promptTop {
			step = -screenDelta
		}
		// Queue advance when the user pushes past the high matched bound.
		if step > 0 && matchedLinesCount > 0 && prevY == matchedLinesCount-1 {
			f.pendingCursorAdvance = step
			f.pendingAdvanceAtCount = matchedLinesCount
		}
	}

	if _, ok := e.(*tcell.EventResize); ok {
		f.term.Clear()

		width, height := f.term.Size()
		lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, f.opt.borderedLayout)
		if lay.maxCursorY >= 0 && f.state.cursorY > lay.maxCursorY {
			f.state.cursorY = lay.maxCursorY
		}

		maxLineWidth := promptInputMaxWidth(width, height, f.opt, lay)
		if maxLineWidth < 0 || runewidth.StringWidth(string(f.state.input)) > maxLineWidth {
			f.state.input = truncateRunesToWidth(f.state.input, maxLineWidth)
			f.state.x = len(f.state.input)
			f.state.cursorX = runewidth.StringWidth(string(f.state.input))
		}
		return nil
	}

	ek, ok := e.(*tcell.EventKey)
	if !ok {
		return nil
	}

	switch ek.Key() {
	case tcell.KeyEsc, tcell.KeyCtrlC, tcell.KeyCtrlD:
		return ErrAbort
	case tcell.KeyBackspace:
		if len(f.state.input) == 0 {
			return nil
		}
		if f.state.x == 0 {
			return nil
		}
		x := f.state.x
		f.state.cursorX -= runewidth.RuneWidth(f.state.input[x-1])
		f.state.x--
		f.state.input = append(f.state.input[:x-1], f.state.input[x:]...)
	case tcell.KeyDelete:
		if f.state.x == len(f.state.input) {
			return nil
		}
		x := f.state.x

		f.state.input = append(f.state.input[:x], f.state.input[x+1:]...)
	case tcell.KeyEnter:
		return errEntered
	case tcell.KeyLeft, tcell.KeyCtrlB:
		if f.state.x > 0 {
			f.state.cursorX -= runewidth.RuneWidth(f.state.input[f.state.x-1])
			f.state.x--
		}
	case tcell.KeyRight, tcell.KeyCtrlF:
		if f.state.x < len(f.state.input) {
			f.state.cursorX += runewidth.RuneWidth(f.state.input[f.state.x])
			f.state.x++
		}
	case tcell.KeyCtrlA, tcell.KeyHome:
		f.state.cursorX = 0
		f.state.x = 0
	case tcell.KeyCtrlE, tcell.KeyEnd:
		f.state.cursorX = runewidth.StringWidth(string(f.state.input))
		f.state.x = len(f.state.input)
	case tcell.KeyCtrlW:
		in := f.state.input[:f.state.x]
		inStr := string(in)
		pos := strings.LastIndex(strings.TrimRightFunc(inStr, unicode.IsSpace), " ")
		if pos == -1 {
			f.state.input = []rune{}
			f.state.cursorX = 0
			f.state.x = 0
			return nil
		}
		pos = utf8.RuneCountInString(inStr[:pos])
		newIn := f.state.input[:pos+1]
		f.state.input = newIn
		f.state.cursorX = runewidth.StringWidth(string(newIn))
		f.state.x = len(newIn)
	case tcell.KeyCtrlU:
		f.state.input = f.state.input[f.state.x:]
		f.state.cursorX = 0
		f.state.x = 0
	case tcell.KeyUp, tcell.KeyCtrlK, tcell.KeyCtrlP:
		moveAndSnap(1)
	case tcell.KeyDown, tcell.KeyCtrlJ, tcell.KeyCtrlN:
		moveAndSnap(-1)
	case tcell.KeyPgUp:
		moveAndSnap(pageScrollBy)
	case tcell.KeyPgDn:
		moveAndSnap(-pageScrollBy)
	case tcell.KeyTab:
		if !f.opt.multi {
			return nil
		}
		if matchedLinesCount == 0 {
			return nil
		}
		idx := f.state.matched[f.state.y].Idx
		if _, ok := f.state.selection[idx]; ok {
			delete(f.state.selection, idx)
		} else {
			f.state.selection[idx] = f.state.selectionIdx
			f.state.selectionIdx++
		}
		// Tab always steps toward near-prompt matched index, not screen direction.
		prevY, prevCursorY := f.state.y, f.state.cursorY
		if f.state.y > 0 {
			f.state.y--
		}
		if f.state.cursorY > 0 {
			f.state.cursorY--
		}
		if f.state.y != prevY || f.state.cursorY != prevCursorY {
			f.pendingCursorAdvance = 0
			f.pendingAdvanceAtCount = 0
			snapCursor(f.state.y != prevY)
		}
	case tcell.KeyRune:
		if ek.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
			return nil
		}
		r := rune(0)
		if s := ek.Str(); s != "" {
			r, _ = utf8.DecodeRuneInString(s)
		}
		if r == 0 {
			return nil
		}
		width, _ := f.term.Size()
		maxLineWidth := promptInputMaxWidth(width, screenHeight, f.opt, lay)
		if !inputFitsRune(f.state.input, r, maxLineWidth) {
			// Discard inputted rune.
			return nil
		}

		x := f.state.x
		f.state.input = append(f.state.input[:x], append([]rune{r}, f.state.input[x:]...)...)
		f.state.cursorX += runewidth.RuneWidth(r)
		f.state.x++
	default:
	}
	return nil
}

// moveCursorScreen moves selection by delta in screen direction.
// Positive delta is visually up. Prompt-top flips the matched-index step.
func (f *finder) moveCursorScreen(delta int, matchedLinesCount int, lay screenLayout) {
	if delta == 0 || matchedLinesCount == 0 {
		return
	}
	step := delta
	if lay.promptTop {
		step = -delta
	}
	if step > 0 {
		f.state.y += min(step, matchedLinesCount-1-f.state.y)
		maxCursorY := min(lay.maxCursorY, matchedLinesCount-1)
		if maxCursorY >= 0 {
			f.state.cursorY += min(step, maxCursorY-f.state.cursorY)
		}
		return
	}
	step = -step
	f.state.y -= min(step, f.state.y)
	f.state.cursorY -= min(step, f.state.cursorY)
}

func (f *finder) find(slice any, itemFunc func(i int) string, opts []Option) ([]int, error) {
	if itemFunc == nil {
		return nil, errors.New("itemFunc must not be nil")
	}

	opt := defaultOption
	for _, o := range opts {
		o(&opt)
	}

	rv := reflect.ValueOf(slice)
	if opt.hotReload && (rv.Kind() != reflect.Pointer || reflect.Indirect(rv).Kind() != reflect.Slice) {
		return nil, fmt.Errorf("the first argument must be a pointer to a slice, but got %T", slice)
	} else if !opt.hotReload && rv.Kind() != reflect.Slice {
		return nil, fmt.Errorf("the first argument must be a slice, but got %T", slice)
	}

	var (
		items   []string
		matched []matching.Matched
	)

	var parentContext context.Context
	if opt.context != nil {
		parentContext = opt.context
	} else {
		parentContext = context.Background()
	}

	ctx, cancel := context.WithCancel(parentContext)
	defer cancel()

	inited := make(chan struct{})
	if opt.hotReload && rv.Kind() == reflect.Pointer {
		opt.hotReloadLock.Lock()
		rvv := reflect.Indirect(rv)
		items, matched = makeItems(rvv.Len(), itemFunc)
		opt.hotReloadLock.Unlock()

		go func() {
			<-inited

			prev := len(items)
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(30 * time.Millisecond):
					opt.hotReloadLock.Lock()
					curr := rvv.Len()
					next, nextMatched, changed := syncHotReloadItems(items, prev, curr, itemFunc)
					opt.hotReloadLock.Unlock()
					if !changed {
						continue
					}
					f.updateItems(next, nextMatched)
					items = next
					prev = curr
				}
			}
		}()
	} else {
		items, matched = makeItems(rv.Len(), itemFunc)
	}

	if err := f.initFinder(items, matched, opt); err != nil {
		return nil, fmt.Errorf("failed to initialize the fuzzy finder: %w", err)
	}
	defer f.term.Fini()

	close(inited)

	if opt.selectOne && len(f.state.matched) == 1 {
		return []int{f.state.matched[0].Idx}, nil
	}

	if !f.syncUI {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-f.eventCh:
					f.filter()
					f.draw(0)
				}
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
			f.draw(10 * time.Millisecond)

			err := f.readKey(ctx)
			if f.syncUI {
				f.syncPendingFilter()
			}
			switch {
			case errors.Is(err, ErrAbort):
				return nil, ErrAbort
			case errors.Is(err, errEntered):
				return f.selectedIndices()
			case err != nil:
				return nil, fmt.Errorf("failed to read a key: %w", err)
			default:
			}
		}
	}
}

func (f *finder) selectedIndices() ([]int, error) {
	f.stateMu.RLock()
	defer f.stateMu.RUnlock()

	if len(f.state.matched) == 0 {
		return nil, ErrAbort
	}
	if f.opt.multi {
		if len(f.state.selection) == 0 {
			return []int{f.state.matched[f.state.y].Idx}, nil
		}
		poss, idxs := make([]int, 0, len(f.state.selection)), make([]int, 0, len(f.state.selection))
		for idx, pos := range f.state.selection {
			idxs = append(idxs, idx)
			poss = append(poss, pos)
		}
		sort.Slice(idxs, func(i, j int) bool {
			return poss[i] < poss[j]
		})
		return idxs, nil
	}
	return []int{f.state.matched[f.state.y].Idx}, nil
}

// Find displays a UI that provides fuzzy finding against the provided slice.
// The argument slice must be of a slice type. If not, Find returns
// an error. itemFunc is called by the length of slice. previewFunc is called
// when the cursor which points to the currently selected item is changed.
// If itemFunc is nil, Find returns an error.
//
// itemFunc receives an argument i, which is the index of the item currently
// selected.
//
// Find returns ErrAbort if a call to Find is finished with no selection.
func Find(slice any, itemFunc func(i int) string, opts ...Option) (int, error) {
	f := newFinder()
	return f.Find(slice, itemFunc, opts...)
}

func (f *finder) Find(slice any, itemFunc func(i int) string, opts ...Option) (int, error) {
	res, err := f.find(slice, itemFunc, opts)

	if err != nil {
		return 0, err
	}
	return res[0], err
}

// FindMulti is nearly the same as Find. The only difference from Find is that
// the user can select multiple items at once, by using the tab key.
func FindMulti(slice any, itemFunc func(i int) string, opts ...Option) ([]int, error) {
	f := newFinder()
	return f.FindMulti(slice, itemFunc, opts...)
}

func (f *finder) FindMulti(slice any, itemFunc func(i int) string, opts ...Option) ([]int, error) {
	opts = append(opts, withMulti())
	res, err := f.find(slice, itemFunc, opts)
	return res, err
}
