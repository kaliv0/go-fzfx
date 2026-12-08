package fzfx

import (
	"context"
	"sync"
)

type opt struct {
	mode                mode
	matchStrategy       matchStrategy
	previewFunc         func(i, width, height int) string
	previewWidthPercent int
	previewMaxLines     int
	previewLineWrap     bool
	borderedLayout      bool
	multi               bool
	hotReload           bool
	hotReloadLock       sync.Locker
	promptString        string
	header              string
	promptPosition      promptPosition
	beginAtTop          bool
	context             context.Context
	query               string
	selectOne           bool
	preselected         func(i int) bool
	onFilter            func(query string, matchCount int)
	onCursor            func(query string, cursorIndex, matchCount int, moved bool)
}

type mode int

const (
	// ModeSmart enables a smart matching. It is the default matching mode.
	// At the beginning, matching mode is ModeCaseInsensitive, but it switches
	// over to ModeCaseSensitive if an upper case character is inputted.
	ModeSmart mode = iota
	// ModeCaseSensitive enables a case-sensitive matching.
	ModeCaseSensitive
	// ModeCaseInsensitive enables a case-insensitive matching.
	ModeCaseInsensitive
)

var defaultOption = opt{
	promptString:        "> ",
	hotReloadLock:       &sync.Mutex{}, // this won't resolve the race condition but avoid nil panic
	preselected:         func(i int) bool { return false },
	previewWidthPercent: 50,
}

// Option represents available fuzzy-finding options.
type Option func(*opt)

// WithMode specifies a matching mode. The default mode is ModeSmart.
func WithMode(m mode) Option {
	return func(o *opt) {
		o.mode = m
	}
}

type matchStrategy int

const (
	// MatchFuzzy keeps subsequence matches, including gappy hits.
	MatchFuzzy matchStrategy = iota
	// MatchExact keeps only contiguous substring matches and skips Smith-Waterman.
	MatchExact
)

// WithMatchStrategy specifies MatchFuzzy or MatchExact. Default is MatchFuzzy.
func WithMatchStrategy(s matchStrategy) Option {
	return func(o *opt) {
		o.matchStrategy = s
	}
}

// WithPreviewWindow enables to display a preview for the selected item.
// The argument f receives i, width and height. i is the same as Find's one.
// width and height are the size of the terminal so that you can use these to adjust
// a preview content. Note that width and height are calculated as a rune-based length.
// Preview results are reused for the same i and terminal width and height.
//
// If there is no selected item, previewFunc passes -1 to previewFunc.
//
// If f is nil, the preview feature is disabled.
func WithPreviewWindow(f func(i, width, height int) string) Option {
	return func(o *opt) {
		o.previewFunc = f
	}
}

// WithPreviewWidthPercent sets the preview pane width as a percent of the terminal width.
// Values are clamped to 1-99. Default is 50. This does not enable the preview by itself.
// Preview callback width and height stay the full terminal size.
func WithPreviewWidthPercent(p int) Option {
	return func(o *opt) {
		o.previewWidthPercent = min(99, max(1, p))
	}
}

// WithPreviewMaxLines sets the preview frame content row capacity.
// Non-positive n keeps the full-height frame. Positive n is content rows inside the borders.
// Preview callback width and height stay the full terminal size.
func WithPreviewMaxLines(n int) Option {
	return func(o *opt) {
		o.previewMaxLines = n
	}
}

// WithPreviewLineWrap wraps long preview lines onto the next content row inside the pane.
// Default stays truncate with ellipsis.
func WithPreviewLineWrap() Option {
	return func(o *opt) {
		o.previewLineWrap = true
	}
}

// WithBorderedLayout enables bare frames around the item list and the prompt line.
// Header and count stay outside the frames. Default stays the flat layout.
func WithBorderedLayout() Option {
	return func(o *opt) {
		o.borderedLayout = true
	}
}

