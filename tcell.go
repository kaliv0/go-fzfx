package fzfx

import (
	"github.com/gdamore/tcell/v3"
)

type screen tcell.Screen

type terminal interface {
	screen
}

type termImpl struct {
	screen
}
