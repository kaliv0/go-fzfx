package fzfx_test

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/google/go-cmp/cmp"

	"github.com/kaliv0/go-fzfx"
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
	_, err := fzfx.Find(
		tracks,
		func(i int) string {
			return tracks[i].Name
		},
		fzfx.WithPreviewWindow(func(i, width, height int) string {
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
		opts   []fzfx.Option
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
		"backspace empty": {events: keys(input{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone})},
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
		"delete empty": {
			events: keys([]input{
				{tcell.KeyCtrlA, 'A', tcell.ModCtrl},
				{tcell.KeyDelete, rune(tcell.KeyDelete), tcell.ModNone},
			}...),
		},
		"ctrl-e": {
			events: append(runes("恋をしたのは"), keys([]input{
				{tcell.KeyCtrlA, 'A', tcell.ModCtrl},
				{tcell.KeyCtrlE, 'E', tcell.ModCtrl},
			}...)...),
		},
		"ctrl-w":       {events: append(runes("ハロ / ハワユ"), keys(input{tcell.KeyCtrlW, 'W', tcell.ModCtrl})...)},
		"ctrl-w empty": {events: keys(input{tcell.KeyCtrlW, 'W', tcell.ModCtrl})},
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
		"pg-up twice": {
			events: keys([]input{
				{tcell.KeyPgUp, rune(tcell.KeyPgUp), tcell.ModNone},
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
		"pg-dn twice": {
			events: keys([]input{
				{tcell.KeyPgUp, rune(tcell.KeyPgUp), tcell.ModNone},
				{tcell.KeyPgUp, rune(tcell.KeyPgUp), tcell.ModNone},
				{tcell.KeyPgDn, rune(tcell.KeyPgDn), tcell.ModNone},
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
		"tab doesn't work": {events: keys(input{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone})},
		"backspace doesnt change x if cursorX is 0": {
			events: append(runes("a"), keys([]input{
				{tcell.KeyCtrlA, 'A', tcell.ModCtrl},
				{tcell.KeyBackspace, rune(tcell.KeyBackspace), tcell.ModNone},
				{tcell.KeyCtrlF, 'F', tcell.ModCtrl},
			}...)...),
		},
		"cursor begins at top": {opts: []fzfx.Option{fzfx.WithCursorPosition(fzfx.CursorPositionTop)}},
		"header line":          {opts: []fzfx.Option{fzfx.WithHeader("Search?")}},
		"header line which exceeds max charaters": {opts: []fzfx.Option{fzfx.WithHeader("Waht do you want to search for?")}},
		"prompt top": {opts: []fzfx.Option{fzfx.WithPromptPosition(fzfx.PromptPositionTop)}},
		"prompt top header": {opts: []fzfx.Option{
			fzfx.WithPromptPosition(fzfx.PromptPositionTop),
			fzfx.WithHeader("Search?"),
		}},
		"prompt top cursor begins at top": {opts: []fzfx.Option{
			fzfx.WithPromptPosition(fzfx.PromptPositionTop),
			fzfx.WithCursorPosition(fzfx.CursorPositionTop),
		}},
		"header arrow up-down": {
			opts:   []fzfx.Option{fzfx.WithHeader("Search?")},
			events: keys(append(repeatKey(tcell.KeyUp, 7), repeatKey(tcell.KeyDown, 1)...)...),
		},
		"header pg-up-dn": {
			opts:   []fzfx.Option{fzfx.WithHeader("Search?")},
			events: keys(append(repeatKey(tcell.KeyPgUp, 2), repeatKey(tcell.KeyPgDn, 1)...)...),
		},
		"prompt top arrow up-down": {
			opts:   []fzfx.Option{fzfx.WithPromptPosition(fzfx.PromptPositionTop)},
			events: keys(append(repeatKey(tcell.KeyDown, 2), repeatKey(tcell.KeyUp, 1)...)...),
		},
		"prompt top header arrow up-down": {
			opts: []fzfx.Option{
				fzfx.WithPromptPosition(fzfx.PromptPositionTop),
				fzfx.WithHeader("Search?"),
			},
			events: keys(append(repeatKey(tcell.KeyDown, 7), repeatKey(tcell.KeyUp, 1)...)...),
		},
		"prompt top header pg-up-dn": {
			opts: []fzfx.Option{
				fzfx.WithPromptPosition(fzfx.PromptPositionTop),
				fzfx.WithHeader("Search?"),
			},
			events: keys(append(repeatKey(tcell.KeyPgDn, 2), repeatKey(tcell.KeyPgUp, 1)...)...),
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			events := c.events

			f, term := fzfx.NewWithMockedTerminal()
			events = append(events, key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone}))
			term.SetEvents(events...)

			opts := append(
				c.opts,
				fzfx.WithPreviewWindow(func(i, width, height int) string {
					if i == -1 {
						return "not found"
					}
					return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
				}),
				fzfx.WithMode(fzfx.ModeCaseSensitive),
			)

			assertWithGolden(t, func(t *testing.T) string {
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					opts...,
				)
				if !errors.Is(err, fzfx.ErrAbort) {
					t.Fatalf("Find must return ErrAbort, but got '%s'", err)
				}

				res := term.GetResult()
				return res
			})
		})
	}
}

func TestFind_hotReload(t *testing.T) {
	t.Parallel()

	f, term := fzfx.NewWithMockedTerminal()
	events := append(runes("adrena"), keys(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone})...)
	term.SetEvents(events...)

	var mu sync.RWMutex
	assertWithGolden(t, func(t *testing.T) string {
		_, err := f.Find(
			&tracks,
			func(i int) string {
				return tracks[i].Name
			},
			fzfx.WithPreviewWindow(func(i, width, height int) string {
				mu.RLock()
				defer mu.RUnlock()
				if i == -1 {
					return "not found"
				}
				return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
			}),
			fzfx.WithMode(fzfx.ModeCaseSensitive),
			fzfx.WithHotReloadLock(mu.RLocker()),
		)
		if !errors.Is(err, fzfx.ErrAbort) {
			t.Fatalf("Find must return ErrAbort, but got '%s'", err)
		}

		res := term.GetResult()
		return res
	})
}

// TestFind_hotReloadLiveGrowth covers the Find poller path: append under the
// hot-reload lock, wait for syncHotReloadItems → updateItems → filter, then select.
func TestFind_hotReloadLiveGrowth(t *testing.T) {
	t.Parallel()

	items := []string{"apple", "apricot"}
	var mu sync.RWMutex

	f, term := fzfx.NewWithMockedTerminal()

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
			fzfx.WithHotReloadLock(mu.RLocker()),
			fzfx.WithQuery("ban"),
			fzfx.WithOnFilter(func(_ string, matchCount int) {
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
			term.InjectKey(tcell.KeyEnter, "", tcell.ModNone)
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
			term.InjectKey(tcell.KeyEsc, "", tcell.ModNone)
			<-resultCh
			t.Fatal("timed out waiting for hot-reload poller to observe slice growth")
		case <-time.After(20 * time.Millisecond):
			// Mocked terminals drain eventCh only after readKey; poke to run syncPendingFilter.
			term.InjectKey(tcell.KeyLeft, "", tcell.ModNone)
		}
	}
}

func TestFind_enter(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		events   []tcell.Event
		expected int
	}{
		"initial":                      {events: keys(input{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone}), expected: 0},
		"mode smart to case-sensitive": {events: runes("JI"), expected: 7},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			events := c.events

			f, term := fzfx.NewWithMockedTerminal()
			events = append(events, key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
			term.SetEvents(events...)

			idx, err := f.Find(
				tracks,
				func(i int) string {
					return tracks[i].Name
				},
			)

			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if idx != c.expected {
				t.Errorf("expected index: %d, but got %d", c.expected, idx)
			}
		})
	}
}

