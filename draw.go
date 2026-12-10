package fzfx

import (
	"fmt"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v3"
	tcolor "github.com/gdamore/tcell/v3/color"
	"github.com/ktr0731/go-ansisgr"
	"github.com/mattn/go-runewidth"

	"github.com/kaliv0/go-fzfx/matching"
)

// ellipsis marks truncated text. U+2026 is East Asian ambiguous width, so
// callers measure it with runewidth instead of assuming one cell.
const ellipsis = "…"

var (
	styleText = tcell.StyleDefault.Foreground(tcolor.Default).Background(tcolor.Default)
	// styleMuted paints chrome - header, match count, frames and the truncation marker.
	styleMuted = styleText.Dim(true)
	// styleAccent paints the prompt marker and the cursor and selection markers.
	styleAccent      = tcell.StyleDefault.Foreground(tcolor.Teal).Background(tcolor.Default)
	styleInput       = styleText.Bold(true)
	styleMatch       = tcell.StyleDefault.Foreground(tcolor.Purple).Background(tcolor.Default).Bold(true)
	styleCursorMatch = styleAccent.Bold(true)
	styleCursorText  = tcell.StyleDefault.Foreground(tcolor.Olive).Background(tcolor.Default).Bold(true)
)

// contentCols holds where prompt and item text start, and the column item text must stay left of.
type contentCols struct {
	promptLeft int
	itemLeft   int
	itemLimit  int
}

// drawLocked paints the prompt, header, match count and item list. Caller holds stateMu.
func (f *finder) drawLocked() {
	width, height := f.term.Size()
	f.term.Clear()

	maxWidth := width
	if f.opt.previewFunc != nil {
		maxWidth = previewSplitX(width, f.opt.previewWidthPercent) - 1
	}
	lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, f.opt.borderedLayout)
	countLabel := fmt.Sprintf("%d/%d", len(f.state.matched), len(f.state.items))

	cols := contentCols{itemLimit: maxWidth}
	if f.opt.borderedLayout {
		cols = f.drawFramesLocked(width, height, maxWidth, lay, countLabel)
	}
	f.drawPromptLocked(cols.promptLeft, lay.promptY)
	if len(f.opt.header) > 0 && lay.headerY >= 0 && lay.headerY < height {
		f.drawHeaderLocked(maxWidth, lay.headerY)
	}
	// Flat mode only. Bordered mode paints the count in the prompt-band count box.
	if !f.opt.borderedLayout && lay.countY >= 0 && lay.countY < height {
		for i, r := range countLabel {
			f.term.Put(2+i, lay.countY, string(r), styleMuted)
		}
	}
	f.drawListLocked(cols, lay, height)
}

// drawFramesLocked paints the list, prompt and count boxes and returns the inset content columns.
func (f *finder) drawFramesLocked(width, height, maxWidth int, lay screenLayout, countLabel string) contentCols {
	cols := contentCols{itemLimit: maxWidth}
	listX0, listX1 := 0, maxWidth-1
	var drewBox bool
	if y0, y1, ok := lay.listBoxY(height); ok {
		drawBoxEdges(f.term, listX0, y0, listX1, y1)
		drewBox = true
	}
	if y0, y1, ok := lay.promptBoxY(height); ok {
		px0, px1 := promptBoxX(width)
		drawBoxEdges(f.term, px0, y0, px1, y1)
		cols.promptLeft = px0 + 1
		if cx0, cx1, cok := countBoxX(width); cok {
			drawBoxEdges(f.term, cx0, y0, cx1, y1)
			drawCountLabel(f.term, countLabel, cx0, cx1, lay.promptY)
		}
		drewBox = true
	}
	// Inset only when a frame is actually painted - degenerate H stays flat.
	if drewBox {
		cols.itemLeft = listX0 + 1
		cols.itemLimit = listX1
		if cols.promptLeft == 0 {
			cols.promptLeft = cols.itemLeft
		}
	}
	return cols
}

// drawPromptLocked paints the prompt marker and the query, and places the terminal cursor.
func (f *finder) drawPromptLocked(left, y int) {
	x := left
	for _, r := range f.opt.promptString {
		f.term.Put(x, y, string(r), styleAccent)
		x++
	}
	w := 0
	for _, r := range f.state.input {
		f.term.Put(x+w, y, string(r), styleInput)
		w += runewidth.RuneWidth(r)
	}
	f.term.ShowCursor(x+f.state.cursorX, y)
}

