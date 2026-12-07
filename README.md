<p align="center">
  <img src="assets/fzf.jpeg" alt="fzf" width="30%"/>
</p>

# go-fzfx

[![PkgGoDev](https://pkg.go.dev/badge/github.com/kaliv0/go-fzfx)](https://pkg.go.dev/github.com/kaliv0/go-fzfx)
[![GitHub Actions](https://github.com/kaliv0/go-fzfx/actions/workflows/build.yml/badge.svg)](https://github.com/kaliv0/go-fzfx/actions/workflows/build.yml)

`Fzfx` is a next iteration of [ktr0731/go-fuzzyfinder](https://github.com/ktr0731/go-fuzzyfinder). It is an fzf-like fuzzy finder packaged as a Go library, so a CLI can offer interactive picking without calling out to a separate binary.

```go
import "github.com/kaliv0/go-fzfx"
```

<p align="center">
  <img src="assets/demo.png" alt="demo" width="60%"/>
</p>

## Install

```bash
go get github.com/kaliv0/go-fzfx
```

Runs on Linux and macOS through [tcell/v3](https://github.com/gdamore/tcell).

## Quick start

Pass a slice and an `itemFunc` that turns an index into the string shown in the list. `Find` gives back one selected index. `FindMulti` gives back several: <Tab> toggles a row, <Enter> confirms.

```go
type Track struct {
    Name, Album, Artist string
}

tracks := []Track{
    {"foo", "album1", "artist1"},
    {"bar", "album1", "artist1"},
    {"baz", "album2", "artist2"},
}

idx, err := fzfx.Find(tracks, func(i int) string {
    return tracks[i].Name
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(tracks[idx])
```

```go
idxs, err := fzfx.FindMulti(tracks, func(i int) string {
    return tracks[i].Name
})
```

Runnable demos can be found under [`example/track`](example/track) and [`example/hotreload`](example/hotreload).

## Preview window

A preview pane can show more detail for whatever the cursor is on. When there is no selection, `i` is `-1`. `width` and `height` are the terminal size in runes.

```go
fzfx.Find(tracks, func(i int) string { return tracks[i].Name },
    fzfx.WithPreviewWindow(func(i, w, h int) string {
        if i == -1 {
            return ""
        }
        return fmt.Sprintf("Track: %s\nArtist: %s\nAlbum: %s",
            tracks[i].Name, tracks[i].Artist, tracks[i].Album)
    }),
    fzfx.WithPreviewWidthPercent(45), // 1-99, default 50
    fzfx.WithPreviewMaxLines(8),      // content rows when N is positive, full height otherwise
    fzfx.WithPreviewLineWrap(),       // default truncates with ..
)
```

## Matching

Matches are sorted in tiers: equality -> prefix -> contiguous substring -> fuzzy Smith-Waterman. Inside a tier the higher score comes first.

| Option | Effect |
|--------|--------|
| `WithMode(ModeSmart)` | default: case-insensitive until an uppercase rune shows up |
| `WithMode(ModeCaseSensitive)` or `ModeCaseInsensitive` | fixed case rules |
| `WithMatchStrategy(MatchFuzzy)` | default: gappy subsequence matches are fine |
| `WithMatchStrategy(MatchExact)` | contiguous substring only, no fuzzy scoring |

```go
fzfx.Find(tracks, func(i int) string { return tracks[i].Name },
    fzfx.WithMatchStrategy(fzfx.MatchExact),
    fzfx.WithMode(fzfx.ModeCaseInsensitive),
)
```

## Layout

```go
fzfx.Find(tracks, func(i int) string { return tracks[i].Name },
    fzfx.WithHeader("pick a track"),
    fzfx.WithPromptString("♪ "),
    fzfx.WithPromptPosition(fzfx.PromptPositionTop), // or PromptPositionBottom
    fzfx.WithCursorPosition(fzfx.CursorPositionBottom),
    fzfx.WithBorderedLayout(), // frames around list and prompt
)
```

## Initial state

```go
// Find: cursor lands on the first match of the predicate.
// FindMulti: every match starts checked.
fzfx.WithPreselected(func(i int) bool { return tracks[i].Name == "bar" })

fzfx.WithQuery("fo")     // text already in the prompt
fzfx.WithSelectOne()     // returns right away when exactly one item matches
fzfx.WithContext(ctx)    // parent can cancel and close the finder
```

## Hot reload

For a list that grows while the UI is open, pass a pointer to the slice plus an `RLocker`. Appends show up live. Shrinks trigger a rebuild. Same-length in-place edits are ignored. The finder already holds the lock across the snapshot, so `itemFunc` should not lock again. If there is a preview, the RLock belongs only inside that callback.

```go
var (
    items []string
    mu    sync.RWMutex
)

go func() {
    // append under mu.Lock()
}()

fzfx.FindMulti(&items, func(i int) string { return items[i] },
    fzfx.WithHotReloadLock(mu.RLocker()),
)
```

## Callbacks

These run after unlock on the filter or event goroutine. They should stay light and avoid IO, finder re-entry, and finder locks. A non-blocking send on a buffered channel is okay.

```go
fzfx.WithOnFilter(func(query string, matchCount int) { /* after each filter */ })

fzfx.WithOnCursor(func(query string, cursorIndex, matchCount int, moved bool) {
    // after arrow, page, or Tab moved is false at the bounds, including overscroll
})
```

## Options cheat sheet

| Option | Purpose |
|--------|---------|
| `WithPreviewWindow` | side pane for the current item |
| `WithPreviewWidthPercent` | preview width percent, default 50 |
| `WithPreviewMaxLines` | caps preview content rows |
| `WithPreviewLineWrap` | soft-wraps preview lines |
| `WithBorderedLayout` | frames around list and prompt |
| `WithPromptPosition` | prompt, header, and count at top or bottom |
| `WithCursorPosition` | initial matched cursor, near or far from the prompt |
| `WithPromptString` or `WithHeader` | prompt text and header line |
| `WithMode` or `WithMatchStrategy` | case mode and fuzzy vs exact |
| `WithPreselected`, `WithQuery`, or `WithSelectOne` | starting selection, query, or auto-pick |
| `WithHotReloadLock` | live slice growth |
| `WithOnFilter` or `WithOnCursor` | post-filter and post-cursor hooks |
| `WithContext` | parent cancellation |

## See also

For a full app built on `fzfx`, see [Homie](https://github.com/kaliv0/homie).

<p align="center">
  <img src="assets/sherlock.jpeg" alt="Sherlock" width="30%"/>
</p>