func TestFind_enterEdges(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		items   []string
		events  []tcell.Event
		wantIdx int
		abort   bool
	}{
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

			f, term := fzfx.NewWithMockedTerminal()
			events := append(append([]tcell.Event{}, c.events...), key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
			term.SetEvents(events...)

			idx, err := f.Find(
				c.items,
				func(i int) string {
					return c.items[i]
				},
			)
			if c.abort {
				if !errors.Is(err, fzfx.ErrAbort) {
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

func TestFind_WithPreviewWindow(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		previewString string
	}{
		"normal":                   {previewString: "foo"},
		"multiline":                {previewString: "foo\nbar"},
		"overflowed line":          {previewString: strings.Repeat("foo", 1000)},
		"SGR":                      {previewString: "a\x1b[1mb\x1b[0;31mc\x1b[0;42md\x1b[0;38;5;139me\x1b[0;48;5;229mf\x1b[0;38;2;10;200;30mg\x1b[0;48;2;255;200;100mh"},
		"SGR with overflowed line": {previewString: "a\x1b[1mb\x1b[0;31mc\x1b[0;42md\x1b[0;38;5;139me\x1b[0;48;5;229mf\x1b[0;38;2;10;200;30mg\x1b[0;48;2;255;200;100mh\x1b[m" + strings.Repeat("foo", 1000)},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := fzfx.NewWithMockedTerminal()
			events := []tcell.Event{key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone})}
			term.SetEvents(events...)

			assertWithGolden(t, func(t *testing.T) string {
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					fzfx.WithPreviewWindow(func(i, w, h int) string {
						return c.previewString
					}),
				)

				if err != nil {
					t.Fatalf("Find must not return an error, but got '%s'", err)
				}

				res := term.GetResult()
				return res
			})
		})
	}
}

