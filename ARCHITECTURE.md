# go-fzfx architecture

How `fzfx` works inside: its main flow, files, matching, drawing, and the rules that changes must respect.
To use the library, see [README.md](README.md) and [AGENTS.md](AGENTS.md). The public API is described on [pkg.go.dev](https://pkg.go.dev/github.com/kaliv0/go-fzfx).

## Contents

1. [Overview](#1-overview)
2. [Main flows](#2-main-flows)
3. [Files](#3-files)
4. [State, goroutines and locks](#4-state-goroutines-and-locks)
5. [Keys and prompt](#5-keys-and-prompt)
6. [Filtering](#6-filtering)
7. [Matching and ranking](#7-matching-and-ranking)
8. [Layout and drawing](#8-layout-and-drawing)
9. [Hot reload](#9-hot-reload)
10. [Tests](#10-tests)
11. [Design rules](#11-design-rules)
12. [Limits and timings](#12-limits-and-timings)
13. [Known limitations and caveats](#13-known-limitations-and-caveats)

## 1. Overview

`fzfx` runs a fuzzy finder inside the calling program. The caller passes a slice and a function that turns an index into a label. `fzfx` takes over the terminal, lets the user search and pick, restores the terminal and returns the picked indexes.

```mermaid
flowchart LR
    caller["Your program"] -->|"slice, itemFunc, options"| finder["finder<br/>state and loops"]
    finder -->|"query, labels"| matching["matching<br/>tiers and order"]
    matching -->|"fuzzy matches only"| scoring["scoring<br/>Smith-Waterman"]
    finder <-->|"cells, key events"| tcell["tcell"]
    tcell <--> term["Terminal"]
    finder -->|"picked indexes"| caller
```

**Everything works on indexes.** The finder gets the labels from `itemFunc`, keeps copies and never looks at the items themselves. What it returns are indexes into the caller's slice, not into the filtered list.

Each call to `Find` or `FindMulti` creates its own `finder`. Nothing is kept between calls, except two pools of scratch memory for matching.

## 2. Main flows

### One session

1. `find` applies the options and checks that the first argument is a slice, or a pointer to one for hot reload.
2. It calls `itemFunc` for every index and keeps the labels.
3. `initFinder` opens the terminal, places the cursor or the preselection, and filters once if `WithQuery` is set.
4. With `WithSelectOne` and exactly one match, it returns that match without waiting for a key.
5. `runKeyLoop` draws, waits for a key and applies it, until the user accepts or cancels, or the context ends.
6. `close` stops pending draws and restores the terminal.
7. `find` cancels the session's context and waits for its goroutines. Then it returns.

**Enter, and Tab in `FindMulti`, always use the list of the current query.** If the filter pass for the last characters is not finished, the key waits for it. New items from hot reload do not count as a change here, so the user gets the item under the cursor.

| The session ends with | Result |
|---|---|
| Enter in `Find` | the item under the cursor |
| Enter in `FindMulti` | the selected items in the order they were selected, or the item under the cursor if none is |
| Enter without matches, Esc, Ctrl-C, Ctrl-D | `ErrAbort` |
| The context of `WithContext` ends | its error, sometimes wrapped, so check it with `errors.Is` |

### From a key to the screen

```mermaid
sequenceDiagram
    participant K as Key loop
    participant S as State
    participant F as Filter loop
    participant D as Draw timer
    K->>S: apply the key
    K->>F: request a filter pass
    K->>D: draw in 10 ms
    F->>S: copy query and labels
    Note over F: score without the lock
    F->>S: store matches, if nothing changed
    Note over F: WithOnFilter callback
    F->>D: draw now
    D->>S: read and paint
```

The query normally shows up at once, also when filtering takes longer. Only a slow preview delays it, or Enter or Tab waiting for the list. A filter pass is requested when the query changes, by a key, a paste or a resize, and when hot reload finds a change.

## 3. Files

| File | Does |
|---|---|
| `finder.go` | `Find`, `FindMulti`, the session, key handling, prompt editing |
| `filter.go` | Filter passes, cursor placement after them, taking over new items, callbacks |
| `layout.go` | Which row and column each part of the screen gets. Only arithmetic |
| `draw.go` | Painting: prompt, list, frames, preview |
| `option.go` | All public options |
| `tcell.go` | `terminal`, the small part of tcell that the finder uses |
| `mock.go` | A terminal in memory for the tests, not exported |
| `matching/` | Public package: finds and sorts the matches |
| `scoring/` | Public package: scores one fuzzy match |
| `example/` | Demos, a module of its own |

`finder` uses `matching`, and `matching` uses `scoring`. Never the other way round: both can be used without a terminal.

Where new code goes:

- **A new option:** `option.go`. Its zero value, or the value in `defaultOption`, keeps today's behavior.
- **A new key:** `handleKeyLocked`, or `editInputLocked` and `editWordLocked` for editing the prompt.
- **A new part of the screen:** first its rows in `layout.go`, then its painting in `draw.go`.
- **Which items match and in what order:** `matching`.

Three modules do the groundwork: [tcell](https://github.com/gdamore/tcell) controls the terminal, [go-runewidth](https://github.com/mattn/go-runewidth) measures how many columns a character takes, and [go-ansisgr](https://github.com/ktr0731/go-ansisgr) reads colors in the preview text.

## 4. State, goroutines and locks

### State

`state` holds what the user sees: all labels, the matches, the query, the cursor and the selection.

The list cursor has two numbers. `y` is the position in the list of matches, and `cursorY` is the row on the screen, counted from the prompt. Their difference is how far the list is scrolled. The prompt has the same pair: `x` counts characters and `cursorX` counts columns, because some characters are two columns wide.

### Goroutines

| Goroutine | Does | Ends |
|---|---|---|
| The caller's | `runKeyLoop` | when `Find` returns |
| Filter loop | runs the requested filter passes | with the session's context |
| Hot reload | looks for new items | with the session's context |
| Draw timer | paints the screen | `close` stops it |

`Find` **waits** for the filter and hot reload goroutines before it returns. So no callback and no `itemFunc` call comes later. The wait is at most the filter pass or the read of new items that is already running, including the callback or the caller's lock it waits for. The caller must therefore not hold the hot reload lock while waiting for `Find`, or both wait forever.

The terminal is already restored during this wait.

**If a callback panics**, `restoreOnPanic` restores the terminal first, then the panic goes on, so the error is readable. It empties tcell's event queues before that, because `Fini` blocks when they are full, and gives up after a second. It is deferred in `initFinder` and in every goroutine above except the caller's, where `close` does this.

### Locks

- `stateMu` protects the state. Functions whose name ends in `Locked` expect the caller to hold it.
- The lock from `WithHotReloadLock` belongs to the caller and protects the caller's slice.

When both are needed, `stateMu` is taken first. This happens in the preview callback, which runs under `stateMu` and may lock the caller's slice. The hot reload goroutine therefore releases the caller's lock before it takes `stateMu`.

### Callbacks

| Callback | Runs | May lock the caller's slice |
|---|---|---|
| `itemFunc` | on the caller's goroutine, and on the hot reload one. Under the caller's lock with hot reload | no, it is already locked |
| Preview | while drawing, under `stateMu` | yes |
| `WithPreselected` | at the start, after a filter pass in `Find`, for all unselected items in `FindMulti` after hot reload. Partly under `stateMu` | yes, for a short time |
| `WithOnFilter` | after each stored filter pass, without finder locks. Never twice at the same time | yes, for a short time |
| `WithOnCursor` | after each arrow or page key, also if the cursor could not move, without finder locks | yes, for a short time |

A slow preview holds up keys and drawing. Its text is therefore cached until the item, the terminal size or the matches change.

## 5. Keys and prompt

`readKey` waits for one event. `handleEventLocked` applies it under `stateMu`. The cursor callback and the request for a filter pass follow after the lock is released.

If Enter or Tab finds an outdated list, `awaitFilter` waits for the filter loop first. Esc, Ctrl-C and Ctrl-D still cancel at once. All other events are kept, and `readKey` applies them in order afterwards.

- **Moving** goes by screen direction. With the prompt at the top, "up" means towards the start of the list, otherwise towards its end.
- **Selecting** with Tab stores the index together with a running number, which gives the order of the result. The selection survives a new query.
- **Editing** knows the common shell keys, for example Ctrl-W, Ctrl-U and Alt-B. Ctrl-D cancels. Words are separated by spaces.
- **Input that does not fit** into the prompt line is not accepted. When the terminal gets narrower, the query is cut.

**Pasted text** does not act as keys if the terminal marks the start and end of a paste, which most do. In between, line breaks and tabs become spaces. Only Ctrl-C still cancels, in case the end marker never arrives. A paste filters once, at its end.

## 6. Filtering

`filter` works in three steps:

1. Copy query, labels and the previous matches under the lock.
2. Score them without the lock, because this can take long.
3. Store the result under the lock, but only if the query and the labels are still the same. If not, the result is dropped, and the change requests another pass.

`scoreMatches` reuses the last result where it can:

| What changed since the last pass | What is scored |
|---|---|
| The query is empty | nothing, all items in their order |
| Characters were added at the end of the query | the previous matches |
| Items were added | the new items |
| Both | the previous matches and the new items |
| Anything else | all items |

Afterwards `placeCursorLocked` puts the cursor on the first match if the query has changed, and keeps its position in the list if only the items have, so the item under it can change. In `Find`, the cursor goes to the first preselected item instead, as long as one matches.

If the user pushes past the last match, the step is remembered. When more matches arrive, the cursor moves on by itself. This makes loading further pages feel like scrolling.

## 7. Matching and ranking

An item matches if it contains all characters of the query in order. With `MatchExact` they must also be next to each other.

Matches are sorted by three keys:

1. **Tier:** equal to the query, starts with it, contains it in one piece, fuzzy.
2. **Score:** higher first. Only fuzzy matches have one.
3. **Index:** higher first, so among equal matches the later item comes first. This differs from the empty query, which shows all items by rising index.

**Upper and lower case.** `ModeSmart` ignores case until the query contains an upper-case letter. To ignore case, query and item are compared in lower case. Items of plain ASCII, the usual case, take a faster way that mostly needs no new string.

**The score** comes from the Smith-Waterman algorithm in `scoring`:

| Part | Value |
|---|---|
| Matching character | 5 |
| Different character | minus 1 |
| Matching character at the start of a word | 3 more |
| Starting a gap | minus 5 |
| Making it longer | minus 1 per character |

Words start at the beginning, after a space or after one of `( [ { / - _ .`. The best score is then squared and divided by the length of the item, so the shorter of two items that match equally well wins.

`Matched` also holds the range of the match, which the list uses to highlight it.

## 8. Layout and drawing

`newScreenLayout` computes the rows for one frame from the height, the header, the prompt position and the border option. It paints nothing, so it is tested on its own. The first match is always next to the prompt. With the prompt at the bottom, the list therefore grows upwards.

Each draw paints the whole screen again, and tcell sends only what has changed. The draw timer merges requests that arrive close together, so fast typing does not cause one draw per key.

- **Frames that do not fit** into the terminal are left out.
- **Long items** are cut with `…`, measured in columns.
- **Colors** of the finder itself are from the terminal's 16 colors, so they follow its theme.
- **The preview** is on the right. It understands color codes in its text, and either cuts or wraps long lines. The callback always gets the size of the whole terminal, not of the pane.

## 9. Hot reload

With `WithHotReloadLock`, `pollHotReload` compares the length of the caller's slice with the last one every 30 ms:

| The slice is | Then |
|---|---|
| longer | `itemFunc` is called for the new items only, the other labels are reused |
| shorter | all labels are read again |
| as long as before | nothing happens |

The caller's lock is held only for this step. `updateItems` then takes over the new labels, removes matches and selections that no longer exist, and requests a filter pass. In `FindMulti` it also applies `WithPreselected` to all items that are not selected.

Labels are never changed in place. Each change creates a new slice, so that a filter pass that is running can keep reading the old one.

## 10. Tests

| Kind | Where | Run with |
|---|---|---|
| Screens compared with saved ones | `finder_test.go`, files in `testdata/fixtures` | `make test` |
| Filtering, cursor, hot reload, callbacks | `filter_test.go` | `make test-race` |
| Layout and widths | `helper_test.go` | `make test` |
| Matching and scoring | `matching/`, `scoring/` | `make test` |
| Random keys | `chaos_test.go` | `make test-chaos` |
| Random preview text | `fuzz_test.go` | `go test -fuzz FuzzPreviewWindow .` |

Tests need no terminal. `useMockedTerminal` installs the one from `mock.go` and sets `syncUI`, which runs filtering and drawing directly instead of in the background. This makes the screens repeatable. Tests of the goroutines and locks turn `syncUI` off.

After an intended change of the screen, `go test . -update` writes the saved screens again. It deletes all of them first, so check the diff.

## 11. Design rules

Check these before changing the code they concern.

**State and locks**

- Scoring runs without `stateMu`.
- `stateMu` is never taken while holding the caller's lock.
- `WithOnFilter` and `WithOnCursor` run without finder locks.
- No callback and no `itemFunc` call runs after `Find` has returned. `find` waits for the filter and hot reload goroutines, and `close` stops the draw timer, which calls the preview.
- Enter and Tab never use the list of an older query.
- Every change of the query requests a filter pass, a paste at its end. Without it, Enter and Tab would wait forever.
- A filter result is stored only if the query and the labels have not changed.
- Labels and lists of matches are replaced, not changed in place, because a filter pass may still read them.
- Requesting a filter pass never blocks. A full queue may drop the request, because every pass reads the latest state.

**Terminal**

- Nothing is painted after `close`, because the terminal is already restored.
- Text marked as pasted never accepts or selects, and only Ctrl-C cancels.
- Widths are measured in columns, never in bytes or characters.

**API**

- Results are indexes into the caller's slice.
- Options keep their defaults, so that a call without options always behaves the same.
- The mocked terminal is not exported. `syncUI` is the only switch for it in production code.
- `matching` and `scoring` know nothing about the terminal.

## 12. Limits and timings

| What | Value | Where |
|---|---|---|
| Wait before drawing after a key | 10 ms | `keyDrawDelay` |
| Check for new items with hot reload | 30 ms | `hotReloadInterval` |
| After a panic: wait for the lock, empty the event queues, wait for the terminal in total | 100 ms, 200 ms, 1 s | `panicLockWait`, `panicDrainTime`, `panicRestoreWait` |
| Waiting filter requests | 30 | `initFinder` |
| Preview width | 1 to 99 percent, default 50 | `WithPreviewWidthPercent` |
| Query length | one line of the prompt | `promptInputMaxWidth` |

## 13. Known limitations and caveats

- **Linux and macOS only.** The package compiles elsewhere, but returns `ErrUnsupportedPlatform`.
- **One session at a time.** Two finders would compete for the same terminal.
- **Enter and Tab wait for the filter pass of the current query.** You normally do not notice it. With very long items, or a list of around 100,000 items that keeps growing, it can take seconds. Cancel keys still work.
- **Hot reload sees only the length.** Items changed in place are not noticed, and neither is a slice that got shorter and longer again within 30 ms.
- **After items were removed, the selection follows the index**, not the item that was selected.
- **Deselected items can come back.** In `FindMulti`, an item from `WithPreselected` that the user has deselected is selected again when hot reload finds a change.
- **A slow preview blocks the finder**, as it runs while drawing.
