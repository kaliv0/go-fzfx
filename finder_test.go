package fzfx

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/google/go-cmp/cmp"
	"github.com/mattn/go-runewidth"
)

var (
	update      = flag.Bool("update", false, "update golden files")
	displayReal = flag.Bool("real", false, "display the actual layout to the terminal")
)

func init() {
	testing.Init()
	flag.Parse()
	if *update {
		if err := os.RemoveAll(filepath.Join("testdata", "fixtures")); err != nil {
			log.Fatalf("RemoveAll should not return an error, but got '%s'", err)
		}
		if err := os.MkdirAll(filepath.Join("testdata", "fixtures"), 0755); err != nil {
			log.Fatalf("MkdirAll should not return an error, but got '%s'", err)
		}
	}
}

func assertWithGolden(t *testing.T, f func(t *testing.T) string) {
	name := t.Name()
	r := strings.NewReplacer(
		"/", "-",
		" ", "_",
		"=", "-",
		"'", "",
		`"`, "",
		",", "",
	)
	normalizeFilename := func(name string) string {
		fname := r.Replace(strings.ToLower(name)) + ".golden"
		return filepath.Join("testdata", "fixtures", fname)
	}

	actual := f(t)

	fname := normalizeFilename(name)

	if *update {
		if err := os.WriteFile(fname, []byte(actual), 0600); err != nil {
			t.Fatalf("failed to update the golden file: %s", err)
		}
		return
	}

	// Load the golden file.
	b, err := os.ReadFile(fname)
	if err != nil {
		t.Fatalf("failed to load a golden file: %s", err)
	}
	expected := string(b)

	if diff := cmp.Diff(expected, actual); diff != "" {
		t.Errorf("wrong result: \n%s", diff)
	}
}

type track struct {
	Name   string
	Artist string
	Album  string
}

var tracks = []*track{
	{"あの日自分が出て行ってやっつけた時のことをまだ覚えている人の為に", "", ""},
	{"ヒトリノ夜", "ポルノグラフィティ", "ロマンチスト・エゴイスト"},
	{"adrenaline!!!", "TrySail", "TAILWIND"},
	{"ソラニン", "ASIAN KUNG-FU GENERATION", "ソラニン"},
	{"closing", "AQUAPLUS", "WHITE ALBUM2"},
	{"glow", "keeno", "in the rain"},
	{"メーベル", "バルーン", "Corridor"},
	{"ICHIDAIJI", "ポルカドットスティングレイ", "一大事"},
	{"Catch the Moment", "LiSA", "Catch the Moment"},
}

func TestReal(t *testing.T) {
	if !*displayReal {
		t.Skip("--real is disabled")
		return
	}
	_, err := Find(
		tracks,
		func(i int) string {
			return tracks[i].Name
		},
		WithPreviewWindow(func(i, width, height int) string {
			if i == -1 {
				return "not found"
			}
			return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
		}),
	)
	if err != nil {
		t.Fatalf("err is not nil: %s", err)
	}
}

func TestFind(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		events []tcell.Event
		opts   []Option
	}{
		"initial":    {},
		"input lo":   {events: runes("lo")},
		"input glow": {events: runes("glow")},
		"arrow up-down": {
			events: keys([]input{
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
			}...)},
		"arrow left-right": {
			events: append(runes("ゆるふわ樹海"), keys([]input{
				{tcell.KeyLeft, rune(tcell.KeyLeft), tcell.ModNone},
				{tcell.KeyLeft, rune(tcell.KeyLeft), tcell.ModNone},
				{tcell.KeyRight, rune(tcell.KeyRight), tcell.ModNone},
			}...)...),
		},
		"backspace": {
			events: append(runes("adr .-"), keys([]input{
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
			}...)...),
		},
		"backspace2": {
			events: append(runes("オレンジ"), keys([]input{
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
			}...)...),
		},
		"arrow left backspace": {
			events: append(runes("オレンジ"), keys([]input{
				{tcell.KeyLeft, rune(tcell.KeyLeft), tcell.ModNone},
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
			}...)...),
		},
		"delete": {
			events: append(runes("オレンジ"), keys([]input{
				{tcell.KeyCtrlA, 'A', tcell.ModCtrl},
				{tcell.KeyDelete, rune(tcell.KeyDelete), tcell.ModNone},
			}...)...),
		},
		"ctrl-e": {
			events: append(runes("恋をしたのは"), keys([]input{
				{tcell.KeyCtrlA, 'A', tcell.ModCtrl},
				{tcell.KeyCtrlE, 'E', tcell.ModCtrl},
			}...)...),
		},
		"ctrl-w": {events: append(runes("ハロ / ハワユ"), keys(input{tcell.KeyCtrlW, 'W', tcell.ModCtrl})...)},
		"ctrl-u": {
			events: append(runes("恋をしたのは"), keys([]input{
				{tcell.KeyLeft, rune(tcell.KeyLeft), tcell.ModNone},
				{tcell.KeyCtrlU, 'U', tcell.ModCtrl},
				{tcell.KeyRight, rune(tcell.KeyRight), tcell.ModNone},
			}...)...),
		},
		"pg-up": {
			events: keys([]input{
				{tcell.KeyPgUp, rune(tcell.KeyPgUp), tcell.ModNone},
			}...),
		},
		"pg-dn": {
			events: keys([]input{
				{tcell.KeyPgUp, rune(tcell.KeyPgUp), tcell.ModNone},
				{tcell.KeyPgUp, rune(tcell.KeyPgUp), tcell.ModNone},
				{tcell.KeyPgDn, rune(tcell.KeyPgDn), tcell.ModNone},
			}...),
		},
		"long item": {
			events: keys([]input{
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
			}...),
		},
		"paging": {
			events: keys([]input{
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
			}...),
		},
		"backspace doesnt change x if cursorX is 0": {
			events: append(runes("a"), keys([]input{
				{tcell.KeyCtrlA, 'A', tcell.ModCtrl},
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
				{tcell.KeyCtrlF, 'F', tcell.ModCtrl},
			}...)...),
		},
		"cursor begins at top": {opts: []Option{WithCursorPosition(CursorPositionTop)}},
		"header line":          {opts: []Option{WithHeader("Search?")}},
		"header line which exceeds max charaters": {opts: []Option{WithHeader("Waht do you want to search for?")}},
		"prompt top": {opts: []Option{WithPromptPosition(PromptPositionTop)}},
		"prompt top header": {opts: []Option{
			WithPromptPosition(PromptPositionTop),
			WithHeader("Search?"),
		}},
		"prompt top cursor begins at top": {opts: []Option{
			WithPromptPosition(PromptPositionTop),
			WithCursorPosition(CursorPositionTop),
		}},
		"header arrow up-down": {
			opts:   []Option{WithHeader("Search?")},
			events: keys(append(repeatKey(tcell.KeyUp, 7), repeatKey(tcell.KeyDown, 1)...)...),
		},
		"header pg-up-dn": {
			opts:   []Option{WithHeader("Search?")},
			events: keys(append(repeatKey(tcell.KeyPgUp, 2), repeatKey(tcell.KeyPgDn, 1)...)...),
		},
		"prompt top arrow up-down": {
			opts:   []Option{WithPromptPosition(PromptPositionTop)},
			events: keys(append(repeatKey(tcell.KeyDown, 2), repeatKey(tcell.KeyUp, 1)...)...),
		},
		"prompt top header arrow up-down": {
			opts: []Option{
				WithPromptPosition(PromptPositionTop),
				WithHeader("Search?"),
			},
			events: keys(append(repeatKey(tcell.KeyDown, 7), repeatKey(tcell.KeyUp, 1)...)...),
		},
		"prompt top header pg-up-dn": {
			opts: []Option{
				WithPromptPosition(PromptPositionTop),
				WithHeader("Search?"),
			},
			events: keys(append(repeatKey(tcell.KeyPgDn, 2), repeatKey(tcell.KeyPgUp, 1)...)...),
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			events := c.events

			f, term := newMockedFinder()
			events = append(events, key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone}))
			term.setEvents(events...)

			opts := append(
				c.opts,
				WithPreviewWindow(func(i, width, height int) string {
					if i == -1 {
						return "not found"
					}
					return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
				}),
				WithMode(ModeCaseSensitive),
			)

			assertWithGolden(t, func(t *testing.T) string {
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					opts...,
				)
				if !errors.Is(err, ErrAbort) {
					t.Fatalf("Find must return ErrAbort, but got '%s'", err)
				}

				res := term.getResult()
				return res
			})
		})
	}
}

