package fzfx

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

type onCursorCall struct {
	q string
	y int
	n int
}

func captureOnCursor(opt *opt) (*sync.Mutex, *[]onCursorCall) {
	var mu sync.Mutex
	var calls []onCursorCall
	opt.onCursor = func(query string, cursorIndex, matchCount int) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, onCursorCall{query, cursorIndex, matchCount})
	}
	return &mu, &calls
}

func readKeyEvent(t *testing.T, f *finder, term *TerminalMock, key tcell.Key) {
	t.Helper()
	readKeyRune(t, f, term, key, rune(key))
}

func readKeyRune(t *testing.T, f *finder, term *TerminalMock, key tcell.Key, ch rune) {
	t.Helper()
	term.SetEventsV2(tcell.NewEventKey(key, ch, tcell.ModNone))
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

func assertOnCursorPayload(t *testing.T, got onCursorCall, wantQ string, wantY, wantN int) {
	t.Helper()
	if got.q != wantQ || got.y != wantY || got.n != wantN {
		t.Fatalf("onCursor = {%q, %d, %d}, want {%q, %d, %d}", got.q, got.y, got.n, wantQ, wantY, wantN)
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
			assertOnCursorPayload(t, got, tc.query, tc.wantY, len(items))
		})
	}
}

func TestOnCursor_afterUnlock(t *testing.T) {
	t.Parallel()

	items := []string{"alpha", "beta", "gamma"}
	opt := defaultOption
	f, term := NewWithMockedTerminal()
	done := make(chan struct{})
	opt.onCursor = func(query string, cursorIndex, matchCount int) {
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
			assertOnCursorPayload(t, got, "", end, len(items))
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

func TestOnCursor_tabStepFires(t *testing.T) {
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

	got := assertOnCursorCalls(t, mu, calls, 1)[0]
	assertOnCursorPayload(t, got, "", 1, len(items))

	f.stateMu.Lock()
	f.state.y = 0
	f.state.cursorY = 0
	f.stateMu.Unlock()

	readKeyEvent(t, f, term, tcell.KeyTab)
	assertOnCursorCalls(t, mu, calls, 1)
}

func TestOnCursor_nilOptionNoPanic(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c"}
	f, term := initTestFinderTerm(t, items, defaultOption)

	readKeyEvent(t, f, term, tcell.KeyUp)
	readKeyEvent(t, f, term, tcell.KeyPgUp)
}
