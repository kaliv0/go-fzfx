package main

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	fzfx "github.com/kaliv0/go-fzfx"
	isatty "github.com/mattn/go-isatty"
)

func main() {
	if isatty.IsTerminal(os.Stdin.Fd()) {
		fmt.Println("please pipe lines into stdin, for example:")
		fmt.Println("  seq 1 100 | go run ./hotreload")
		return
	}

	var (
		slice  []string
		mut    sync.RWMutex
		filter atomic.Uint64
		cursor atomic.Uint64
		errc   = make(chan error, 1)
	)

	go func() {
		s := bufio.NewScanner(os.Stdin)
		for s.Scan() {
			mut.Lock()
			slice = append(slice, s.Text())
			mut.Unlock()
			// Slow appends so the live reload is visible in the TUI.
			time.Sleep(50 * time.Millisecond)
		}
		if err := s.Err(); err != nil {
			errc <- err
		}
	}()

	idxs, err := fzfx.FindMulti(
		&slice,
		func(i int) string {
			return slice[i]
		},
		fzfx.WithHotReloadLock(mut.RLocker()),
		fzfx.WithHeader("hot-reload from stdin"),
		fzfx.WithBorderedLayout(),
		fzfx.WithPromptPosition(fzfx.PromptPositionBottom),
		fzfx.WithOnFilter(func(string, int) {
			filter.Add(1)
		}),
		fzfx.WithOnCursor(func(string, int, int, bool) {
			cursor.Add(1)
		}),
	)

	select {
	case err := <-errc:
		fmt.Fprintln(os.Stderr, "reading stdin:", err)
	default:
	}

	if errors.Is(err, fzfx.ErrAbort) {
		fmt.Println("cancelled")
		return
	}
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("filter callbacks: %d\ncursor callbacks: %d\n", filter.Load(), cursor.Load())
	for _, idx := range idxs {
		fmt.Println(slice[idx])
	}
}
