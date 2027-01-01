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
	hotReloadLock:       &sync.Mutex{}, // this does not resolve the race condition but avoids a nil panic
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

// WithPreviewWindow shows a preview for the selected item.
// f receives index i plus terminal width and height in runes.
// Results are cached for the same i and terminal size.
// i is -1 when nothing is selected. A nil f disables preview.
func WithPreviewWindow(f func(i, width, height int) string) Option {
	return func(o *opt) {
		o.previewFunc = f
	}
}

// WithPreviewWidthPercent sets preview pane width as a percent of terminal width.
// Values clamp to 1-99. The default is 50. Does not enable preview by itself.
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

// WithHotReloadLock reloads the passed slice when entries are appended.
// Pass a pointer to the slice, not the slice value.
// Pass an RLocker to synchronize access to the slice.
// Do not lock inside itemFunc. fzfx holds the hot-reload lock across length checks and itemFunc snapshots.
// For WithPreviewWindow, take the caller RLock only inside the preview callback.
// Growth reuses prior item strings. Shrink rebuilds. Same-length in-place edits are not observed.
// Hold the hot-reload lock only for short slice snapshots, and release it before filter and UI work continue.
// Do not hold the lock while waiting for Find to return. Find waits for a running snapshot, which needs the lock.
// WithOnFilter and WithOnCursor run after finder locks are released. Preview runs under the finder UI lock.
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
// CursorPositionBottom starts at matched index 0 nearest the prompt.
// CursorPositionTop starts at the last matched index farthest from the prompt.
// Visual top and bottom follow prompt placement.
// With WithPreselected, the cursor lands on the first preselected item.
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

// WithPreselected marks items that should start selected.
// f receives the same index as itemFunc.
// Find uses only the first preselected item for the cursor.
// FindMulti preselects every item where f returns true.
// With WithCursorPosition, the cursor lands on the first preselected item.
func WithPreselected(f func(i int) bool) Option {
	return func(o *opt) {
		o.preselected = f
	}
}

// WithOnFilter calls f after each filter pass with the query and match count.
// f runs after finder locks are released.
// f must not take finder locks, must not block, must not do IO, and must not re-enter Find or FindMulti.
// A non-blocking send on a buffered channel is safe.
// f is not called after Find returns. Find waits for a running call, so a blocking f would hang it.
// See WithHotReloadLock for lock rules with hot reload.
func WithOnFilter(f func(query string, matchCount int)) Option {
	return func(o *opt) {
		o.onFilter = f
	}
}

// WithOnCursor calls f after the selection cursor moves - arrow or page.
// moved is false when the matched index did not change, including presses past either bound.
// For overscroll pagination, require moved is false and cursor at matchCount-1.
// f runs after finder locks are released.
// f must not take finder locks, must not block, must not do IO, and must not re-enter Find or FindMulti.
// A non-blocking send on a buffered channel is safe.
// See WithHotReloadLock for lock rules with hot reload.
func WithOnCursor(f func(query string, cursorIndex, matchCount int, moved bool)) Option {
	return func(o *opt) {
		o.onCursor = f
	}
}