// TestFind_hotReloadLiveGrowth covers the Find poller path. Append under the
// hot-reload lock, wait for syncHotReloadItems -> updateItems -> filter, then select.
func TestFind_hotReloadLiveGrowth(t *testing.T) {
	t.Parallel()

	items := []string{"apple", "apricot"}
	var mu sync.RWMutex

	f, term := newMockedFinder()

	grown := make(chan struct{})
	var grownOnce sync.Once

	type findResult struct {
		idx int
		err error
	}
	resultCh := make(chan findResult, 1)
	go func() {
		idx, err := f.Find(
			&items,
			func(i int) string {
				return items[i]
			},
			WithHotReloadLock(mu.RLocker()),
			WithQuery("ban"),
			WithOnFilter(func(_ string, matchCount int) {
				if matchCount >= 1 {
					grownOnce.Do(func() { close(grown) })
				}
			}),
		)
		resultCh <- findResult{idx, err}
	}()

	// Let Find initialize and block in readKey before we grow the slice.
	time.Sleep(20 * time.Millisecond)

	mu.Lock()
	items = append(items, "banana")
	mu.Unlock()

	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-grown:
			term.injectKey(tcell.KeyEnter, "", tcell.ModNone)
			select {
			case res := <-resultCh:
				if res.err != nil {
					t.Fatalf("Find: %v", res.err)
				}
				if res.idx != 2 {
					t.Fatalf("selected index = %d, want 2 (banana)", res.idx)
				}
				return
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for Find after Enter")
			}
		case <-deadline:
			term.injectKey(tcell.KeyEsc, "", tcell.ModNone)
			<-resultCh
			t.Fatal("timed out waiting for hot-reload poller to observe slice growth")
		case <-time.After(20 * time.Millisecond):
			// Mocked terminals drain eventCh only after readKey, so poke to run syncPendingFilter.
			term.injectKey(tcell.KeyLeft, "", tcell.ModNone)
		}
	}
}