func (f *finder) drawHeaderLocked(maxWidth, y int) {
	w := 0
	for _, r := range runewidth.Truncate(f.opt.header, maxWidth-2, ellipsis) {
		f.term.Put(2+w, y, string(r), styleMuted)
		w += runewidth.RuneWidth(r)
	}
}

// drawListLocked paints the visible rows of the item list, starting from the one nearest the prompt.
func (f *finder) drawListLocked(cols contentCols, lay screenLayout, height int) {
	top := f.state.y - f.state.cursorY
	for i, m := range f.state.matched[top:] {
		if i > lay.maxCursorY {
			break
		}
		row := lay.itemY(i)
		if row < 0 || row >= height {
			continue
		}
		f.drawItemLocked(m, row, cols, i == f.state.cursorY)
	}
}

// drawItemLocked paints one item row with its cursor and selection markers and
// highlights the runes that match the query.
func (f *finder) drawItemLocked(m matching.Matched, row int, cols contentCols, isCursor bool) {
	left := cols.itemLeft
	if isCursor {
		f.term.Put(left, row, ">", styleAccent)
		f.term.Put(left+1, row, " ", styleAccent)
	}
	if f.opt.multi {
		if _, ok := f.state.selection[m.Idx]; ok {
			f.term.Put(left+1, row, ">", styleAccent)
		}
	}

	from, to := m.Pos[0], m.Pos[1]
	hasPos := from != -1 || to != -1
	posIdx := 0
	ew := runewidth.StringWidth(ellipsis)
	w := left + 2
	for j, r := range []rune(f.state.items[m.Idx]) {
		highlighted := false
		if posIdx < len(f.state.input) && hasPos && from <= j && j <= to &&
			unicode.ToLower(f.state.input[posIdx]) == unicode.ToLower(r) {
			highlighted = true
			posIdx++
		}

		rw := runewidth.RuneWidth(r)
		if w+rw+ew > cols.itemLimit {
			f.term.Put(w, row, ellipsis, styleMuted)
			return
		}
		f.term.Put(w, row, string(r), itemRuneStyle(highlighted, isCursor))
		w += rw
	}
}

func itemRuneStyle(highlighted, isCursor bool) tcell.Style {
	switch {
	case isCursor && highlighted:
		return styleCursorMatch
	case isCursor:
		return styleCursorText
	case highlighted:
		return styleMatch
	default:
		return styleText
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

// drawCountLabel centers the matched over total count inside the count frame content row.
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
	for i, r := range runes {
		term.Put(start+i, y, string(r), styleMuted)
	}
}

// drawBoxEdges paints corner and edge glyphs for an inclusive rectangle.
func drawBoxEdges(term terminal, x0, y0, x1, y1 int) {
	if x1-x0 < 1 || y1-y0 < 1 {
		return
	}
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
		term.Put(x, y0, string(top), styleMuted)
		term.Put(x, y1, string(bot), styleMuted)
	}
	for y := y0 + 1; y < y1; y++ {
		term.Put(x0, y, "│", styleMuted)
		term.Put(x1, y, "│", styleMuted)
	}
}

func (f *finder) drawPreviewLocked() {
	if f.opt.previewFunc == nil {
		return
	}

	width, height := f.term.Size()
	splitX := previewSplitX(width, f.opt.previewWidthPercent)
	y0, y1 := f.previewFrameYLocked(height)
	drawBoxEdges(f.term, splitX, y0, width-1, y1)

	c := &previewCursor{iter: ansisgr.NewIterator(f.previewTextLocked(width, height))}
	// Start with h y0+1 to exclude each corner rune.
	for h := y0 + 1; h < y1; h++ {
		f.drawPreviewRowLocked(c, h, y1, splitX, width)
	}
}

// previewFrameYLocked returns the top and bottom rows of the preview frame.
func (f *finder) previewFrameYLocked(height int) (y0, y1 int) {
	y0, y1 = previewFrameY(height, f.opt.previewMaxLines, f.opt.promptPosition)
	// Bordered mode aligns the preview frame with the list box so the match
	// count row between list and prompt does not leave the panes staggered.
	if f.opt.borderedLayout {
		lay := newScreenLayout(height, len(f.opt.header) > 0, f.opt.promptPosition, true)
		if ly0, ly1, ok := lay.listBoxY(height); ok {
			return ly0, ly1
		}
	}
	return y0, y1
}