func TestFind_WithPreviewWidthPercent(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		percent int
		events  []tcell.Event
	}{
		"30 percent": {percent: 30},
		"70 percent": {percent: 70},
		"narrow terminal clamp": {
			percent: 99,
			events:  []tcell.Event{tcell.NewEventResize(10, 10)},
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := fzfx.NewWithMockedTerminal()
			events := append(append([]tcell.Event{}, c.events...), key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
			term.SetEvents(events...)

			assertWithGolden(t, func(t *testing.T) string {
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					fzfx.WithPreviewWindow(func(i, w, h int) string {
						return "foo"
					}),
					fzfx.WithPreviewWidthPercent(c.percent),
				)
				if err != nil {
					t.Fatalf("Find must not return an error, but got '%s'", err)
				}
				return term.GetResult()
			})
		})
	}
}

func TestFind_WithPreviewMaxLines(t *testing.T) {
	t.Parallel()

	previewLines := strings.Join([]string{
		"line1", "line2", "line3", "line4", "line5",
		"line6", "line7", "line8", "line9", "line10",
	}, "\n")

	cases := map[string]struct {
		maxLines int
		opts     []fzfx.Option
	}{
		"prompt bottom": {
			maxLines: 3,
		},
		"prompt top": {
			maxLines: 3,
			opts:     []fzfx.Option{fzfx.WithPromptPosition(fzfx.PromptPositionTop)},
		},
		"clamp to terminal height": {
			maxLines: 20,
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := fzfx.NewWithMockedTerminal()
			events := []tcell.Event{key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone})}
			term.SetEvents(events...)

			assertWithGolden(t, func(t *testing.T) string {
				opts := append([]fzfx.Option{
					fzfx.WithPreviewWindow(func(i, w, h int) string {
						return previewLines
					}),
					fzfx.WithPreviewMaxLines(c.maxLines),
				}, c.opts...)
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					opts...,
				)
				if err != nil {
					t.Fatalf("Find must not return an error, but got '%s'", err)
				}
				return term.GetResult()
			})
		})
	}
}

func TestFind_WithPreviewLineWrap(t *testing.T) {
	t.Parallel()

	longLine := strings.Repeat("abcdefghi ", 20)

	cases := map[string]struct {
		preview string
		opts    []fzfx.Option
	}{
		"long line": {
			preview: longLine,
		},
		"max lines clip": {
			preview: longLine,
			opts:    []fzfx.Option{fzfx.WithPreviewMaxLines(2)},
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := fzfx.NewWithMockedTerminal()
			events := []tcell.Event{key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone})}
			term.SetEvents(events...)

			assertWithGolden(t, func(t *testing.T) string {
				opts := append([]fzfx.Option{
					fzfx.WithPreviewWindow(func(i, w, h int) string {
						return c.preview
					}),
					fzfx.WithPreviewLineWrap(),
				}, c.opts...)
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					opts...,
				)
				if err != nil {
					t.Fatalf("Find must not return an error, but got '%s'", err)
				}
				return term.GetResult()
			})
		})
	}
}

func TestFind_WithBorderedLayout(t *testing.T) {
	t.Parallel()

	previewLines := strings.Join([]string{
		"line1", "line2", "line3", "line4", "line5",
	}, "\n")

	cases := map[string]struct {
		opts []fzfx.Option
	}{
		"prompt bottom": {},
		"prompt top": {
			opts: []fzfx.Option{fzfx.WithPromptPosition(fzfx.PromptPositionTop)},
		},
		"with preview": {
			opts: []fzfx.Option{
				fzfx.WithPreviewWindow(func(i, w, h int) string {
					return "Name: preview\nArtist: test"
				}),
			},
		},
		"with preview max lines": {
			opts: []fzfx.Option{
				fzfx.WithPreviewWindow(func(i, w, h int) string {
					return previewLines
				}),
				fzfx.WithPreviewMaxLines(3),
			},
		},
		"prompt top with preview": {
			opts: []fzfx.Option{
				fzfx.WithPromptPosition(fzfx.PromptPositionTop),
				fzfx.WithPreviewWindow(func(i, w, h int) string {
					return "Name: preview\nArtist: test"
				}),
			},
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, term := fzfx.NewWithMockedTerminal()
			events := []tcell.Event{key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone})}
			term.SetEvents(events...)

			assertWithGolden(t, func(t *testing.T) string {
				opts := append([]fzfx.Option{fzfx.WithBorderedLayout()}, c.opts...)
				_, err := f.Find(
					tracks,
					func(i int) string {
						return tracks[i].Name
					},
					opts...,
				)
				if !errors.Is(err, fzfx.ErrAbort) {
					t.Fatalf("Find must return ErrAbort, but got '%s'", err)
				}
				return term.GetResult()
			})
		})
	}
}

