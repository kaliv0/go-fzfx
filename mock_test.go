package fzfx

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/google/go-cmp/cmp"
)

func Test_parseStyle(t *testing.T) {
	cases := []struct {
		name     string
		style    tcell.Style
		expected string
	}{
		{
			name:     "default colors ignored",
			style:    tcell.StyleDefault,
			expected: "\x1b[m",
		},
		{
			name:     "green fg",
			style:    tcell.StyleDefault.Foreground(color.Green),
			expected: "\x1b[38;5;2m",
		},
		{
			name:     "green bg",
			style:    tcell.StyleDefault.Background(color.Green),
			expected: "\x1b[48;5;2m",
		},
		{
			name:     "bold then underline",
			style:    tcell.StyleDefault.Bold(true).Underline(true),
			expected: "\x1b[1;4m",
		},
		{
			name:     "reverse",
			style:    tcell.StyleDefault.Reverse(true),
			expected: "\x1b[7m",
		},
		{
			name:     "palette index 42",
			style:    tcell.StyleDefault.Foreground(color.PaletteColor(42)),
			expected: "\x1b[38;5;42m",
		},
		{
			name:     "rgb fg",
			style:    tcell.StyleDefault.Foreground(color.NewRGBColor(1, 2, 3)),
			expected: "\x1b[38;2;1;2;3m",
		},
		{
			name:     "rgb bg",
			style:    tcell.StyleDefault.Background(color.NewRGBColor(10, 20, 30)),
			expected: "\x1b[48;2;10;20;30m",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			actual := parseStyle(c.style)
			if diff := cmp.Diff(c.expected, actual); diff != "" {
				t.Errorf("diff found: \n%s\nexpected = %x, actual = %x", diff, c.expected, actual)
			}
		})
	}
}