func TestFind_enter(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		items   []string // nil means package tracks
		events  []tcell.Event
		wantIdx int
		abort   bool
	}{
		"initial": {
			events:  keys(input{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone}),
			wantIdx: 0,
		},
		"mode smart to case-sensitive": {
			events:  runes("JI"),
			wantIdx: 7,
		},
		"empty slice": {
			items: []string{},
			abort: true,
		},
		"one item": {
			items:   []string{"only"},
			wantIdx: 0,
		},
		"zero match": {
			items:  []string{"alpha", "beta"},
			events: runes("zzzzz"),
			abort:  true,
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := newMockedFinder()
			events := append(append([]tcell.Event{}, c.events...), key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
			term.setEvents(events...)

			var (
				slice    any
				itemFunc func(int) string
			)
			if c.items == nil {
				slice = tracks
				itemFunc = func(i int) string { return tracks[i].Name }
			} else {
				items := c.items
				slice = items
				itemFunc = func(i int) string { return items[i] }
			}
			idx, err := f.Find(slice, itemFunc)
			if c.abort {
				if !errors.Is(err, ErrAbort) {
					t.Fatalf("Find must return ErrAbort, but got '%s'", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if idx != c.wantIdx {
				t.Errorf("expected index: %d, but got %d", c.wantIdx, idx)
			}
		})
	}
}

func TestFind_preview(t *testing.T) {
	t.Parallel()

	longLine := strings.Repeat("abcdefghi ", 20)
	previewLines := strings.Join([]string{
		"line1", "line2", "line3", "line4", "line5",
		"line6", "line7", "line8", "line9", "line10",
	}, "\n")
	borderedPreviewLines := strings.Join([]string{
		"line1", "line2", "line3", "line4", "line5",
	}, "\n")

	cases := map[string]struct {
		preview string
		opts    []Option
		events  []tcell.Event
		abort   bool
	}{
		"window/normal":    {preview: "foo"},
		"window/multiline": {preview: "foo\nbar"},
		"window/overflowed line": {
			preview: strings.Repeat("foo", 1000),
		},
		"window/SGR": {
			preview: "a\x1b[1mb\x1b[0;31mc\x1b[0;42md\x1b[0;38;5;139me\x1b[0;48;5;229mf\x1b[0;38;2;10;200;30mg\x1b[0;48;2;255;200;100mh",
		},
		"window/SGR with overflowed line": {
			preview: "a\x1b[1mb\x1b[0;31mc\x1b[0;42md\x1b[0;38;5;139me\x1b[0;48;5;229mf\x1b[0;38;2;10;200;30mg\x1b[0;48;2;255;200;100mh\x1b[m" + strings.Repeat("foo", 1000),
		},
		"width/30 percent": {preview: "foo", opts: []Option{WithPreviewWidthPercent(30)}},
		"width/70 percent": {preview: "foo", opts: []Option{WithPreviewWidthPercent(70)}},
		"width/narrow terminal clamp": {
			preview: "foo",
			opts:    []Option{WithPreviewWidthPercent(99)},
			events:  []tcell.Event{tcell.NewEventResize(10, 10)},
		},
		"maxlines/prompt bottom": {
			preview: previewLines,
			opts:    []Option{WithPreviewMaxLines(3)},
		},
		"maxlines/prompt top": {
			preview: previewLines,
			opts: []Option{
				WithPreviewMaxLines(3),
				WithPromptPosition(PromptPositionTop),
			},
		},
		"maxlines/clamp to terminal height": {
			preview: previewLines,
			opts:    []Option{WithPreviewMaxLines(20)},
		},
		"wrap/long line": {
			preview: longLine,
			opts:    []Option{WithPreviewLineWrap()},
		},
		"wrap/max lines clip": {
			preview: longLine,
			opts: []Option{
				WithPreviewLineWrap(),
				WithPreviewMaxLines(2),
			},
		},
		"bordered/prompt bottom": {
			abort: true,
			opts:  []Option{WithBorderedLayout()},
		},
		"bordered/prompt top": {
			abort: true,
			opts: []Option{
				WithBorderedLayout(),
				WithPromptPosition(PromptPositionTop),
			},
		},
		"bordered/with preview": {
			abort:   true,
			preview: "Name: preview\nArtist: test",
			opts:    []Option{WithBorderedLayout()},
		},
		"bordered/with preview max lines": {
			abort:   true,
			preview: borderedPreviewLines,
			opts: []Option{
				WithBorderedLayout(),
				WithPreviewMaxLines(3),
			},
		},
		"bordered/prompt top with preview": {
			abort:   true,
			preview: "Name: preview\nArtist: test",
			opts: []Option{
				WithBorderedLayout(),
				WithPromptPosition(PromptPositionTop),
			},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := newMockedFinder()
			end := key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone})
			if c.abort {
				end = key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone})
			}
			term.setEvents(append(append([]tcell.Event{}, c.events...), end)...)

			assertWithGolden(t, func(t *testing.T) string {
				opts := append([]Option{}, c.opts...)
				if c.preview != "" {
					preview := c.preview
					opts = append(opts, WithPreviewWindow(func(i, w, h int) string {
						return preview
					}))
				}
				_, err := f.Find(
					tracks,
					func(i int) string { return tracks[i].Name },
					opts...,
				)
				if c.abort {
					if !errors.Is(err, ErrAbort) {
						t.Fatalf("Find must return ErrAbort, but got '%s'", err)
					}
				} else if err != nil {
					t.Fatalf("Find must not return an error, but got '%s'", err)
				}
				return term.getResult()
			})
		})
	}
}

func TestFind_withContext(t *testing.T) {
	t.Parallel()

	f, term := newMockedFinder()
	events := append(runes("adrena"), keys(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone})...)
	term.setEvents(events...)

	cancelledCtx, cancelFunc := context.WithCancel(context.Background())
	cancelFunc()

	assertWithGolden(t, func(t *testing.T) string {
		_, err := f.Find(
			tracks,
			func(i int) string {
				return tracks[i].Name
			},
			WithContext(cancelledCtx),
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Find must return ErrAbort, but got '%s'", err)
		}

		res := term.getResult()
		return res
	})
}

func TestFind_WithQuery(t *testing.T) {
	t.Parallel()
	var (
		things    = []string{"one", "three2one"}
		thingFunc = func(i int) string {
			return things[i]
		}
		events = append(runes("one"), key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
	)

	t.Run("no initial query", func(t *testing.T) {
		f, term := newMockedFinder()
		term.setEvents(events...)

		assertWithGolden(t, func(t *testing.T) string {
			idx, err := f.Find(things, thingFunc)
			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if idx != 0 {
				t.Errorf("expected index: 0, but got %d", idx)
			}
			res := term.getResult()
			return res
		})
	})

	t.Run("has initial query", func(t *testing.T) {
		f, term := newMockedFinder()
		term.setEvents(events...)

		assertWithGolden(t, func(t *testing.T) string {
			idx, err := f.Find(things, thingFunc, WithQuery("three2"))

			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if idx != 1 {
				t.Errorf("expected index: 1, but got %d", idx)
			}
			res := term.getResult()
			return res
		})
	})
}

func TestFind_WithSelectOne(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		things   []string
		moreOpts []Option
		expected int
		abort    bool
	}{
		"only one option": {
			things:   []string{"one"},
			expected: 0,
		},
		"more than one": {
			things: []string{"one", "two"},
			abort:  true,
		},
		"has initial query": {
			things: []string{"one", "two"},
			moreOpts: []Option{
				WithQuery("two"),
			},
			expected: 1,
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, term := newMockedFinder()
			term.setEvents(key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone}))

			assertWithGolden(t, func(t *testing.T) string {
				idx, err := f.Find(
					c.things,
					func(i int) string {
						return c.things[i]
					},
					append(c.moreOpts, WithSelectOne())...,
				)
				if c.abort {
					if !errors.Is(err, ErrAbort) {
						t.Fatalf("Find must return ErrAbort, but got '%s'", err)
					}
				} else {
					if err != nil {
						t.Fatalf("Find must not return an error, but got '%s'", err)
					}
					if idx != c.expected {
						t.Errorf("expected index: %d, but got %d", c.expected, idx)
					}
				}
				res := term.getResult()
				return res
			})
		})
	}
}

