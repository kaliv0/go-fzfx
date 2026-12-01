package fuzzyfinder

import (
	"fmt"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/ktr0731/go-ansisgr"
	runewidth "github.com/mattn/go-runewidth"
)

// _draw is used from draw with a timer.
func (f *finder) _draw() {
	width, height := f.term.Size()
	f.term.Clear()

	maxWidth := width
	if f.opt.previewFunc != nil {
		maxWidth = previewSplitX(width, f.opt.previewWidthPercent) - 1
	}

	hasHeader := len(f.opt.header) > 0
	lay := newScreenLayout(height, hasHeader, f.opt.promptPosition)

	// prompt line
	var promptLinePad int

	for _, r := range f.opt.promptString {
		style := tcell.StyleDefault.
			Foreground(tcell.ColorBlue).
			Background(tcell.ColorDefault)

		f.term.SetContent(promptLinePad, lay.promptY, r, nil, style)
		promptLinePad++
	}
	var r rune
	var w int
	for _, r = range f.state.input {
		style := tcell.StyleDefault.
			Foreground(tcell.ColorDefault).
			Background(tcell.ColorDefault).
			Bold(true)

		// Add a space between the prompt marker and runes.
		f.term.SetContent(promptLinePad+w, lay.promptY, r, nil, style)
		w += runewidth.RuneWidth(r)
	}
	f.term.ShowCursor(promptLinePad+f.state.cursorX, lay.promptY)

	// Header line
	if hasHeader {
		w = 0
		for _, r := range runewidth.Truncate(f.opt.header, maxWidth-2, "..") {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorGreen).
				Background(tcell.ColorDefault)
			f.term.SetContent(2+w, lay.headerY, r, nil, style)
			w += runewidth.RuneWidth(r)
		}
	}

	// Number line
	for i, r := range fmt.Sprintf("%d/%d", len(f.state.matched), len(f.state.items)) {
		style := tcell.StyleDefault.
			Foreground(tcell.ColorYellow).
			Background(tcell.ColorDefault)

		f.term.SetContent(2+i, lay.countY, r, nil, style)
	}

	// Item lines
	matched := f.state.matched
	offset := f.state.cursorY
	y := f.state.y
	// From the first item nearest the prompt in the item lines to the end.
	matched = matched[y-offset:]

	for i, m := range matched {
		if i > lay.maxCursorY {
			break
		}
		row := lay.itemY(i)
		if i == f.state.cursorY {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorRed).
				Background(tcell.ColorBlack)

			f.term.SetContent(0, row, '>', nil, style)
			f.term.SetContent(1, row, ' ', nil, style)
		}

		if f.opt.multi {
			if _, ok := f.state.selection[m.Idx]; ok {
				style := tcell.StyleDefault.
					Foreground(tcell.ColorRed).
					Background(tcell.ColorBlack)

				f.term.SetContent(1, row, '>', nil, style)
			}
		}

		var posIdx int
		w := 2
		for j, r := range []rune(f.state.items[m.Idx]) {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorDefault).
				Background(tcell.ColorDefault)
			// Highlight selected strings.
			hasHighlighted := false
			if posIdx < len(f.state.input) {
				from, to := m.Pos[0], m.Pos[1]
				if !(from == -1 && to == -1) && (from <= j && j <= to) {
					if unicode.ToLower(f.state.input[posIdx]) == unicode.ToLower(r) {
						style = tcell.StyleDefault.
							Foreground(tcell.ColorGreen).
							Background(tcell.ColorDefault)
						hasHighlighted = true
						posIdx++
					}
				}
			}
			if i == f.state.cursorY {
				if hasHighlighted {
					style = tcell.StyleDefault.
						Foreground(tcell.ColorDarkCyan).
						Bold(true).
						Background(tcell.ColorBlack)
				} else {
					style = tcell.StyleDefault.
						Foreground(tcell.ColorYellow).
						Bold(true).
						Background(tcell.ColorBlack)
				}
			}

			rw := runewidth.RuneWidth(r)
			// Shorten item cells.
			if w+rw+2 > maxWidth {
				f.term.SetContent(w, row, '.', nil, style)
				f.term.SetContent(w+1, row, '.', nil, style)
				break
			} else {
				f.term.SetContent(w, row, r, nil, style)
				w += rw
			}
		}
	}
}

func previewSplitX(width, percent int) int {
	const minSplit, minPreview = 2, 4
	p := min(99, max(1, percent))
	// percent is preview width, so the list-side split is the complement.
	raw := width * (100 - p) / 100
	if width < minSplit+minPreview {
		return max(1, min(width-1, raw))
	}
	return max(minSplit, min(width-minPreview, raw))
}

