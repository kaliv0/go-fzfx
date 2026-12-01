package fuzzyfinder

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/google/go-cmp/cmp"
)

func Test_parseAttrV2(t *testing.T) {
	cases := []struct {
		name      string
		fg        tcell.Color
		bg        tcell.Color
		attr      tcell.AttrMask
		expected  string
		willPanic bool
	}{
		{
			name:     "default colors ignored",
			fg:       tcell.ColorDefault,
			bg:       tcell.ColorDefault,
			expected: "\x1b[m",
		},
		{
			name:     "green fg",
			fg:       tcell.ColorGreen,
			bg:       tcell.ColorDefault,
			expected: "\x1b[38;5;2m",
		},
		{
			name:     "green bg",
			fg:       tcell.ColorDefault,
			bg:       tcell.ColorGreen,
			expected: "\x1b[48;5;2m",
		},
		{
			name:     "bold then underline",
			attr:     tcell.AttrBold | tcell.AttrUnderline,
			expected: "\x1b[1;4m",
		},
		{
			name:     "reverse",
			attr:     tcell.AttrReverse,
			expected: "\x1b[7m",
		},
		{
			name:      "AttrInvalid",
			attr:      tcell.AttrInvalid,
			willPanic: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.willPanic {
				defer func() {
					if err := recover(); err == nil {
						t.Errorf("must panic")
					}
				}()
			}
			actual := parseAttrV2(c.fg, c.bg, c.attr)
			if diff := cmp.Diff(c.expected, actual); diff != "" {
				t.Errorf("diff found: \n%s\nexpected = %x, actual = %x", diff, c.expected, actual)
			}
		})
	}
}
