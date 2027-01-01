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
	"slices"
	"sort"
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

const (
	keyDrawDelay      = 10 * time.Millisecond // groups the redraws of fast key presses
	hotReloadInterval = 30 * time.Millisecond

	// Limits for restoring the terminal after a panic.
	panicLockWait    = 100 * time.Millisecond
	panicDrainTime   = 200 * time.Millisecond
	panicRestoreWait = time.Second // includes panicDrainTime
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

	// y is the current index into matched, the filtered items.
	// The initial value is 0.
	y int
	// cursorY is the position of item line.
	// Note that the max size of cursorY depends on max height.
	cursorY int

	input []rune

	// selection maps the index of each selected item - Matched.Idx - to the
	// order in which it was selected.
	selection map[int]int
	// selectionIdx is the order value for the next selection.
	selectionIdx int
}

// pasteState tracks an in-progress bracketed paste.
type pasteState struct {
	active   bool
	inserted bool // this paste has inserted at least one rune
	sep      bool // a line break or tab is waiting to become a single space
}

type finder struct {
	term      terminal
	stateMu   sync.RWMutex
	state     state
	drawTimer *time.Timer
	eventCh   chan struct{}
	// filterDone is signaled after each pass of the filter loop.
	filterDone chan struct{}
	opt        *opt

	termEventsChan <-chan tcell.Event
	// keptEvents arrived while awaitFilter was waiting. readKey takes them first.
	keptEvents []tcell.Event

	itemCountAtLastFilter int
	lastFilterInput       string

	// pendingCursorAdvance is a matched-index step queued on toward-end overscroll.
	// Applied once matched grows past pendingAdvanceAtCount. This avoids cursor jumps when the
	// matched list changes without actually growing, for example after app-level re-ranking or
	// other hot-reload updates.
	pendingCursorAdvance  int
	pendingAdvanceAtCount int

	previewCacheIdx    int
	previewCacheWidth  int
	previewCacheHeight int
	previewCacheText   string

	paste pasteState

	// closed is set under stateMu when the session ends. A draw timer that fires
	// after that must not touch the screen, which Fini has already torn down.
	closed bool

	// syncUI is true when a mocked terminal is installed. Draw and event filter run inline.
	syncUI bool
}

func (f *finder) initFinder(items []string, matched []matching.Matched, opt opt) error {
	if f.term == nil {
		if err := f.openTerminal(); err != nil {
			return err
		}
	}
	defer f.restoreOnPanic()
	// Bracketed paste lets pasted line breaks and Esc be told apart from real key presses.
	f.term.EnablePaste()

	f.opt = &opt
	f.state = state{
		items:      items,
		allMatched: matched,
		// Copy so later in-place matched edits cannot corrupt allMatched.
		matched: append([]matching.Matched(nil), matched...),
	}
	f.itemCountAtLastFilter = 0
	f.lastFilterInput = ""
	f.clearPendingAdvanceLocked()
	f.previewCacheIdx = 0
	f.previewCacheWidth = -1
	f.previewCacheHeight = -1
	f.previewCacheText = ""
	f.paste = pasteState{}
	f.closed = false

	if !f.applyPreselection() && opt.beginAtTop {
		f.moveCursorToFarEnd()
	}

	f.eventCh = make(chan struct{}, 30) // A large value
	f.filterDone = make(chan struct{}, 1)
	f.keptEvents = nil

	if opt.query != "" {
		f.state.input = []rune(opt.query)
		f.state.cursorX = runewidth.StringWidth(opt.query)
		f.state.x = len(f.state.input)
		f.filter()
	}

	// Last, because the timer may draw once before it is stopped.
	if !f.syncUI {
		f.drawTimer = f.newDrawTimer()
	}

	return nil
}

// openTerminal creates and initializes the tcell screen.
func (f *finder) openTerminal() error {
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
	return nil
}

// applyPreselection selects preselected items, or puts the single-select cursor on the first one.
func (f *finder) applyPreselection() (cursorPositioned bool) {
	s := &f.state
	if f.opt.multi {
		s.selection = map[int]int{}
		s.selectionIdx = 1
		for i := range s.items {
			if f.opt.preselected(i) {
				s.selection[i] = s.selectionIdx
				s.selectionIdx++
			}
		}
		return false
	}

	for i := range s.items {
		if !f.opt.preselected(i) {
			continue
		}
		if j := slices.IndexFunc(s.matched, func(m matching.Matched) bool { return m.Idx == i }); j >= 0 {
			s.y = j
			s.cursorY = j
		}
		return true
	}
	return false
}