func TestFind_error(t *testing.T) {
	t.Parallel()

	t.Run("not a slice", func(t *testing.T) {
		t.Parallel()

		f := &finder{}
		_, err := f.Find("", func(i int) string { return "" })
		if err == nil {
			t.Error("Find must return an error, but got nil")
		}
	})

	t.Run("itemFunc is nil", func(t *testing.T) {
		t.Parallel()

		f := &finder{}
		_, err := f.Find([]string{}, nil)
		if err == nil {
			t.Error("Find must return an error, but got nil")
		}
	})

	t.Run("hot reload requires pointer to slice", func(t *testing.T) {
		t.Parallel()

		f := &finder{}
		var mu sync.RWMutex
		_, err := f.Find(
			[]string{"a"},
			func(i int) string { return "a" },
			WithHotReloadLock(mu.RLocker()),
		)
		if err == nil {
			t.Fatal("Find must return an error for non-pointer hot-reload slice")
		}
	})
}

func TestFind_WithPreselected(t *testing.T) {
	t.Parallel()

	f, term := newMockedFinder()
	term.setEvents(key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))

	idx, err := f.Find(
		tracks,
		func(i int) string { return tracks[i].Name },
		WithPreselected(func(i int) bool { return i == 2 }),
	)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if idx != 2 {
		t.Fatalf("selected index = %d, want 2", idx)
	}
}

func TestFind_WithMatchStrategy(t *testing.T) {
	t.Parallel()

	items := []string{"ab c", "xabcy", "other"}
	f, term := newMockedFinder()
	term.setEvents(key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))

	idx, err := f.Find(
		items,
		func(i int) string { return items[i] },
		WithQuery("abc"),
		WithMatchStrategy(MatchExact),
	)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if idx != 1 {
		t.Fatalf("selected index = %d, want 1 (xabcy)", idx)
	}
}

func TestFind_WithOnCursor(t *testing.T) {
	t.Parallel()

	type cursorCall struct {
		q     string
		y, n  int
		moved bool
	}
	calls := make(chan cursorCall, 8)

	f, term := newMockedFinder()
	term.setEvents(
		key(input{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone}),
		key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone}),
	)

	_, err := f.Find(
		tracks,
		func(i int) string { return tracks[i].Name },
		WithOnCursor(func(query string, cursorIndex, matchCount int, moved bool) {
			select {
			case calls <- cursorCall{query, cursorIndex, matchCount, moved}:
			default:
			}
		}),
	)
	if !errors.Is(err, ErrAbort) {
		t.Fatalf("Find must return ErrAbort, got %v", err)
	}

	select {
	case c := <-calls:
		if !c.moved {
			t.Fatalf("first onCursor moved=false, want true: %+v", c)
		}
		if c.n != len(tracks) {
			t.Fatalf("matchCount = %d, want %d", c.n, len(tracks))
		}
	default:
		t.Fatal("WithOnCursor did not fire for arrow movement")
	}
}

