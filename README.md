# go-fzfx

[![PkgGoDev](https://pkg.go.dev/badge/github.com/kaliv0/go-fzfx)](https://pkg.go.dev/github.com/kaliv0/go-fzfx)
[![GitHub Actions](https://github.com/kaliv0/go-fzfx/workflows/main/badge.svg)](https://github.com/kaliv0/go-fzfx/actions)

Fork of [ktr0731/go-fuzzyfinder](https://github.com/ktr0731/go-fuzzyfinder) used by [Homie](https://github.com/kaliv0/homie). The Go module path is `github.com/kaliv0/go-fzfx`; the import package name remains `fzfx`.

```go
import fzfx "github.com/kaliv0/go-fzfx"
```

`go-fzfx` is a Go library that provides fuzzy-finding with an fzf-like terminal user interface.

This fork adds:

- `WithOnFilter` — callback after each filter pass `(query, matchCount)`
- `WithOnCursor` — callback after cursor keys `(query, cursorIndex, matchCount, moved)`; runs after unlock, skips typing; `moved` is false when stuck at a bound (overscroll)
- `WithPromptPosition` — prompt/header/count at top or bottom
- `WithPreviewWidthPercent` — preview pane width as a percent of the terminal
- Always-on tiered ranking: exact > prefix > contiguous > fuzzy
- `WithMatchStrategy` / `MatchExact` — contiguous substring matching that skips Smith-Waterman
- `WithPreviewMaxLines` — shrink preview frame to N content rows, prompt-aligned (`<= 0` keeps full height)
- `WithPreviewLineWrap` — soft-wrap long preview lines inside the pane (default stays truncate with `..`)
- `WithBorderedLayout` — opt-in bare frames around the item list and prompt line
- Incremental filter for append-only item growth and query-suffix append (internal; full rescan otherwise)

See [PLAN.md](PLAN.md) for the full roadmap and design notes.

![](https://user-images.githubusercontent.com/12953836/52424222-e1edc900-2b3c-11e9-8158-8e193844252a.png)

## Installation
``` bash
$ go get github.com/kaliv0/go-fzfx
```

## Compatibility

Runtime depends on [tcell/v3](https://github.com/gdamore/tcell). Supported platforms are Linux and macOS. Windows is unsupported; `Find` / `FindMulti` return `ErrUnsupportedPlatform` on other OSes.

`Find`, `FindMulti`, and option APIs stay stable. The break is mock and testing helpers:

- `TerminalMock` no longer embeds tcell's `SimulationScreen`, so inherited `PostEvent`, `ChannelEvents`, and inherited `InjectKey` are gone.
- Use `PushEvent` (replaces `PostEvent`), owned `InjectKey`, and `SetEventsV2` with v3 event constructors (`NewEventKey` string form).

## Usage
`go-fzfx` provides two functions, `Find` and `FindMulti`.
`FindMulti` can select multiple lines. It is similar to `fzf -m`.

This is [an example](https://github.com/kaliv0/go-fzfx/blob/main/example/track/main.go) of `FindMulti`.

``` go
type Track struct {
    Name      string
    AlbumName string
    Artist    string
}

var tracks = []Track{
    {"foo", "album1", "artist1"},
    {"bar", "album1", "artist1"},
    {"foo", "album2", "artist1"},
    {"baz", "album2", "artist2"},
    {"baz", "album3", "artist2"},
}

func main() {
    idx, err := fzfx.FindMulti(
        tracks,
        func(i int) string {
            return tracks[i].Name
        },
        fzfx.WithPreviewWindow(func(i, w, h int) string {
            if i == -1 {
                return ""
            }
            return fmt.Sprintf("Track: %s (%s)\nAlbum: %s",
                tracks[i].Name,
                tracks[i].Artist,
                tracks[i].AlbumName)
        }))
    if err != nil {
        log.Fatal(err)
    }
    fmt.Printf("selected: %v\n", idx)
}
```

The execution result prints selected item's indexes.

### Preselecting items

You can preselect items using the `WithPreselected` option. It works in both `Find` and `FindMulti`.

``` go
// Single selection mode
// The cursor will be positioned on the first item that matches the predicate
idx, err := fzfx.Find(
    tracks,
    func(i int) string {
        return tracks[i].Name
    },
    fzfx.WithPreselected(func(i int) bool {
        return tracks[i].Name == "bar"
    }),
)

// Multi selection mode
// All items that match the predicate will be selected initially
idxs, err := fzfx.FindMulti(
    tracks,
    func(i int) string {
        return tracks[i].Name
    },
    fzfx.WithPreselected(func(i int) bool {
        return tracks[i].Artist == "artist2"
    }),
)
```

## Motivation

The Motivation section below is inherited from upstream and continues that design rationale; `go-fzfx` did not originate the library.

Fuzzy-finder command-line tools such that
[fzf](https://github.com/junegunn/fzf), [fzy](https://github.com/jhawthorn/fzy), or [skim](https://github.com/lotabout/skim)
are very powerful to find out specified lines interactively.
However, there are limits to deal with fuzzy-finder's features in several cases.

First, it is hard to distinguish between two or more entities that have the same text.
In the example of ktr0731/itunes-cli, it is possible to conflict tracks such that same track names, but different artists.
To avoid such conflicts, we have to display the artist names with each track name.
It seems like the problem has been solved, but it still has the problem.
It is possible to conflict in case of same track names, same artists, but other albums, which each track belongs to.
This problem is difficult to solve because pipes and filters are row-based mechanisms, there are no ways to hold references that point list entities.

The second issue occurs in the case of incorporating a fuzzy-finder as one of the main features in a command-line tool such that [enhancd](https://github.com/b4b4r07/enhancd) or [itunes-cli](https://github.com/ktr0731/itunes-cli).
Usually, these tools require that it has been installed one fuzzy-finder as a precondition.
In addition, to deal with the fuzzy-finder, an environment variable configuration such that `export TOOL_NAME_FINDER=fzf` is required.
It is a bother and complicated.

`go-fzfx` resolves above issues.
Dealing with the first issue, `go-fzfx` provides the preview-window feature (See an example in [Usage](#usage)).
Also, by using `go-fzfx`, built tools don't require any fuzzy-finders.

## See Also
- [Fuzzy-finder as a Go library](https://medium.com/@ktr0731/fuzzy-finder-as-a-go-library-590b7458200f)
- [(Japanese) fzf ライクな fuzzy-finder を提供する Go ライブラリを書いた](https://syfm.hatenablog.com/entry/2019/02/09/120000)