// moveCursorToFarEnd puts the cursor on the last match, keeping its row on screen.
func (f *finder) moveCursorToFarEnd() {
	if len(f.state.matched) == 0 {
		return
	}
	last := len(f.state.matched) - 1
	f.state.y = last
	_, height := f.term.Size()
	lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, f.opt.borderedLayout)
	f.state.cursorY = max(0, min(last, lay.maxCursorY))
}

// newDrawTimer returns a stopped timer that redraws the screen when reset.
func (f *finder) newDrawTimer() *time.Timer {
	t := time.AfterFunc(0, f.paint)
	t.Stop()
	return t
}

// paint draws the screen unless the session has ended.
func (f *finder) paint() {
	defer f.restoreOnPanic()
	f.stateMu.Lock()
	if f.closed {
		f.stateMu.Unlock()
		return
	}
	f.drawLocked()
	f.drawPreviewLocked()
	f.stateMu.Unlock()
	f.term.Show()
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
	var e tcell.Event
	if len(f.keptEvents) > 0 {
		e, f.keptEvents = f.keptEvents[0], f.keptEvents[1:]
	} else {
		select {
		case e = <-f.termEventsChan:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if f.usesMatches(e) {
		if err := f.awaitFilter(ctx); err != nil {
			return err
		}
	}

	f.stateMu.Lock()
	prevInput := string(f.state.input)
	if f.paste.active {
		// A paste refilters once, at its end. Hot reload may have filtered a part of it, so compare with the last pass.
		prevInput = f.lastFilterInput
	}
	cursor, err := f.handleEventLocked(e)
	refilter := !f.paste.active && string(f.state.input) != prevInput
	f.stateMu.Unlock()

	if cursor != nil {
		f.notifyCursor(cursor.query, cursor.index, cursor.matchCount, cursor.moved)
	}
	if refilter {
		f.requestRefilter()
	}
	return err
}

// usesMatches reports whether e acts on the match list, so the list must belong to the current query.
func (f *finder) usesMatches(e tcell.Event) bool {
	ek, ok := e.(*tcell.EventKey)
	if !ok || f.paste.active {
		return false
	}
	return ek.Key() == tcell.KeyEnter || f.opt.multi && ek.Key() == tcell.KeyTab
}

// awaitFilter waits until the matches belong to the current query.
// Cancel keys return ErrAbort at once. Other events are kept for readKey.
func (f *finder) awaitFilter(ctx context.Context) error {
	if f.syncUI {
		return nil
	}
	for f.queryOutdated() {
		select {
		case <-f.filterDone:
		case e := <-f.termEventsChan:
			if f.cancelsWait(e) {
				return ErrAbort
			}
			f.keptEvents = append(f.keptEvents, e)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// cancelsWait reports whether e is a cancel key. In pasted text only Ctrl-C is one.
func (f *finder) cancelsWait(e tcell.Event) bool {
	ek, ok := e.(*tcell.EventKey)
	if !ok {
		return false
	}
	switch ek.Key() {
	case tcell.KeyCtrlC:
		return true
	case tcell.KeyEsc, tcell.KeyCtrlD:
		for _, kept := range slices.Backward(f.keptEvents) {
			if p, ok := kept.(*tcell.EventPaste); ok {
				return p.End()
			}
		}
		return true
	}
	return false
}

// cursorMove is a cursor step to report via WithOnCursor once stateMu is released.
type cursorMove struct {
	query      string
	index      int
	matchCount int
	moved      bool
}

// handleEventLocked applies e to the finder state. Caller holds stateMu.
// It returns the cursor move to report, if any, and ErrAbort or errEntered
// for keys that end the session.
func (f *finder) handleEventLocked(e tcell.Event) (*cursorMove, error) {
	switch ev := e.(type) {
	case *tcell.EventResize:
		f.handleResizeLocked()
	case *tcell.EventPaste:
		f.handlePasteMarkerLocked(ev)
	case *tcell.EventKey:
		return f.handleKeyLocked(ev)
	}
	return nil, nil
}

// handlePasteMarkerLocked starts or ends a bracketed paste.
func (f *finder) handlePasteMarkerLocked(ev *tcell.EventPaste) {
	if ev.End() {
		f.paste.active = false
		return
	}
	if !f.paste.active {
		f.paste = pasteState{active: true}
	}
}

// pasteKeyLocked inserts pasted text. Runs of line breaks and tabs between pasted
// words become one space, so a paste can never submit, toggle or cancel. Other
// control keys are dropped. Ctrl-C still cancels, as a way out if the terminal
// never sends the paste end marker.
func (f *finder) pasteKeyLocked(ek *tcell.EventKey, lay screenLayout) error {
	switch ek.Key() {
	case tcell.KeyCtrlC:
		return ErrAbort
	case tcell.KeyEnter, tcell.KeyCtrlJ, tcell.KeyTab:
		f.paste.sep = f.paste.inserted
	case tcell.KeyRune:
		r := typedRune(ek)
		if r == 0 {
			return nil
		}
		if f.paste.sep {
			f.insertRuneLocked(' ', lay)
			f.paste.sep = false
		}
		f.insertRuneLocked(r, lay)
		f.paste.inserted = true
	}
	return nil
}

// handleResizeLocked clamps the cursor row and prompt input to the new screen size.
func (f *finder) handleResizeLocked() {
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
}

func (f *finder) handleKeyLocked(ek *tcell.EventKey) (*cursorMove, error) {
	_, height := f.term.Size()
	lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, f.opt.borderedLayout)

	if f.paste.active {
		return nil, f.pasteKeyLocked(ek, lay)
	}
	if f.editWordLocked(ek) {
		return nil, nil
	}

	switch ek.Key() {
	case tcell.KeyEsc, tcell.KeyCtrlC, tcell.KeyCtrlD:
		return nil, ErrAbort
	case tcell.KeyEnter:
		return nil, errEntered
	case tcell.KeyUp, tcell.KeyCtrlP:
		return f.moveCursorLocked(1, lay), nil
	case tcell.KeyDown, tcell.KeyCtrlN:
		return f.moveCursorLocked(-1, lay), nil
	case tcell.KeyPgUp:
		return f.moveCursorLocked(lay.pageScrollBy, lay), nil
	case tcell.KeyPgDn:
		return f.moveCursorLocked(-lay.pageScrollBy, lay), nil
	case tcell.KeyTab:
		f.toggleSelectionLocked()
	case tcell.KeyRune:
		if r := typedRune(ek); r != 0 {
			f.insertRuneLocked(r, lay)
		}
	default:
		f.editInputLocked(ek.Key())
	}
	return nil, nil
}

// moveCursorLocked moves the cursor by screenDelta rows and returns the move to report.
// Pushing past the last match queues a pending advance, applied once the list grows.
func (f *finder) moveCursorLocked(screenDelta int, lay screenLayout) *cursorMove {
	matchedLinesCount := len(f.state.matched)
	prevY := f.state.y
	f.moveCursorScreen(screenDelta, matchedLinesCount, lay)
	moved := f.state.y != prevY

	f.clearPendingAdvanceLocked()
	if !moved {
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

	return &cursorMove{
		query:      string(f.state.input),
		index:      f.state.y,
		matchCount: len(f.state.matched),
		moved:      moved,
	}
}

// toggleSelectionLocked flips the selection of the item under the cursor. Multi mode only.
func (f *finder) toggleSelectionLocked() {
	if !f.opt.multi || len(f.state.matched) == 0 {
		return
	}
	idx := f.state.matched[f.state.y].Idx
	if _, ok := f.state.selection[idx]; ok {
		delete(f.state.selection, idx)
		return
	}
	f.state.selection[idx] = f.state.selectionIdx
	f.state.selectionIdx++
}

// typedRune returns the character a rune key event types, or 0 when it types
// nothing - no text, or Ctrl or Alt held.
func typedRune(ek *tcell.EventKey) rune {
	if ek.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(ek.Str())
	if r == utf8.RuneError {
		return 0
	}
	return r
}

// insertRuneLocked inserts r at the prompt cursor if it fits the prompt width.
func (f *finder) insertRuneLocked(r rune, lay screenLayout) {
	width, height := f.term.Size()
	if !inputFitsRune(f.state.input, r, promptInputMaxWidth(width, height, f.opt, lay)) {
		return
	}

	x := f.state.x
	f.state.input = append(f.state.input[:x], append([]rune{r}, f.state.input[x:]...)...)
	f.state.cursorX += runewidth.RuneWidth(r)
	f.state.x++
}

// editInputLocked applies prompt-editing keys. Other keys are ignored.
func (f *finder) editInputLocked(key tcell.Key) {
	s := &f.state
	switch key {
	case tcell.KeyBackspace:
		if s.x == 0 {
			return
		}
		x := s.x
		s.cursorX -= runewidth.RuneWidth(s.input[x-1])
		s.x--
		s.input = append(s.input[:x-1], s.input[x:]...)
	case tcell.KeyDelete:
		if s.x == len(s.input) {
			return
		}
		s.input = append(s.input[:s.x], s.input[s.x+1:]...)
	case tcell.KeyLeft, tcell.KeyCtrlB:
		if s.x > 0 {
			s.cursorX -= runewidth.RuneWidth(s.input[s.x-1])
			s.x--
		}
	case tcell.KeyRight, tcell.KeyCtrlF:
		if s.x < len(s.input) {
			s.cursorX += runewidth.RuneWidth(s.input[s.x])
			s.x++
		}
	case tcell.KeyCtrlA, tcell.KeyHome:
		s.cursorX = 0
		s.x = 0
	case tcell.KeyCtrlE, tcell.KeyEnd:
		s.cursorX = runewidth.StringWidth(string(s.input))
		s.x = len(s.input)
	case tcell.KeyCtrlW:
		f.deleteWordLocked()
	case tcell.KeyCtrlU:
		f.deleteInputLocked(0, s.x)
	case tcell.KeyCtrlK:
		s.input = s.input[:s.x]
	}
}

// editWordLocked handles word-wise editing keys and reports whether ek was one.
// Words are runs of non-space runes, the same rule Ctrl-W uses.
func (f *finder) editWordLocked(ek *tcell.EventKey) bool {
	s := &f.state
	alt := ek.Modifiers()&tcell.ModAlt != 0
	ctrlOrAlt := ek.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0
	altRune := func(r string) bool { return alt && ek.Key() == tcell.KeyRune && ek.Str() == r }

	switch {
	case ek.Key() == tcell.KeyLeft && ctrlOrAlt, altRune("b"):
		f.setInputXLocked(wordStartBefore(s.input, s.x))
	case ek.Key() == tcell.KeyRight && ctrlOrAlt, altRune("f"):
		f.setInputXLocked(wordEndAfter(s.input, s.x))
	case ek.Key() == tcell.KeyBackspace && alt:
		f.deleteWordLocked()
	case altRune("d"):
		f.deleteInputLocked(s.x, wordEndAfter(s.input, s.x))
	default:
		return false
	}
	return true
}

// deleteWordLocked handles Ctrl-W and Alt-Backspace. It deletes the word before
// the cursor plus any spaces up to the cursor, and keeps the text after it.
func (f *finder) deleteWordLocked() {
	f.deleteInputLocked(wordStartBefore(f.state.input, f.state.x), f.state.x)
}

// deleteInputLocked removes the input runes from index from up to, but not including, index to.
// The prompt cursor moves to from.
func (f *finder) deleteInputLocked(from, to int) {
	s := &f.state
	s.input = append(s.input[:from], s.input[to:]...)
	f.setInputXLocked(from)
}

// setInputXLocked moves the prompt cursor to rune index x.
func (f *finder) setInputXLocked(x int) {
	f.state.x = x
	f.state.cursorX = runewidth.StringWidth(string(f.state.input[:x]))
}

// wordStartBefore returns the index where the word before x starts,
// skipping any spaces directly left of x first.
func wordStartBefore(in []rune, x int) int {
	for x > 0 && unicode.IsSpace(in[x-1]) {
		x--
	}
	for x > 0 && !unicode.IsSpace(in[x-1]) {
		x--
	}
	return x
}

// wordEndAfter returns the index just past the word after x,
// skipping any spaces directly right of x first.
func wordEndAfter(in []rune, x int) int {
	for x < len(in) && unicode.IsSpace(in[x]) {
		x++
	}
	for x < len(in) && !unicode.IsSpace(in[x]) {
		x++
	}
	return x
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

	rv, err := sliceValue(slice, opt.hotReload)
	if err != nil {
		return nil, err
	}

	parent := opt.context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	// Runs after cancel, so that no callback runs after the session.
	defer wg.Wait()
	defer cancel()

	var (
		items   []string
		matched []matching.Matched
	)
	inited := make(chan struct{})
	if opt.hotReload {
		opt.hotReloadLock.Lock()
		items, matched = makeItems(rv.Len(), itemFunc)
		opt.hotReloadLock.Unlock()
		wg.Go(func() { f.pollHotReload(ctx, inited, rv, items, itemFunc, opt.hotReloadLock) })
	} else {
		items, matched = makeItems(rv.Len(), itemFunc)
	}

	if err := f.initFinder(items, matched, opt); err != nil {
		return nil, fmt.Errorf("failed to initialize the fuzzy finder: %w", err)
	}
	defer f.close()

	close(inited)

	if opt.selectOne && len(f.state.matched) == 1 {
		return []int{f.state.matched[0].Idx}, nil
	}

	if !f.syncUI {
		wg.Go(func() { f.runFilterLoop(ctx) })
	}
	return f.runKeyLoop(ctx)
}

// sliceValue returns the slice to read items from. Hot reload needs a pointer to a slice.
func sliceValue(slice any, hotReload bool) (reflect.Value, error) {
	rv := reflect.ValueOf(slice)
	if hotReload {
		if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Slice {
			return reflect.Value{}, fmt.Errorf("the first argument must be a pointer to a slice, but got %T", slice)
		}
		return rv.Elem(), nil
	}
	if rv.Kind() != reflect.Slice {
		return reflect.Value{}, fmt.Errorf("the first argument must be a slice, but got %T", slice)
	}
	return rv, nil
}

// pollHotReload syncs items with the caller slice every hotReloadInterval until ctx ends.
func (f *finder) pollHotReload(ctx context.Context, inited <-chan struct{}, rv reflect.Value, items []string, itemFunc func(int) string, lock sync.Locker) {
	defer f.restoreOnPanic()
	select {
	case <-inited:
	case <-ctx.Done():
		return
	}

	prev := len(items)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(hotReloadInterval):
			lock.Lock()
			curr := rv.Len()
			next, nextMatched, changed := syncHotReloadItems(items, prev, curr, itemFunc)
			lock.Unlock()
			if !changed {
				continue
			}
			f.updateItems(next, nextMatched)
			items, prev = next, curr
		}
	}
}

// runFilterLoop refilters and redraws on each request until ctx ends.
func (f *finder) runFilterLoop(ctx context.Context) {
	defer f.restoreOnPanic()
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.eventCh:
			// select picks randomly when both are ready.
			if ctx.Err() != nil {
				return
			}
			f.filter()
			select {
			case f.filterDone <- struct{}{}:
			default:
			}
			f.draw(0)
		}
	}
}

// runKeyLoop handles key events until the user accepts or aborts, or ctx ends.
func (f *finder) runKeyLoop(ctx context.Context) ([]int, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f.draw(keyDrawDelay)

		err := f.readKey(ctx)
		if f.syncUI {
			f.syncPendingFilter()
		}
		switch {
		case err == nil:
		case errors.Is(err, ErrAbort):
			return nil, ErrAbort
		case errors.Is(err, errEntered):
			return f.selectedIndices()
		default:
			return nil, fmt.Errorf("failed to read a key: %w", err)
		}
	}
}