// previewTextLocked returns the preview for the cursor item, cached per item and terminal size.
func (f *finder) previewTextLocked(width, height int) string {
	idx := -1
	if len(f.state.matched) > 0 {
		idx = f.state.matched[f.state.y].Idx
	}
	if idx != f.previewCacheIdx || width != f.previewCacheWidth || height != f.previewCacheHeight {
		f.previewCacheText = f.opt.previewFunc(idx, width, height)
		f.previewCacheIdx = idx
		f.previewCacheWidth = width
		f.previewCacheHeight = height
	}
	return f.previewCacheText
}

// previewCursor walks the preview text across rows.
type previewCursor struct {
	iter      *ansisgr.Iterator
	held      rune
	heldStyle ansisgr.Style
	hasHeld   bool // held is a wrapped rune waiting for the next row
	stop      bool // no more rows should get text
}

func (c *previewCursor) next() (rune, ansisgr.Style, bool) {
	if c.hasHeld {
		c.hasHeld = false
		return c.held, c.heldStyle, true
	}
	return c.iter.Next()
}

// drawPreviewRowLocked paints the padding and text of preview row h.
func (f *finder) drawPreviewRowLocked(c *previewCursor, h, y1, splitX, width int) {
	const vline = '│'
	wvline := runewidth.RuneWidth(vline)
	leftTextCol := splitX + wvline + 1

	// lineDone means the preview text for this row is already drawn.
	lineDone := c.stop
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
			f.term.Put(w, h, " ", styleText)
			w++
		default: // Preview text
			if lineDone {
				continue
			}
			r, rstyle, ok := c.next()
			if !ok || r == '\n' {
				lineDone = true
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
						c.stop = true
					} else {
						c.held, c.heldStyle, c.hasHeld = r, rstyle, true
					}
					lineDone = true
					continue
				}

				lineDone = true
				// Discard the rest of the current line.
				consumeIterator(c.iter, '\n')
				f.term.Put(w, h, ellipsis, styleMuted)
				w += runewidth.StringWidth(ellipsis)
				continue
			}

			f.term.Put(w, h, string(r), styleFromANSI(rstyle))
			w += rw
		}
	}
}

// styleFromANSI maps an ansisgr cell style onto a tcell Style for preview paint.
func styleFromANSI(rstyle ansisgr.Style) tcell.Style {
	style := tcell.StyleDefault
	if color, ok := rstyle.Foreground(); ok {
		switch color.Mode() {
		case ansisgr.Mode16:
			style = style.Foreground(tcolor.PaletteColor(color.Value() - 30))
		case ansisgr.Mode256:
			style = style.Foreground(tcolor.PaletteColor(color.Value()))
		case ansisgr.ModeRGB:
			r, g, b := color.RGB()
			style = style.Foreground(tcolor.NewRGBColor(int32(r), int32(g), int32(b)))
		default:
		}
	}
	if color, ok := rstyle.Background(); ok {
		switch color.Mode() {
		case ansisgr.Mode16:
			style = style.Background(tcolor.PaletteColor(color.Value() - 40))
		case ansisgr.Mode256:
			style = style.Background(tcolor.PaletteColor(color.Value()))
		case ansisgr.ModeRGB:
			r, g, b := color.RGB()
			style = style.Background(tcolor.NewRGBColor(int32(r), int32(g), int32(b)))
		default:
		}
	}
	return style.
		Bold(rstyle.Bold()).
		Dim(rstyle.Dim()).
		Italic(rstyle.Italic()).
		Underline(rstyle.Underline()).
		Blink(rstyle.Blink()).
		Reverse(rstyle.Reverse()).
		StrikeThrough(rstyle.Strikethrough())
}

func (f *finder) draw(d time.Duration) {
	f.stateMu.Lock()
	defer f.stateMu.Unlock()

	if f.syncUI {
		f.drawLocked()
		f.drawPreviewLocked()
		f.term.Show()
		return
	}
	f.drawTimer.Reset(d)
}

func consumeIterator(iter *ansisgr.Iterator, stop rune) {
	for {
		r, _, ok := iter.Next()
		if !ok || r == stop {
			return
		}
	}
}