func TestFindMulti(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		events   []tcell.Event
		expected []int
		abort    bool
		opts     []Option
	}{
		"input glow": {events: runes("glow"), expected: []int{5}},
		"select two items": {events: keys([]input{
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
			{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
		}...), expected: []int{0, 1}},
		"select two items with another order": {events: keys([]input{
			{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
			{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
		}...), expected: []int{1, 0}},
		"toggle": {events: keys([]input{
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
		}...), expected: []int{0}},
		"tab stays on pinned item": {
			opts: []Option{WithPromptPosition(PromptPositionTop)},
			events: keys([]input{
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
				{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
				{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
			}...),
			// Second Tab unpins the same row. Enter falls back to the cursor item.
			expected: []int{2},
		},
		"tab pin then arrow select another": {
			opts: []Option{WithPromptPosition(PromptPositionTop)},
			events: keys([]input{
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
				{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
				{tcell.KeyUp, rune(tcell.KeyUp), tcell.ModNone},
				{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
			}...),
			expected: []int{2, 1},
		},
		"empty result": {events: runes("fffffff"), abort: true},
		"resize window": {events: []tcell.Event{
			tcell.NewEventResize(10, 10),
		}, expected: []int{0}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			events := c.events

			f, term := newMockedFinder()
			events = append(events, key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
			term.setEvents(events...)

			opts := append([]Option{
				WithPreviewWindow(func(i, width, height int) string {
					if i == -1 {
						return "not found"
					}
					return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
				}),
			}, c.opts...)

			idxs, err := f.FindMulti(
				tracks,
				func(i int) string {
					return tracks[i].Name
				},
				opts...,
			)
			if c.abort {
				if !errors.Is(err, ErrAbort) {
					t.Fatalf("Find must return ErrAbort, but got '%s'", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if len(idxs) != len(c.expected) {
				t.Fatalf("selected count %d, want %d idxs=%v", len(idxs), len(c.expected), idxs)
			}
			for i, want := range c.expected {
				if idxs[i] != want {
					t.Fatalf("selected[%d]=%d, want %d full=%v", i, idxs[i], want, idxs)
				}
			}
		})
	}
}

func BenchmarkFind(b *testing.B) {
	events := append(runes("adrele!!"), key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
	itemFunc := func(i int) string {
		return tracks[i].Name
	}
	previewWindow := func(i, width, height int) string {
		if i == -1 {
			return "not found"
		}
		return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
	}

	b.Run("normal", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			f, term := newMockedFinder()
			term.setEvents(events...)

			_, err := f.Find(
				tracks,
				itemFunc,
				WithPreviewWindow(previewWindow),
			)
			if err != nil {
				b.Fatalf("should not return an error, but got '%s'", err)
			}
		}
	})

	b.Run("hotreload", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			f, term := newMockedFinder()
			term.setEvents(events...)

			var mu sync.RWMutex
			_, err := f.Find(
				&tracks,
				itemFunc,
				WithPreviewWindow(previewWindow),
				WithHotReloadLock(mu.RLocker()),
			)
			if err != nil {
				b.Fatalf("should not return an error, but got '%s'", err)
			}
		}
	})
}

func runes(s string) []tcell.Event {
	r := []rune(s)
	e := make([]tcell.Event, 0, len(r))
	for _, r := range r {
		e = append(e, ch(r))
	}
	return e
}

func ch(r rune) tcell.Event {
	return key(input{tcell.KeyRune, r, tcell.ModNone})
}

func key(input input) tcell.Event {
	str := ""
	if input.key == tcell.KeyRune {
		str = string(input.ch)
	}
	return tcell.NewEventKey(input.key, str, input.mod)
}

func keys(inputs ...input) []tcell.Event {
	k := make([]tcell.Event, 0, len(inputs))
	for _, in := range inputs {
		k = append(k, key(in))
	}
	return k
}

func repeatKey(k tcell.Key, n int) []input {
	out := make([]input, n)
	for i := range n {
		out[i] = input{k, rune(k), tcell.ModNone}
	}
	return out
}

type input struct {
	key tcell.Key
	ch  rune
	mod tcell.ModMask
}

func TestDeleteWordKeepsTextAfterCursor(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		input  string
		x      int
		want   string
		wantX  int
		wantCX int
	}{
		"cursor at end":            {input: "foo bar", x: 7, want: "foo ", wantX: 4, wantCX: 4},
		"cursor after space":       {input: "foo bar", x: 4, want: "bar", wantX: 0, wantCX: 0},
		"cursor before space":      {input: "foo bar", x: 3, want: " bar", wantX: 0, wantCX: 0},
		"middle word":              {input: "foo bar baz", x: 7, want: "foo  baz", wantX: 4, wantCX: 4},
		"cursor at start":          {input: "foo bar", x: 0, want: "foo bar", wantX: 0, wantCX: 0},
		"wide runes keep the tail": {input: "ハロ ハワユ end", x: 6, want: "ハロ  end", wantX: 3, wantCX: 5},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := &finder{}
			f.state.input = []rune(c.input)
			f.state.x = c.x
			f.deleteWordLocked()

			if got := string(f.state.input); got != c.want {
				t.Errorf("input = %q, want %q", got, c.want)
			}
			if f.state.x != c.wantX {
				t.Errorf("x = %d, want %d", f.state.x, c.wantX)
			}
			if f.state.cursorX != c.wantCX {
				t.Errorf("cursorX = %d, want %d", f.state.cursorX, c.wantCX)
			}
		})
	}
}

func TestPromptEditingKeys(t *testing.T) {
	t.Parallel()

	key := func(k tcell.Key, mod tcell.ModMask) *tcell.EventKey { return tcell.NewEventKey(k, "", mod) }
	alt := func(r string) *tcell.EventKey { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModAlt) }

	cases := map[string]struct {
		input  string
		x      int
		ev     *tcell.EventKey
		want   string
		wantX  int
		wantCX int
	}{
		"left moves one rune":          {input: "foo bar", x: 7, ev: key(tcell.KeyLeft, tcell.ModNone), want: "foo bar", wantX: 6, wantCX: 6},
		"alt-left moves one word":      {input: "foo bar", x: 7, ev: key(tcell.KeyLeft, tcell.ModAlt), want: "foo bar", wantX: 4, wantCX: 4},
		"ctrl-left moves one word":     {input: "foo bar", x: 7, ev: key(tcell.KeyLeft, tcell.ModCtrl), want: "foo bar", wantX: 4, wantCX: 4},
		"alt-b skips spaces then word": {input: "foo bar", x: 4, ev: alt("b"), want: "foo bar", wantX: 0, wantCX: 0},
		"alt-right moves one word":     {input: "foo bar", x: 0, ev: key(tcell.KeyRight, tcell.ModAlt), want: "foo bar", wantX: 3, wantCX: 3},
		"ctrl-right moves one word":    {input: "foo bar", x: 0, ev: key(tcell.KeyRight, tcell.ModCtrl), want: "foo bar", wantX: 3, wantCX: 3},
		"alt-f skips spaces then word": {input: "foo bar", x: 3, ev: alt("f"), want: "foo bar", wantX: 7, wantCX: 7},
		"alt-f wide runes":             {input: "ハロ ハワユ", x: 0, ev: alt("f"), want: "ハロ ハワユ", wantX: 2, wantCX: 4},
		"alt-backspace deletes word":   {input: "foo bar baz", x: 7, ev: key(tcell.KeyBackspace, tcell.ModAlt), want: "foo  baz", wantX: 4, wantCX: 4},
		"backspace deletes one rune":   {input: "foo bar", x: 7, ev: key(tcell.KeyBackspace, tcell.ModNone), want: "foo ba", wantX: 6, wantCX: 6},
		"alt-d deletes word after":     {input: "foo bar baz", x: 3, ev: alt("d"), want: "foo baz", wantX: 3, wantCX: 3},
		"alt-d at end does nothing":    {input: "foo", x: 3, ev: alt("d"), want: "foo", wantX: 3, wantCX: 3},
		"ctrl-k deletes to end":        {input: "foo bar", x: 4, ev: key(tcell.KeyCtrlK, tcell.ModCtrl), want: "foo ", wantX: 4, wantCX: 4},
		"ctrl-u deletes to start":      {input: "foo bar", x: 4, ev: key(tcell.KeyCtrlU, tcell.ModCtrl), want: "bar", wantX: 0, wantCX: 0},
		"ctrl-j does nothing":          {input: "foo", x: 3, ev: key(tcell.KeyCtrlJ, tcell.ModCtrl), want: "foo", wantX: 3, wantCX: 3},
		"other alt rune is not typed":  {input: "foo", x: 3, ev: alt("x"), want: "foo", wantX: 3, wantCX: 3},
		"plain b is typed":             {input: "foo", x: 3, ev: tcell.NewEventKey(tcell.KeyRune, "b", tcell.ModNone), want: "foob", wantX: 4, wantCX: 4},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := initTestFinder(t, []string{"a", "b", "c"}, defaultOption)
			f.state.input = []rune(c.input)
			f.state.x = c.x
			f.state.cursorX = runewidth.StringWidth(string(f.state.input[:c.x]))
			y := f.state.y

			move, err := f.handleKeyLocked(c.ev)
			if err != nil {
				t.Fatalf("handleKeyLocked: %v", err)
			}
			if move != nil || f.state.y != y {
				t.Errorf("editing key moved the selection")
			}
			if got := string(f.state.input); got != c.want {
				t.Errorf("input = %q, want %q", got, c.want)
			}
			if f.state.x != c.wantX {
				t.Errorf("x = %d, want %d", f.state.x, c.wantX)
			}
			if f.state.cursorX != c.wantCX {
				t.Errorf("cursorX = %d, want %d", f.state.cursorX, c.wantCX)
			}
		})
	}
}

