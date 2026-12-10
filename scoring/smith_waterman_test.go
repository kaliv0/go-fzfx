package scoring

import (
	"fmt"
	"os"
	"testing"
)

func Test_smithWaterman(t *testing.T) {
	t.Parallel()

	old := os.Getenv("DEBUG")
	if err := os.Setenv("DEBUG", "true"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Setenv("DEBUG", old); err != nil {
			t.Errorf("restore DEBUG: %v", err)
		}
	}()

	cases := []struct {
		s1, s2        string
		expectedScore int
		expectedPos   [2]int
	}{
		{"TACGGGCCCGCTA", "TAGCCCTA", 78, [2]int{0, 12}},
		{"TACGGG-CCCGCTA", "TAGCCCTA", 68, [2]int{0, 13}},
		{"FLY ME TO THE MOON", "MEON", 16, [2]int{4, 17}},
	}

	for _, c := range cases {
		name := fmt.Sprintf("%s-%s", c.s1, c.s2)
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			score, pos := smithWaterman([]rune(c.s1), []rune(c.s2))
			if score != c.expectedScore {
				t.Errorf("expected %d, but got %d", c.expectedScore, score)
			}
			if pos != c.expectedPos {
				t.Errorf("expected %v, but got %v", c.expectedPos, pos)
			}
		})
	}
}

func TestFillBonusesMarksWordStarts(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"foo_bar":     "fb",
		"src/main.go": "smg",
		"FLY ME":      "FM",
		"a--b":        "ab",
		"x":           "x",
	}
	for s, want := range cases {
		r := []rune(s)
		bonus := make([]int32, len(r))
		fillBonuses(bonus, r)
		var got []rune
		for i, b := range bonus {
			if b == firstCharBonus {
				got = append(got, r[i])
			}
		}
		if string(got) != want {
			t.Errorf("%q: bonus on %q, want %q", s, string(got), want)
		}
	}
}

func Benchmark_smithWaterman(b *testing.B) {
	b.ReportAllocs()
	s1 := []rune("TACGGGCCCGCTA")
	s2 := []rune("TAGCCCTA")
	b.ResetTimer()
	for b.Loop() {
		smithWaterman(s1, s2)
	}
}
