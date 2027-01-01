# AGENTS.md — using go-fzfx in other projects

This file is for external agents integrating `go-fzfx` into a caller app.
For working on this repository itself, see `AGENTS.dev.md`.

## Identity

| | |
|--|--|
| Module | `github.com/kaliv0/go-fzfx` |
| Package import name | `fzfx` |
| Architecture | [ARCHITECTURE.md](ARCHITECTURE.md): main flows, files, design rules, limits |
| Docs | [README.md](README.md), [pkg.go.dev](https://pkg.go.dev/github.com/kaliv0/go-fzfx) |
| Demos | [`example/track`](example/track), [`example/hotreload`](example/hotreload) |
| Real app | [Homie](https://github.com/kaliv0/homie) |

```go
import "github.com/kaliv0/go-fzfx"
```

`go-fzfx` is a next iteration of [ktr0731/go-fuzzyfinder](https://github.com/ktr0731/go-fuzzyfinder). It embeds an fzf-like TUI in-process. Prefer it when the caller owns structured items, needs a preview pane, or should not depend on an external `fzf` binary.

## Platform and errors

- Supported: Linux, macOS. Elsewhere `Find` / `FindMulti` return `ErrUnsupportedPlatform`.
- Esc, Ctrl-C, Ctrl-D, or Enter with no matches -> `ErrAbort`.
- Prompt keys follow the shell: word movement, Ctrl-W, Ctrl-U, Ctrl-K. Ctrl-P / Ctrl-N move the selection.
- Pasted text is inserted as query text. Line breaks become spaces, so a paste never accepts or cancels.
- APIs are not goroutine-safe. Run one finder session at a time on a given finder path.
- Needs a real interactive terminal for production use. There is no public mock/terminal-test API — in-repo UI tests use unexported helpers only.

## Core API

```go
Find(slice any, itemFunc func(i int) string, opts ...Option) (int, error)
FindMulti(slice any, itemFunc func(i int) string, opts ...Option) ([]int, error)
```

- `slice` must be a slice, or a pointer to a slice when using hot reload.
- `itemFunc(i)` returns the display string for index `i` into that slice.
- Return values are indexes into the original slice, not the filtered view.
- `FindMulti`: Tab toggles selection, Enter confirms.

Always resolve indexes back through the caller's slice:

```go
idx, err := fzfx.Find(items, func(i int) string { return items[i].Label })
if errors.Is(err, fzfx.ErrAbort) {
    return nil // user cancelled
}
if err != nil {
    return err
}
chosen := items[idx]
```

## Integration recipes

### Preview for structured items

Use `WithPreviewWindow` when list labels collide or the user needs detail. `i == -1` means no selection. `width` / `height` are terminal size in runes. Preview callback args stay full terminal size even when the pane is narrower.

```go
fzfx.WithPreviewWindow(func(i, w, h int) string { ... })
fzfx.WithPreviewWidthPercent(45) // 1-99, default 50
fzfx.WithPreviewMaxLines(8)      // positive = content rows, <=0 = full height
fzfx.WithPreviewLineWrap()
```

### Matching

Default ranking tiers: equality -> prefix -> contiguous -> fuzzy Smith-Waterman.

- `WithMode(ModeSmart|ModeCaseSensitive|ModeCaseInsensitive)`
- `WithMatchStrategy(MatchFuzzy)` default, or `MatchExact` for contiguous substring only

Non-UI matching lives in `github.com/kaliv0/go-fzfx/matching` if the caller needs scores without opening a TUI.

### Layout and prompt

```go
WithHeader, WithPromptString, WithPromptPosition(PromptPositionTop|Bottom),
WithCursorPosition(CursorPositionTop|Bottom), WithBorderedLayout
```

### Initial state and cancellation

```go
WithPreselected(func(i int) bool) // Find: first match gets cursor. FindMulti: all matches start selected
WithQuery("initial")
WithSelectOne()                   // return immediately when exactly one item matches
WithContext(ctx)                  // parent cancel closes the UI
```

### Hot reload growing lists

1. Pass `&slice`, not `slice`.
2. Pass `WithHotReloadLock(mu.RLocker())`.
3. Append under `mu.Lock()`. Do not lock inside `itemFunc`.
4. If using preview, take the RLock only inside the preview callback.
5. Appends reload live. Shrinks rebuild. Same-length in-place edits are not observed.

### Callbacks for pagination / telemetry

```go
WithOnFilter(func(query string, matchCount int))
WithOnCursor(func(query string, cursorIndex, matchCount int, moved bool))
```

Rules agents must follow when wiring these:

- They run after unlock on the filter or event goroutine.
- Keep them light: avoid IO, finder re-entry, and finder locks.
- Non-blocking send on a buffered channel is the safe pattern.
- `moved == false` at bounds, including overscroll. Useful for load-more when cursor is at `matchCount-1` and `moved` is false.

## Option map

| Goal | Options |
|------|---------|
| Detail pane | `WithPreviewWindow`, `WithPreviewWidthPercent`, `WithPreviewMaxLines`, `WithPreviewLineWrap` |
| Look and feel | `WithBorderedLayout`, `WithPromptPosition`, `WithCursorPosition`, `WithPromptString`, `WithHeader` |
| Match behavior | `WithMode`, `WithMatchStrategy` |
| Start state | `WithPreselected`, `WithQuery`, `WithSelectOne` |
| Live data | `WithHotReloadLock` |
| Hooks | `WithOnFilter`, `WithOnCursor` |
| Cancel | `WithContext` |

## Common mistakes

- Importing path vs name: module is `github.com/kaliv0/go-fzfx`, package name is `fzfx`.
- Treating return values as filtered indexes. They are original-slice indexes.
- Locking in `itemFunc` under hot reload. Deadlock risk.
- Doing blocking work in `WithOnFilter` / `WithOnCursor`.
- Calling `Find` / `FindMulti` from inside those callbacks.
- Expecting Windows support.
- Looking for a public mock terminal API. There is none; apps must run against a real TTY.

## Suggested agent workflow

1. Confirm the caller is a Go CLI or TUI on Linux/macOS.
2. Model the item slice and `itemFunc` labels first.
3. Add preview if labels alone are ambiguous.
4. Add layout options only after the basic loop works.
5. Add hot reload or callbacks only when the product needs live growth or overscroll pagination.
6. Handle `ErrAbort` as a normal cancel path, not a hard failure, unless the product says otherwise.

When unsure about behavior, prefer [README.md](README.md) and the `example/` programs over guessing option combinations.