func TestBracketedPaste(t *testing.T) {
	t.Parallel()

	type step struct {
		ev      tcell.Event
		wantErr error
	}
	paste := func(text string) []step {
		steps := []step{{ev: tcell.NewEventPaste(true)}}
		for _, r := range text {
			steps = append(steps, step{ev: tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone)})
		}
		return append(steps, step{ev: tcell.NewEventPaste(false)})
	}
	key := func(k tcell.Key, wantErr error) step {
		return step{ev: tcell.NewEventKey(k, "", tcell.ModNone), wantErr: wantErr}
	}
	join := func(parts ...[]step) []step {
		var out []step
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}

	cases := map[string]struct {
		steps        []step
		want         string
		wantRefilter int
	}{
		"trailing CR does not submit": {steps: paste("foo\r"), want: "foo", wantRefilter: 1},
		"CRLF between lines":          {steps: paste("foo\r\nbar"), want: "foo bar", wantRefilter: 1},
		"leading and blank lines":     {steps: paste("\nfoo\n\n"), want: "foo", wantRefilter: 1},
		"tab becomes space":           {steps: paste("a\tb"), want: "a b", wantRefilter: 1},
		"esc inside paste is ignored": {steps: paste("fo\x1bo"), want: "foo", wantRefilter: 1},
		"wide runes":                  {steps: paste("ハロ\nハワユ"), want: "ハロ ハワユ", wantRefilter: 1},
		"empty paste":                 {steps: paste("\r\n"), want: "", wantRefilter: 0},
		"ctrl-c still cancels": {
			steps: append(paste("fo")[:3], key(tcell.KeyCtrlC, ErrAbort)),
			want:  "fo",
		},
		"keys work again after paste": {
			steps:        join(paste("foo"), []step{key(tcell.KeyEnter, errEntered)}),
			want:         "foo",
			wantRefilter: 1,
		},
		"typing then paste": {
			steps: join(
				[]step{{ev: tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone)}},
				paste(" y\n"),
			),
			want:         "x y",
			wantRefilter: 2,
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := initTestFinderTerm(t, []string{"a", "b"}, defaultOption)
			for i, s := range c.steps {
				term.pushEvent(s.ev)
				if err := f.readKey(context.Background()); !errors.Is(err, s.wantErr) {
					t.Fatalf("step %d: readKey err = %v, want %v", i, err, s.wantErr)
				}
			}
			if got := string(f.state.input); got != c.want {
				t.Errorf("input = %q, want %q", got, c.want)
			}
			if got := len(f.eventCh); got != c.wantRefilter {
				t.Errorf("refilter signals = %d, want %d", got, c.wantRefilter)
			}
		})
	}
}

// finiTrackingTerm counts screen writes after Fini, which real tcell panics on.
type finiTrackingTerm struct {
	*terminalMock
	fini       atomic.Bool
	lateWrites atomic.Int32
}

func (t *finiTrackingTerm) Fini() { t.fini.Store(true) }

func (t *finiTrackingTerm) Clear() {
	if t.fini.Load() {
		t.lateWrites.Add(1)
		return
	}
	t.terminalMock.Clear()
}

func (t *finiTrackingTerm) Put(x, y int, str string, style tcell.Style) (string, int) {
	if t.fini.Load() {
		t.lateWrites.Add(1)
		return "", 0
	}
	return t.terminalMock.Put(x, y, str, style)
}

func TestNoDrawAfterClose(t *testing.T) {
	t.Parallel()

	f, m := newMockedFinder()
	term := &finiTrackingTerm{terminalMock: m}
	f.term = term
	f.syncUI = false // use the real draw timer
	if err := f.initFinder([]string{"a", "b"}, allMatchedFor([]string{"a", "b"}), defaultOption); err != nil {
		t.Fatalf("initFinder: %v", err)
	}

	f.close()
	// A late draw request, as the filter goroutine can send while find is returning.
	f.draw(0)
	time.Sleep(100 * time.Millisecond)

	if !term.fini.Load() {
		t.Fatal("close did not call Fini")
	}
	if n := term.lateWrites.Load(); n != 0 {
		t.Errorf("%d screen writes after Fini", n)
	}
}

