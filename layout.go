package fzfx

// screenLayout holds chrome and item-band row coordinates for one frame.
// matched index 0 is always nearest the prompt.
type screenLayout struct {
	promptY      int
	headerY      int
	countY       int
	itemBaseY    int
	itemDir      int
	maxCursorY   int
	pageScrollBy int
	promptTop    bool
	bordered     bool
}

// countBoxCols is the fixed outer width of the bordered match-count frame.
// Fits two five digit counts and their separator, with one pad column on each side inside the borders.
const countBoxCols = 15

const countBoxGap = 1

func chromeRows(hasHeader, bordered bool) int {
	if bordered {
		// prompt box 3 + list borders 2. Match count shares the prompt band.
		n := 5
		if hasHeader {
			n++
		}
		return n
	}
	n := 2
	if hasHeader {
		n++
	}
	return n
}

func newScreenLayout(height int, hasHeader bool, pos promptPosition, bordered bool) screenLayout {
	itemRows := max(0, height-chromeRows(hasHeader, bordered))
	maxCursorY := itemRows - 1
	pageScrollBy := max(0, itemRows-1)

	if !bordered {
		return flatScreenLayout(height, hasHeader, pos, maxCursorY, pageScrollBy)
	}

	// H below one content-row frame height - keep flat Y so prompt stays on-screen.
	if height < 3 {
		lay := flatScreenLayout(height, hasHeader, pos, maxCursorY, pageScrollBy)
		lay.bordered = true
		return lay
	}

	if pos == PromptPositionTop {
		y := 3
		headerY := -1
		if hasHeader {
			headerY = y
			y++
		}
		return screenLayout{
			promptY:      1,
			headerY:      headerY,
			countY:       -1,
			itemBaseY:    y + 1,
			itemDir:      1,
			maxCursorY:   maxCursorY,
			pageScrollBy: pageScrollBy,
			promptTop:    true,
			bordered:     true,
		}
	}

	headerY := -1
	listBottom := height - 4
	if hasHeader {
		headerY = height - 4
		listBottom = height - 5
	}
	return screenLayout{
		promptY:      height - 2,
		headerY:      headerY,
		countY:       -1,
		itemBaseY:    listBottom - 1,
		itemDir:      -1,
		maxCursorY:   maxCursorY,
		pageScrollBy: pageScrollBy,
		promptTop:    false,
		bordered:     true,
	}
}

func flatScreenLayout(height int, hasHeader bool, pos promptPosition, maxCursorY, pageScrollBy int) screenLayout {
	if pos == PromptPositionTop {
		y := 1
		headerY := -1
		if hasHeader {
			headerY = y
			y++
		}
		return screenLayout{
			promptY:      0,
			headerY:      headerY,
			countY:       height - 1,
			itemBaseY:    y,
			itemDir:      1,
			maxCursorY:   maxCursorY,
			pageScrollBy: pageScrollBy,
			promptTop:    true,
		}
	}

	y := height - 2
	headerY := -1
	if hasHeader {
		headerY = y
		y--
	}
	countY := y
	y--
	return screenLayout{
		promptY:      height - 1,
		headerY:      headerY,
		countY:       countY,
		itemBaseY:    y,
		itemDir:      -1,
		maxCursorY:   maxCursorY,
		pageScrollBy: pageScrollBy,
		promptTop:    false,
	}
}

func (l screenLayout) itemY(i int) int {
	return l.itemBaseY + l.itemDir*i
}

// promptBoxY returns the prompt frame span when bordered and tall enough.
func (l screenLayout) promptBoxY(height int) (y0, y1 int, ok bool) {
	if !l.bordered {
		return 0, 0, false
	}
	y0, y1 = l.promptY-1, l.promptY+1
	if y0 < 0 || y1 >= height || y1-y0+1 < 3 {
		return 0, 0, false
	}
	return y0, y1, true
}

// listBoxY returns the list frame span when bordered and tall enough.
func (l screenLayout) listBoxY(height int) (y0, y1 int, ok bool) {
	if !l.bordered {
		return 0, 0, false
	}
	if l.promptTop {
		y0 = l.promptY + 2
		if l.headerY >= 0 {
			y0 = l.headerY + 1
		}
		y1 = height - 1
	} else {
		y0 = 0
		if l.headerY >= 0 {
			y1 = l.headerY - 1
		} else {
			y1 = l.promptY - 2
		}
	}
	if y0 < 0 || y1 >= height || y0 > y1 || y1-y0+1 < 3 {
		return 0, 0, false
	}
	return y0, y1, true
}

// countBoxX returns the match-count frame on the far left under the list pane.
// ok is false when the terminal is too narrow.
func countBoxX(termWidth int) (x0, x1 int, ok bool) {
	if termWidth < countBoxCols+countBoxGap+3 {
		return 0, 0, false
	}
	return 0, countBoxCols - 1, true
}

// promptBoxX returns the prompt frame horizontal span. When the count box
// fits, the prompt starts one gap column to its right and runs to the far
// edge so x1 matches the preview pane right border. Otherwise the prompt is
// full width and the caller skips the count box.
func promptBoxX(termWidth int) (x0, x1 int) {
	if _, cx1, ok := countBoxX(termWidth); ok {
		return cx1 + countBoxGap + 1, termWidth - 1
	}
	return 0, termWidth - 1
}
