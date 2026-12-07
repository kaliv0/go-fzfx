package fzfx

import (
	"github.com/gdamore/tcell/v3"
)

type terminal interface {
	Init() error
	Fini()
	Clear()
	SetContent(x int, y int, primary rune, combining []rune, style tcell.Style)
	Show()
	ShowCursor(x int, y int)
	Size() (int, int)
	EventQ() chan tcell.Event
}