// WithHotReloadLock reloads the passed slice automatically when some entries are appended.
// The caller must pass a pointer of the slice instead of the slice itself.
// The caller must pass a RLock which is used to synchronize access to the slice.
// The caller must not lock in the itemFunc passed to Find or FindMulti because it will be locked by the fzfx.
// If used together with WithPreviewWindow, the caller must use the RLock only in the previewFunc passed to WithPreviewWindow.
// Growth reuses prior item strings. Shrink rebuilds. Same-length edits are not observed.
// Lock order - hold hotReloadLock only across Len and itemFunc snapshot, then unlock before updateItems which takes stateMu.
// Never hold hotReloadLock across stateMu. filter scores unlocked, then publishes under stateMu Lock.
// notifyFilter, notifyCursor, onFilter and onCursor run after unlock. drawLocked and drawPreviewLocked run under stateMu.
// previewFunc runs under that hold. Caller RLock for hot-reload data belongs only in previewFunc.
func WithHotReloadLock(lock sync.Locker) Option {
	return func(o *opt) {
		o.hotReload = true
		o.hotReloadLock = lock
	}
}

type cursorPosition int

const (
	CursorPositionBottom cursorPosition = iota
	CursorPositionTop
)

type promptPosition int

const (
	PromptPositionBottom promptPosition = iota
	PromptPositionTop
)

// WithCursorPosition sets which matched item starts selected.
// CursorPositionBottom selects matched index 0 nearest the prompt.
// CursorPositionTop selects the last matched index farthest from the prompt.
// With prompt-top Bottom is visual top and Top is visual bottom.
// With prompt-bottom Bottom is visual bottom and Top is visual top.
// Default begin-at stays near-prompt for prompt-bottom.
// If Find is called with WithCursorPosition and WithPreselected the cursor is at the first preselected item.
func WithCursorPosition(position cursorPosition) Option {
	return func(o *opt) {
		switch position {
		case CursorPositionTop:
			o.beginAtTop = true
		case CursorPositionBottom:
			o.beginAtTop = false
		default:
		}
	}
}

// WithPromptPosition places the prompt, header and count block at the top or bottom.
// Zero-value and PromptPositionBottom keep the default bottom layout.
func WithPromptPosition(p promptPosition) Option {
	return func(o *opt) {
		o.promptPosition = p
	}
}

// WithPromptString changes the prompt string. The default value is "> ".
func WithPromptString(s string) Option {
	return func(o *opt) {
		o.promptString = s
	}
}

// withMulti enables to select multiple items by tab key.
func withMulti() Option {
	return func(o *opt) {
		o.multi = true
	}
}

// WithHeader enables to set the header.
func WithHeader(s string) Option {
	return func(o *opt) {
		o.header = s
	}
}

// WithContext enables closing the fuzzy finder from parent.
func WithContext(ctx context.Context) Option {
	return func(o *opt) {
		o.context = ctx
	}
}

// WithQuery enables to set the initial query.
func WithQuery(s string) Option {
	return func(o *opt) {
		o.query = s
	}
}

// WithSelectOne returns immediately when exactly one item matches.
func WithSelectOne() Option {
	return func(o *opt) {
		o.selectOne = true
	}
}

// WithPreselected enables to specify which items should be preselected.
// The argument f is a function that returns true for items that should be preselected.
// i is the same index value passed to itemFunc in Find or FindMulti.
// This option is effective in both Find and FindMulti, but in Find mode only
// the first preselected item will be considered.
//
// If Find is called with WithCursorPosition and WithPreselected, the cursor will be positioned at the first preselected item.
func WithPreselected(f func(i int) bool) Option {
	return func(o *opt) {
		o.preselected = f
	}
}

// WithOnFilter calls f after each filter pass with the current query and match count.
// f runs on the filter or event goroutine after stateMu is released.
// f must not take finder locks, must not block, and must not do IO.
// f must not call Find or FindMulti or otherwise re-enter the finder.
// Safe to signal a buffered channel with a non-blocking send.
// See WithHotReloadLock for lock order across hot-reload and filter.
func WithOnFilter(f func(query string, matchCount int)) Option {
	return func(o *opt) {
		o.onFilter = f
	}
}

// WithOnCursor calls f after the selection cursor moves - arrow, page, or Tab step.
// moved is false when the matched index did not change - including presses past either bound.
// Callers that paginate on overscroll should require moved=false and cursor at matchCount-1.
// f runs on the event goroutine after stateMu is released.
// f must not take finder locks, must not block, and must not do IO.
// f must not call Find or FindMulti or otherwise re-enter the finder.
// Safe to signal a buffered channel with a non-blocking send.
// See WithHotReloadLock for lock order across hot-reload and filter.
func WithOnCursor(f func(query string, cursorIndex, matchCount int, moved bool)) Option {
	return func(o *opt) {
		o.onCursor = f
	}
}
