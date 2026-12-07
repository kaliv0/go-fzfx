package fzfx

import (
	"fmt"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v3"
	"github.com/ktr0731/go-ansisgr"
	"github.com/mattn/go-runewidth"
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
	bordered := f.opt.borderedLayout
	lay := newScreenLayout(height, hasHeader, f.opt.promptPosition, bordered)

	listX0, listX1 := 0, maxWidth-1
	itemContentLeft := 0
	promptContentLeft := 0
	itemLimit := maxWidth
	countLabel := fmt.Sprintf("%d/%d", len(f.state.matched), len(f.state.items))
	if bordered {
		var drewBox bool
		if y0, y1, ok := lay.listBoxY(height); ok {
			drawBoxEdges(f.term, listX0, y0, listX1, y1)
			drewBox = true
		}
		if y0, y1, ok := lay.promptBoxY(height); ok {
			px0, px1 := promptBoxX(width)
			drawBoxEdges(f.term, px0, y0, px1, y1)
			promptContentLeft = px0 + 1
			if cx0, cx1, cok := countBoxX(width); cok {
				drawBoxEdges(f.term, cx0, y0, cx1, y1)
				drawCountLabel(f.term, countLabel, cx0, cx1, lay.promptY)
			}
			drewBox = true
		}
		// Inset only when a frame is actually painted - degenerate H stays flat.
		if drewBox {
			itemContentLeft = listX0 + 1
			itemLimit = listX1
			if promptContentLeft == 0 {
				promptContentLeft = itemContentLeft
			}
		}
	}

	// prompt line
	var promptLinePad int

	for _, r := range f.opt.promptString {
		style := tcell.StyleDefault.
			Foreground(tcell.ColorBlue).
			Background(tcell.ColorDefault)

		f.term.SetContent(promptContentLeft+promptLinePad, lay.promptY, r, nil, style)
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
		f.term.SetContent(promptContentLeft+promptLinePad+w, lay.promptY, r, nil, style)
		w += runewidth.RuneWidth(r)
	}
	f.term.ShowCursor(promptContentLeft+promptLinePad+f.state.cursorX, lay.promptY)

	// Header line
	if hasHeader && lay.headerY >= 0 && lay.headerY < height {
		w = 0
		for _, r := range runewidth.Truncate(f.opt.header, maxWidth-2, "..") {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorGreen).
				Background(tcell.ColorDefault)
			f.term.SetContent(2+w, lay.headerY, r, nil, style)
			w += runewidth.RuneWidth(r)
		}
	}

	// Flat-mode match count. Bordered mode paints it in the prompt-band count box.
	if !bordered && lay.countY >= 0 && lay.countY < height {
		for i, r := range countLabel {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorYellow).
				Background(tcell.ColorDefault)

			f.term.SetContent(2+i, lay.countY, r, nil, style)
		}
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
		if row < 0 || row >= height {
			continue
		}
		if i == f.state.cursorY {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorRed).
				Background(tcell.ColorBlack)

			f.term.SetContent(itemContentLeft, row, '>', nil, style)
			f.term.SetContent(itemContentLeft+1, row, ' ', nil, style)
		}

		if f.opt.multi {
			if _, ok := f.state.selection[m.Idx]; ok {
				style := tcell.StyleDefault.
					Foreground(tcell.ColorRed).
					Background(tcell.ColorBlack)

				f.term.SetContent(itemContentLeft+1, row, '>', nil, style)
			}
		}

		var posIdx int
		w := itemContentLeft + 2
		for j, r := range []rune(f.state.items[m.Idx]) {
			style := tcell.StyleDefault.
				Foreground(tcell.ColorDefault).
				Background(tcell.ColorDefault)
			// Highlight selected strings.
			hasHighlighted := false
			if posIdx < len(f.state.input) {
				from, to := m.Pos[0], m.Pos[1]
				if (from != -1 || to != -1) && (from <= j && j <= to) {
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
			if w+rw+2 > itemLimit {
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

func previewFrameY(termHeight, maxLines int, pos promptPosition) (y0, y1 int) {
	if maxLines <= 0 || termHeight < 2 {
		return 0, termHeight - 1
	}
	c := min(maxLines, max(0, termHeight-2))
	f := c + 2
	if pos == PromptPositionTop {
		return 0, f - 1
	}
	return termHeight - f, termHeight - 1
}

// drawCountLabel centers n/m inside the count frame content row.
func drawCountLabel(term terminal, label string, x0, x1, y int) {
	inner := x1 - x0 - 1
	if inner < 1 {
		return
	}
	runes := []rune(label)
	if len(runes) > inner {
		runes = runes[:inner]
	}
	start := x0 + 1 + (inner-len(runes))/2
	style := tcell.StyleDefault.
		Foreground(tcell.ColorBlue).
		Background(tcell.ColorDefault)
	for i, r := range runes {
		term.SetContent(start+i, y, r, nil, style)
	}
}

// drawBoxEdges paints corner and edge glyphs for an inclusive rectangle.
func drawBoxEdges(term terminal, x0, y0, x1, y1 int) {
	if x1-x0 < 1 || y1-y0 < 1 {
		return
	}
	style := tcell.StyleDefault.
		Foreground(tcell.ColorDefault).
		Background(tcell.ColorDefault).
		Dim(true)

	for x := x0; x <= x1; x++ {
		var top, bot rune
		switch x {
		case x0:
			top, bot = '╭', '╰'
		case x1:
			top, bot = '╮', '╯'
		default:
			top, bot = '─', '─'
		}
		term.SetContent(x, y0, top, nil, style)
		term.SetContent(x, y1, bot, nil, style)
	}
	for y := y0 + 1; y < y1; y++ {
		term.SetContent(x0, y, '│', nil, style)
		term.SetContent(x1, y, '│', nil, style)
	}
}

func (f *finder) _drawPreview() {
	if f.opt.previewFunc == nil {
		return
	}

	width, height := f.term.Size()
	splitX := previewSplitX(width, f.opt.previewWidthPercent)
	y0, y1 := previewFrameY(height, f.opt.previewMaxLines, f.opt.promptPosition)
	// Bordered mode aligns the preview frame with the list box so the match
	// count row between list and prompt does not leave the panes staggered.
	if f.opt.borderedLayout {
		lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, true)
		if ly0, ly1, ok := lay.listBoxY(height); ok {
			y0, y1 = ly0, ly1
		}
	}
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

	drawBoxEdges(f.term, splitX, y0, width-1, y1)

	// Start with h y0+1 to exclude each corner rune.
	const vline = '│'
	var wvline = runewidth.RuneWidth(vline)
	leftTextCol := splitX + wvline + 1
	var heldR rune
	var heldStyle ansisgr.Style
	var hasHeld bool
	var stopPreview bool
	for h := y0 + 1; h < y1; h++ {
		// donePreviewLine indicates the preview string of the current line identified by h is already drawn.
		donePreviewLine := stopPreview
		w := splitX
		for i := splitX; i < width; i++ {
			switch {
			// Left vertical line already painted by drawBoxEdges.
			case i == splitX:
				w += wvline
			// Right vertical line already painted by drawBoxEdges.
			case i == width-1:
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

				var r rune
				var rstyle ansisgr.Style
				var ok bool
				if hasHeld {
					r, rstyle, ok = heldR, heldStyle, true
					hasHeld = false
				} else {
					r, rstyle, ok = iter.Next()
				}
				if !ok || r == '\n' {
					// Consumed all preview characters.
					donePreviewLine = true
					continue
				}

				rw := runewidth.RuneWidth(r)
				if w+rw > width-1-2 {
					if f.opt.previewLineWrap {
						if w == leftTextCol {
							// Wide rune cannot fit on a fresh content row.
							continue
						}
						if h+1 >= y1 {
							donePreviewLine = true
							stopPreview = true
							continue
						}
						heldR, heldStyle, hasHeld = r, rstyle, true
						donePreviewLine = true
						continue
					}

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
					default:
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
					default:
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