// queryOutdated reports whether the matches belong to an older query.
func (f *finder) queryOutdated() bool {
	f.stateMu.RLock()
	defer f.stateMu.RUnlock()
	return string(f.state.input) != f.lastFilterInput
}

// close ends the session. It stops pending draws, then restores the terminal.
// Taking stateMu waits for a draw already in progress to finish.
func (f *finder) close() {
	f.stateMu.Lock()
	f.closed = true
	f.stateMu.Unlock()
	if f.drawTimer != nil {
		f.drawTimer.Stop()
	}
	f.term.Fini()
}

// restoreOnPanic restores the terminal if the calling goroutine panics, then lets the panic go on.
// It must be deferred directly.
func (f *finder) restoreOnPanic() {
	r := recover()
	if r == nil {
		return
	}
	// Holding stateMu stops all drawing. The wait is short because this goroutine may hold it already.
	for deadline := time.Now().Add(panicLockWait); !f.stateMu.TryLock() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	done := make(chan struct{})
	go func() {
		// Fini blocks forever if tcell's event queues are full, so empty them first.
		for open, end := true, time.After(panicDrainTime); open; {
			select {
			case _, open = <-f.termEventsChan:
			case <-end:
				open = false
			}
		}
		f.term.Fini()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(panicRestoreWait):
	}
	panic(r)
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

// Find opens a fuzzy-finder UI over slice and returns the selected index.
// slice must be a slice type or Find returns an error.
// itemFunc maps each index to the list label. A nil itemFunc returns an error.
// Returns ErrAbort when the session ends with no selection.
func Find(slice any, itemFunc func(i int) string, opts ...Option) (int, error) {
	f := &finder{}
	return f.Find(slice, itemFunc, opts...)
}

func (f *finder) Find(slice any, itemFunc func(i int) string, opts ...Option) (int, error) {
	res, err := f.find(slice, itemFunc, opts)

	if err != nil {
		return 0, err
	}
	return res[0], err
}

// FindMulti is similar to Find but Tab toggles multi-select before Enter confirms.
func FindMulti(slice any, itemFunc func(i int) string, opts ...Option) ([]int, error) {
	f := &finder{}
	return f.FindMulti(slice, itemFunc, opts...)
}

func (f *finder) FindMulti(slice any, itemFunc func(i int) string, opts ...Option) ([]int, error) {
	opts = append(opts, withMulti())
	res, err := f.find(slice, itemFunc, opts)
	return res, err
}
