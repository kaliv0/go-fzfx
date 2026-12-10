package fzfx

import (
	"github.com/gdamore/tcell/v3"
)

type terminal interface {
	Init() error
	Fini()
	Clear()
	Put(x int, y int, str string, style tcell.Style) (string, int)
	Show()
	ShowCursor(x int, y int)
	Size() (int, int)
	EventQ() chan tcell.Event
	EnablePaste()
}
