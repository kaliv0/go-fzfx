//go:build chaos

package fzfx_test

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"

	"github.com/kaliv0/go-fzfx"
)

var (
	letters = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789一花二乃三玖四葉五月")
	tbkeys  = []tcell.Key{
		tcell.KeyCtrlA,
		tcell.KeyCtrlB,
		tcell.KeyCtrlE,
		tcell.KeyCtrlF,
		tcell.KeyBackspace,
		tcell.KeyTab,
		tcell.KeyCtrlJ,
		tcell.KeyCtrlK,
		tcell.KeyCtrlN,
		tcell.KeyCtrlP,
		tcell.KeyCtrlU,
		tcell.KeyCtrlW,
		tcell.KeyUp,
		tcell.KeyDown,
		tcell.KeyLeft,
		tcell.KeyRight,
	}
	keyMap = map[tcell.Key]string{
		tcell.KeyCtrlA:     "A",
		tcell.KeyCtrlB:     "B",
		tcell.KeyCtrlE:     "E",
		tcell.KeyCtrlF:     "F",
		tcell.KeyBackspace: "backspace",
		tcell.KeyTab:       "tab",
		tcell.KeyCtrlJ:     "J",
		tcell.KeyCtrlK:     "K",
		tcell.KeyCtrlN:     "N",
		tcell.KeyCtrlP:     "P",
		tcell.KeyCtrlU:     "U",
		tcell.KeyCtrlW:     "W",
		tcell.KeyUp:        "up",
		tcell.KeyDown:      "down",
		tcell.KeyLeft:      "left",
		tcell.KeyRight:     "right",
	}
)

var (
	out       = flag.String("chaosout", "chaos.out", "chaos error cases")
	hotReload = flag.Bool("hotreload", false, "enable hot-reloading")
	numCases  = flag.Int("numCases", 30, "number of test cases")
	numEvents = flag.Int("numEvents", 10, "number of events")
)

func randString(r *rand.Rand, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	n := r.Intn(maxRunes + 1)
	b := make([]rune, n)
	for i := range b {
		b[i] = letters[r.Intn(len(letters))]
	}
	return string(b)
}

// TestChaos runs randomized key-event stress cases against the mocked finder.
//
// Example:
//
//	go test -tags chaos -run '^TestChaos$' -numCases 10 -numEvents 10 .
func TestChaos(t *testing.T) {
	f, err := os.Create(*out)
	if err != nil {
		t.Fatalf("failed to create a chaos output file: %s", err)
	}
	defer f.Close()

	r := rand.New(rand.NewSource(time.Now().UnixNano()))

	for i := range r.Intn(*numCases) + 10 {
		// Keep event preload small relative to EventQ capacity.
		n := r.Intn(min(*numEvents, 10))
		events := make([]tcell.Event, n)
		for i := range n {
			if r.Intn(10) > 3 {
				events[i] = ch(letters[r.Intn(len(letters)-1)])
			} else {
				k := tbkeys[r.Intn(len(tbkeys)-1)]
				events[i] = key(input{k, rune(k), tcell.ModNone})
			}
		}

		var name string
		for _, e := range events {
			ek := e.(*tcell.EventKey)
			if s := ek.Str(); s != "" {
				name += s
			} else {
				name += "[" + keyMap[ek.Key()] + "]"
			}
		}
		if !utf8.ValidString(name) {
			name = fmt.Sprintf("case-%d", i)
		}

		t.Run(name, func(t *testing.T) {
			defer func() {
				if err := recover(); err != nil {
					fmt.Fprintln(f, name)
					t.Errorf("panicked: %s", name)
				}
			}()

			var mu sync.RWMutex
			// Per-case copy so hot-reload appends do not mutate the package fixture.
			items := slices.Clone(tracks)

			finder, term := fzfx.NewWithMockedTerminal()
			events = append(events, key(input{tcell.KeyEsc, rune(tcell.KeyEsc), tcell.ModNone}))

			term.SetEventsV2(events...)

			var (
				iface     interface{}
				promptStr = randString(r, 16)
				header    = randString(r, 16)
			)
			opts := []fzfx.Option{
				fzfx.WithPromptString(promptStr),
				fzfx.WithHeader(header),
			}
			if *hotReload {
				iface = &items
				opts = append(opts, fzfx.WithHotReloadLock(mu.RLocker()))
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go func() {
					for {
						select {
						case <-ctx.Done():
							return
						default:
							t := track{
								Name:   randString(r, 24),
								Artist: randString(r, 24),
								Album:  randString(r, 24),
							}
							mu.Lock()
							items = append(items, &t)
							mu.Unlock()
						}
					}
				}()
			} else {
				iface = items
			}

			_, err := finder.Find(
				iface,
				func(i int) string {
					return tracks[i].Name
				},
				append(
					opts,
					fzfx.WithPreviewWindow(func(i, width, height int) string {
						if i == -1 {
							return "not found"
						}
						mu.RLock()
						defer mu.RUnlock()
						return "Name: " + tracks[i].Name + "\nArtist: " + tracks[i].Artist
					}),
				)...,
			)
			if err != fzfx.ErrAbort {
				t.Fatalf("Find must return ErrAbort, but got '%s'", err)
			}

		})
	}
}