func TestRefilterRequestsDoNotBlockOnFullQueue(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b", "c"}
	f, term := initTestFinderTerm(t, items[:2], defaultOption)
	for len(f.eventCh) < cap(f.eventCh) {
		f.eventCh <- struct{}{}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		f.updateItems(items, allMatchedFor(items))
		term.pushEvent(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
		_ = f.readKey(context.Background())
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("refilter request blocked on a full queue")
	}
}

// finiSignalTerm closes fini when the session restores the terminal.
type finiSignalTerm struct {
	*terminalMock
	fini chan struct{}
}

func (t *finiSignalTerm) Fini() { close(t.fini) }

// Each batch of events is sent from inside the filter callback, so a pass is running while the keys arrive.
func TestFindMulti_keysDuringFilterPass(t *testing.T) {
	t.Parallel()

	press := func(k tcell.Key) tcell.Event { return tcell.NewEventKey(k, "", tcell.ModNone) }
	typed := func(s string) tcell.Event { return tcell.NewEventKey(tcell.KeyRune, s, tcell.ModNone) }
	pasteStart, pasteEnd := tcell.NewEventPaste(true), tcell.NewEventPaste(false)
	enter, tab, esc := press(tcell.KeyEnter), press(tcell.KeyTab), press(tcell.KeyEsc)

	cases := map[string]struct {
		batches     [][]tcell.Event // one per filter pass
		cancel      bool            // end the context after the first batch
		wantEnd     bool            // the session ends while the first pass is running
		want        []int
		wantErr     error
		wantQueries []string
	}{
		"esc drops the queued pass": {
			batches: [][]tcell.Event{{typed("b"), esc}},
			wantEnd: true, wantErr: ErrAbort, wantQueries: []string{"a"},
		},
		"enter without a change does not wait": {
			batches: [][]tcell.Event{{enter}},
			wantEnd: true, want: []int{2}, wantQueries: []string{"a"},
		},
		"enter after a change": {
			batches: [][]tcell.Event{{typed("b"), enter}},
			want:    []int{0}, wantQueries: []string{"a", "ab"},
		},
		"enter without a match": {
			batches: [][]tcell.Event{{typed("z"), enter}},
			wantErr: ErrAbort, wantQueries: []string{"a", "az"},
		},
		"ctrl-c while enter waits": {
			batches: [][]tcell.Event{{typed("b"), enter, press(tcell.KeyCtrlC)}},
			wantEnd: true, wantErr: ErrAbort, wantQueries: []string{"a"},
		},
		"ctrl-d while enter waits": {
			batches: [][]tcell.Event{{typed("b"), enter, press(tcell.KeyCtrlD)}},
			wantEnd: true, wantErr: ErrAbort, wantQueries: []string{"a"},
		},
		"esc while tab waits": {
			batches: [][]tcell.Event{{typed("b"), tab, typed("c"), esc}},
			wantEnd: true, wantErr: ErrAbort, wantQueries: []string{"a"},
		},
		"context ends while enter waits": {
			batches: [][]tcell.Event{{typed("b"), enter}}, cancel: true,
			wantEnd: true, wantErr: context.Canceled, wantQueries: []string{"a"},
		},
		"keys typed while tab waits": {
			batches: [][]tcell.Event{{typed("b"), tab, typed("c"), tab, enter}},
			want:    []int{0, 2}, wantQueries: []string{"a", "ab", "abc"},
		},
		"enter and tab in a paste do not wait": {
			batches: [][]tcell.Event{{pasteStart, typed("b"), enter, tab, typed("c"), pasteEnd, enter}},
			wantErr: ErrAbort, wantQueries: []string{"a", "ab c"},
		},
		"esc in a paste while tab waits": {
			batches: [][]tcell.Event{{typed("b"), tab, pasteStart, esc, typed("c"), pasteEnd, enter}},
			want:    []int{0}, wantQueries: []string{"a", "ab", "abc"},
		},
		"esc after a paste while tab waits": {
			batches: [][]tcell.Event{{typed("b"), tab, pasteStart, typed("c"), pasteEnd, esc}},
			wantEnd: true, wantErr: ErrAbort, wantQueries: []string{"a"},
		},
		"esc in a paste kept by an earlier wait": {
			batches: [][]tcell.Event{{typed("b"), tab, typed("c"), tab, pasteStart}, {esc, pasteEnd, enter}},
			want:    []int{0, 2}, wantQueries: []string{"a", "ab", "abc"},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, m := newMockedFinder()
			term := &finiSignalTerm{terminalMock: m, fini: make(chan struct{})}
			f.term = term
			f.syncUI = false
			// Unbuffered, so a sent event has been taken by the key loop.
			events := make(chan tcell.Event)
			f.termEventsChan = events
			send := func(e tcell.Event) {
				select {
				case events <- e:
				case <-term.fini:
				}
			}
			go send(typed("a"))

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			returned, firstDone := make(chan struct{}), make(chan struct{})
			var queries []string
			var running atomic.Bool
			onFilter := func(query string, _ int) {
				if !running.CompareAndSwap(false, true) {
					t.Error("callbacks overlap")
				}
				defer running.Store(false)
				queries = append(queries, query)
				if len(queries) > len(c.batches) {
					return
				}
				for _, e := range c.batches[len(queries)-1] {
					send(e)
				}
				if len(queries) > 1 {
					return
				}
				defer close(firstDone)
				if c.wantEnd {
					if c.cancel {
						cancel()
					}
					if !closedWithin(term.fini, 2*time.Second) {
						t.Error("the session waited for the filter pass")
					}
					if closedWithin(returned, 50*time.Millisecond) {
						t.Error("Find returned while the callback was running")
					}
					return
				}
				// Once this unused key is taken, the keys before it have been handled.
				send(press(tcell.KeyF1))
				select {
				case <-term.fini:
					t.Error("the session did not wait for the filter pass")
				default:
				}
			}

			items := []string{"ab", "ax", "abc"}
			got, err := f.FindMulti(items, func(i int) string { return items[i] }, WithContext(ctx), WithOnFilter(onFilter))
			close(returned)
			if !closedWithin(firstDone, 5*time.Second) {
				t.Fatal("the first filter pass did not finish")
			}

			if !errors.Is(err, c.wantErr) {
				t.Errorf("FindMulti error = %v, want %v", err, c.wantErr)
			}
			if diff := cmp.Diff(c.want, got); diff != "" {
				t.Errorf("picked items (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(c.wantQueries, queries); diff != "" {
				t.Errorf("filtered queries (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFind_waitsForHotReload(t *testing.T) {
	t.Parallel()

	f, term := newMockedFinder()
	f.syncUI = false

	var mu sync.RWMutex
	items := []string{"a"}
	started, returned := make(chan struct{}), make(chan struct{})
	late := make(chan bool, 1)
	go func() {
		<-started
		mu.Lock()
		defer mu.Unlock()
		items = append(items, "b")
	}()
	_, err := f.Find(&items, func(i int) string {
		if i == 0 {
			close(started)
		} else {
			term.injectKey(tcell.KeyEsc, "", tcell.ModNone)
			late <- closedWithin(returned, 200*time.Millisecond)
		}
		return items[i]
	}, WithHotReloadLock(mu.RLocker()))
	close(returned)

	if <-late {
		t.Fatal("Find returned while itemFunc was running")
	}
	if !errors.Is(err, ErrAbort) {
		t.Errorf("Find error = %v, want %v", err, ErrAbort)
	}
}

// closedWithin reports whether ch is closed before d has passed.
func closedWithin(ch <-chan struct{}, d time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

func TestEnterAndTabIgnoreUnfilteredNewItems(t *testing.T) {
	t.Parallel()

	opt := defaultOption
	opt.query = "a"
	opt.multi = true
	f, term := initTestFinderTerm(t, []string{"ab", "ax"}, opt)
	f.syncUI = false
	items := []string{"ab", "ax", "a"}
	f.updateItems(items, allMatchedFor(items))
	term.injectKey(tcell.KeyTab, "", tcell.ModNone)
	term.injectKey(tcell.KeyEnter, "", tcell.ModNone)

	// No filter loop is running, so a wait could only end with the context.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, want := range []error{nil, errEntered} {
		if err := f.readKey(ctx); !errors.Is(err, want) {
			t.Fatalf("readKey error = %v, want %v", err, want)
		}
	}
	if got, err := f.selectedIndices(); err != nil || !slices.Equal(got, []int{1}) {
		t.Errorf("selectedIndices = %v, %v, want [1]", got, err)
	}
}

func TestPasteRefiltersAfterResize(t *testing.T) {
	t.Parallel()

	typed := func(s string) tcell.Event { return tcell.NewEventKey(tcell.KeyRune, s, tcell.ModNone) }
	cases := map[string]struct {
		typed string // pasted after the resize
		pass  bool   // a filter pass runs during the paste, as hot reload can request one
		want  string
	}{
		"same length, other text":       {typed: "y", want: "世世y"},
		"old text, list of the cut one": {typed: "世", pass: true, want: "世世世"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			opt := defaultOption
			opt.query = "世世世"
			f, term := initTestFinderTerm(t, []string{"世世世", "世世y"}, opt)
			read := func(e tcell.Event) {
				t.Helper()
				term.pushEvent(e)
				if err := f.readKey(context.Background()); err != nil {
					t.Fatalf("readKey: %v", err)
				}
			}

			read(tcell.NewEventPaste(true))
			term.setSize(8, 10)
			read(tcell.NewEventResize(8, 10))
			if got := string(f.state.input); got != "世世" {
				t.Fatalf("input after the resize = %q, want %q", got, "世世")
			}
			if c.pass {
				f.filter()
			}
			term.setSize(60, 10)
			read(typed(c.typed))
			read(tcell.NewEventPaste(false))

			if got := string(f.state.input); got != c.want {
				t.Fatalf("input = %q, want %q", got, c.want)
			}
			if got := len(f.eventCh); got != 1 {
				t.Errorf("refilter signals = %d, want 1", got)
			}
		})
	}
}

func TestSliceValue(t *testing.T) {
	t.Parallel()

	items := []string{"a", "b"}
	const (
		wantPointer = "the first argument must be a pointer to a slice, but got "
		wantSlice   = "the first argument must be a slice, but got "
	)
	cases := map[string]struct {
		slice     any
		hotReload bool
		wantErr   string
		wantLen   int
	}{
		"slice":                       {slice: items, wantLen: 2},
		"pointer with hot reload":     {slice: &items, hotReload: true, wantLen: 2},
		"pointer without hot reload":  {slice: &items, wantErr: wantSlice + "*[]string"},
		"nil without hot reload":      {slice: nil, wantErr: wantSlice + "<nil>"},
		"slice with hot reload":       {slice: items, hotReload: true, wantErr: wantPointer + "[]string"},
		"nil with hot reload":         {slice: nil, hotReload: true, wantErr: wantPointer + "<nil>"},
		"nil pointer with hot reload": {slice: (*[]string)(nil), hotReload: true, wantErr: wantPointer + "*[]string"},
		"pointer to non-slice":        {slice: new(int), hotReload: true, wantErr: wantPointer + "*int"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rv, err := sliceValue(c.slice, c.hotReload)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if rv.Len() != c.wantLen {
				t.Errorf("len = %d, want %d", rv.Len(), c.wantLen)
			}
		})
	}
}

func TestInitialQueryCursor(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		query        string
		wantX        int
		wantCX       int
		afterBS      string
		afterTypingX string
	}{
		"ascii":      {query: "ab", wantX: 2, wantCX: 2, afterBS: "a", afterTypingX: "abx"},
		"accent":     {query: "é", wantX: 1, wantCX: 1, afterBS: "", afterTypingX: "éx"},
		"wide runes": {query: "日本", wantX: 2, wantCX: 4, afterBS: "日", afterTypingX: "日本x"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, k := range []struct {
				ev   *tcell.EventKey
				want string
			}{
				{tcell.NewEventKey(tcell.KeyBackspace, "", tcell.ModNone), c.afterBS},
				{tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone), c.afterTypingX},
			} {
				o := defaultOption
				o.query = c.query
				f, term := initTestFinderTerm(t, []string{"a"}, o)
				if f.state.x != c.wantX || f.state.cursorX != c.wantCX {
					t.Fatalf("x, cursorX = %d, %d, want %d, %d", f.state.x, f.state.cursorX, c.wantX, c.wantCX)
				}
				term.pushEvent(k.ev)
				if err := f.readKey(context.Background()); err != nil {
					t.Fatalf("readKey: %v", err)
				}
				if got := string(f.state.input); got != k.want {
					t.Errorf("input = %q, want %q", got, k.want)
				}
			}
		})
	}
}

func TestPanicRestoresTerminal(t *testing.T) {
	boom := func() { panic("boom") }
	tests := map[string]struct {
		opts []Option
		run  func(f *finder)
	}{
		"start": {
			opts: []Option{WithQuery("a"), WithOnFilter(func(string, int) { boom() })},
		},
		"filter loop": {
			opts: []Option{WithOnFilter(func(string, int) { boom() })},
			run: func(f *finder) {
				f.requestRefilter()
				f.runFilterLoop(t.Context())
			},
		},
		"hot reload": {
			run: func(f *finder) {
				inited := make(chan struct{})
				close(inited)
				f.pollHotReload(t.Context(), inited, reflect.ValueOf([]string{"a"}), nil,
					func(int) string { boom(); return "" }, &sync.Mutex{})
			},
		},
		"preview, while holding stateMu": {
			opts: []Option{WithPreviewWindow(func(int, int, int) string { boom(); return "" })},
			run:  (*finder).paint,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			f, m := newMockedFinder()
			f.syncUI = false
			term := &finiTrackingTerm{terminalMock: m}
			f.term = term
			opt := defaultOption
			for _, o := range tc.opts {
				o(&opt)
			}
			defer func() {
				if r := recover(); r != "boom" {
					t.Errorf("recovered %v, want the original panic", r)
				}
				if !term.fini.Load() {
					t.Error("terminal was not restored")
				}
				if f.stateMu.TryLock() {
					t.Error("stateMu is free, so a draw could still run")
				}
			}()
			if err := f.initFinder([]string{"a"}, makeMatched(1), opt); err != nil {
				t.Fatal(err)
			}
			tc.run(f)
		})
	}
}