func (f *finder) _drawPreview() {
	if f.opt.previewFunc == nil {
		return
	}

	width, height := f.term.Size()
	splitX := previewSplitX(width, f.opt.previewWidthPercent)
	var idx int
	if len(f.state.matched) == 0 {
		idx = -1
	} else {
		idx = f.state.matched[f.state.y].Idx
	}

	preview := f.previewCacheText
	if idx != f.previewCacheIdx || width != f.previewCacheWidth || height != f.previewCacheHeight {
		preview = f.opt.previewFunc(idx, width, height)
		f.previewCacheIdx = idx
		f.previewCacheWidth = width
		f.previewCacheHeight = height
		f.previewCacheText = preview
	}

	iter := ansisgr.NewIterator(preview)

	// top line
	for i := splitX; i < width; i++ {
		var r rune
		switch {
		case i == splitX:
			r = '┌'
		case i == width-1:
			r = '┐'
		default:
			r = '─'
		}

		style := tcell.StyleDefault.
			Foreground(tcell.ColorBlack).
			Background(tcell.ColorDefault)

		f.term.SetContent(i, 0, r, nil, style)
	}
	// bottom line
	for i := splitX; i < width; i++ {
		var r rune
		switch {
		case i == splitX:
			r = '└'
		case i == width-1:
			r = '┘'
		default:
			r = '─'
		}

		style := tcell.StyleDefault.
			Foreground(tcell.ColorBlack).
			Background(tcell.ColorDefault)

		f.term.SetContent(i, height-1, r, nil, style)
	}
	// Start with h 1 to exclude each corner rune.
	const vline = '│'
	var wvline = runewidth.RuneWidth(vline)
	for h := 1; h < height-1; h++ {
		// donePreviewLine indicates the preview string of the current line identified by h is already drawn.
		var donePreviewLine bool
		w := splitX
		for i := splitX; i < width; i++ {
			switch {
			// Left vertical line.
			case i == splitX:
				style := tcell.StyleDefault.
					Foreground(tcell.ColorBlack).
					Background(tcell.ColorDefault)
				f.term.SetContent(i, h, vline, nil, style)
				w += wvline
			// Right vertical line.
			case i == width-1:
				style := tcell.StyleDefault.
					Foreground(tcell.ColorBlack).
					Background(tcell.ColorDefault)
				f.term.SetContent(i, h, vline, nil, style)
				w += wvline
			// Spaces between left and right vertical lines.
			case w == splitX+wvline, w == width-1-wvline:
				style := tcell.StyleDefault.
					Foreground(tcell.ColorDefault).
					Background(tcell.ColorDefault)

				f.term.SetContent(w, h, ' ', nil, style)
				w++
			default: // Preview text
				if donePreviewLine {
					continue
				}

				r, rstyle, ok := iter.Next()
				if !ok || r == '\n' {
					// Consumed all preview characters.
					donePreviewLine = true
					continue
				}

				rw := runewidth.RuneWidth(r)
				if w+rw > width-1-2 {
					donePreviewLine = true

					// Discard the rest of the current line.
					consumeIterator(iter, '\n')

					style := tcell.StyleDefault.
						Foreground(tcell.ColorDefault).
						Background(tcell.ColorDefault)

					f.term.SetContent(w, h, '.', nil, style)
					f.term.SetContent(w+1, h, '.', nil, style)

					w += 2
					continue
				}

				style := tcell.StyleDefault
				if color, ok := rstyle.Foreground(); ok {
					switch color.Mode() {
					case ansisgr.Mode16:
						style = style.Foreground(tcell.PaletteColor(color.Value() - 30))
					case ansisgr.Mode256:
						style = style.Foreground(tcell.PaletteColor(color.Value()))
					case ansisgr.ModeRGB:
						r, g, b := color.RGB()
						style = style.Foreground(tcell.NewRGBColor(int32(r), int32(g), int32(b)))
					}
				}
				if color, valid := rstyle.Background(); valid {
					switch color.Mode() {
					case ansisgr.Mode16:
						style = style.Background(tcell.PaletteColor(color.Value() - 40))
					case ansisgr.Mode256:
						style = style.Background(tcell.PaletteColor(color.Value()))
					case ansisgr.ModeRGB:
						r, g, b := color.RGB()
						style = style.Background(tcell.NewRGBColor(int32(r), int32(g), int32(b)))
					}
				}

				style = style.
					Bold(rstyle.Bold()).
					Dim(rstyle.Dim()).
					Italic(rstyle.Italic()).
					Underline(rstyle.Underline()).
					Blink(rstyle.Blink()).
					Reverse(rstyle.Reverse()).
					StrikeThrough(rstyle.Strikethrough())
				f.term.SetContent(w, h, r, nil, style)
				w += rw
			}
		}
	}
}

func (f *finder) draw(d time.Duration) {
	f.stateMu.Lock()
	defer f.stateMu.Unlock()

	if f.syncUI {
		f._draw()
		f._drawPreview()
		f.term.Show()
		return
	}
	f.drawTimer.Reset(d)
}

func consumeIterator(iter *ansisgr.Iterator, r rune) {
	for {
		r, _, ok := iter.Next()
		if !ok || r == '\n' {
			return
		}
	}
}