func TestFind_withContext(t *testing.T) {
	t.Parallel()

	f, term := fzfx.NewWithMockedTerminal()
	events := append(runes("adrena"), keys(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone})...)
	term.SetEvents(events...)

	cancelledCtx, cancelFunc := context.WithCancel(context.Background())
	cancelFunc()

	assertWithGolden(t, func(t *testing.T) string {
		_, err := f.Find(
			tracks,
			func(i int) string {
				return tracks[i].Name
			},
			fzfx.WithContext(cancelledCtx),
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Find must return ErrAbort, but got '%s'", err)
		}

		res := term.GetResult()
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
		f, term := fzfx.NewWithMockedTerminal()
		term.SetEvents(events...)

		assertWithGolden(t, func(t *testing.T) string {
			idx, err := f.Find(things, thingFunc)
			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if idx != 0 {
				t.Errorf("expected index: 0, but got %d", idx)
			}
			res := term.GetResult()
			return res
		})
	})

	t.Run("has initial query", func(t *testing.T) {
		f, term := fzfx.NewWithMockedTerminal()
		term.SetEvents(events...)

		assertWithGolden(t, func(t *testing.T) string {
			idx, err := f.Find(things, thingFunc, fzfx.WithQuery("three2"))

			if err != nil {
				t.Fatalf("Find must not return an error, but got '%s'", err)
			}
			if idx != 1 {
				t.Errorf("expected index: 1, but got %d", idx)
			}
			res := term.GetResult()
			return res
		})
	})
}

func TestFind_WithSelectOne(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		things   []string
		moreOpts []fzfx.Option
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
			moreOpts: []fzfx.Option{
				fzfx.WithQuery("two"),
			},
			expected: 1,
		},
	}

	for name, c := range cases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, term := fzfx.NewWithMockedTerminal()
			term.SetEvents(key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone}))

			assertWithGolden(t, func(t *testing.T) string {
				idx, err := f.Find(
					c.things,
					func(i int) string {
						return c.things[i]
					},
					append(c.moreOpts, fzfx.WithSelectOne())...,
				)
				if c.abort {
					if !errors.Is(err, fzfx.ErrAbort) {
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
				res := term.GetResult()
				return res
			})
		})
	}
}

func TestFind_error(t *testing.T) {
	t.Parallel()

	t.Run("not a slice", func(t *testing.T) {
		t.Parallel()

		f := fzfx.New()
		_, err := f.Find("", func(i int) string { return "" })
		if err == nil {
			t.Error("Find must return an error, but got nil")
		}
	})

	t.Run("itemFunc is nil", func(t *testing.T) {
		t.Parallel()

		f := fzfx.New()
		_, err := f.Find([]string{}, nil)
		if err == nil {
			t.Error("Find must return an error, but got nil")
		}
	})
}

func TestFindMulti(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		events   []tcell.Event
		expected []int
		abort    bool
		opts     []fzfx.Option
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
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
		}...), expected: []int{1, 0}},
		"toggle": {events: keys([]input{
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
			{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
		}...), expected: []int{0}},
		"prompt top tab toward near-prompt": {
			opts: []fzfx.Option{fzfx.WithPromptPosition(fzfx.PromptPositionTop)},
			events: keys([]input{
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
				{tcell.KeyDown, rune(tcell.KeyDown), tcell.ModNone},
				{tcell.KeyTab, rune(tcell.KeyTab), tcell.ModNone},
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

			f, term := fzfx.NewWithMockedTerminal()
			events = append(events, key(input{tcell.KeyEnter, rune(tcell.KeyEnter), tcell.ModNone}))
			term.SetEvents(events...)

			opts := append([]fzfx.Option{
				fzfx.WithPreviewWindow(func(i, width, height int) string {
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
				if !errors.Is(err, fzfx.ErrAbort) {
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
			f, term := fzfx.NewWithMockedTerminal()
			term.SetEvents(events...)

			_, err := f.Find(
				tracks,
				itemFunc,
				fzfx.WithPreviewWindow(previewWindow),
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
			f, term := fzfx.NewWithMockedTerminal()
			term.SetEvents(events...)

			var mu sync.RWMutex
			_, err := f.Find(
				&tracks,
				itemFunc,
				fzfx.WithPreviewWindow(previewWindow),
				fzfx.WithHotReloadLock(mu.RLocker()),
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
