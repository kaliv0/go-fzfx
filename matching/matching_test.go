package matching_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/kaliv0/go-fzfx/matching"
)

func TestMatch(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		idx           int
		in            string
		expected      string // If expected is empty, it means there are no matched strings.
		caseSensitive bool
	}{
		"normal":          {idx: 2, in: "ink now", expected: "inkle Snow"},
		"case sensitive":  {idx: 1, in: "SOUNDNY", expected: "SOUND OF DESTINY", caseSensitive: true},
		"case sensitive2": {idx: 0, in: "white um", caseSensitive: true},
	}
	slice := []string{
		"WHITE ALBUM",
		"SOUND OF DESTINY",
		"Twinkle Snow",
	}
	for name, c := range cases {
		c := c
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var matched []matching.Matched
			if c.caseSensitive {
				matched = matching.FindAll(c.in, slice, matching.WithMode(matching.ModeCaseSensitive))
			} else {
				matched = matching.FindAll(c.in, slice)
			}
			n := len(matched)
			if c.expected == "" {
				if n != 0 {
					t.Errorf("the result length must be 0, but got %d", n)
				}
				return
			}

			if n != 1 {
				t.Fatalf("the result length must be 1, but got %d", n)
			}
			m := matched[0]
			if m.Idx != c.idx {
				t.Errorf("m.Idx must be equal to %d, but got %d", c.idx, m.Idx)
			}
			from, to := m.Pos[0], m.Pos[1]+1
			var actual string
			if to > len(slice[c.idx]) {
				actual = slice[c.idx][from:]
			} else {
				actual = slice[c.idx][from:to]
			}
			if actual != c.expected {
				t.Errorf("invalid range: from = %d, to = %d, content = %s, expected = %s", from, to, slice[2][from:to], c.expected)
			}
		})
	}
}

func TestFindAllFromAndMergeMatched(t *testing.T) {
	t.Parallel()

	slice := []string{"apple", "banana", "apricot", "grape", "pineapple"}
	in := "ap"
	ignoreScore := cmpopts.IgnoreUnexported(matching.Matched{})

	full := matching.FindAll(in, slice)
	prefix := matching.FindAll(in, slice[:2])
	suffix := matching.FindAllFrom(in, slice, 2)
	merged := matching.MergeMatched(prefix, suffix)

	if diff := cmp.Diff(full, merged, ignoreScore); diff != "" {
		t.Fatalf("merge != full (-want +got):\n%s", diff)
	}

	for _, m := range suffix {
		if m.Idx < 2 {
			t.Fatalf("FindAllFrom returned relative idx %d, want absolute >= 2", m.Idx)
		}
	}

	onlyA := matching.MergeMatched(prefix, nil)
	if len(onlyA) == 0 {
		t.Fatal("MergeMatched with empty b returned empty")
	}
	onlyA[0].Idx = -1
	if prefix[0].Idx == -1 {
		t.Fatal("MergeMatched returned shared backing for a")
	}

	onlyB := matching.MergeMatched(nil, suffix)
	if len(onlyB) == 0 {
		t.Fatal("MergeMatched with empty a returned empty")
	}
	onlyB[0].Idx = -1
	if suffix[0].Idx == -1 {
		t.Fatal("MergeMatched returned shared backing for b")
	}
}

func TestFindAllMatched(t *testing.T) {
	t.Parallel()

	slice := []string{"apple", "banana", "apricot", "grape", "pineapple", "apply"}
	ignoreScore := cmpopts.IgnoreUnexported(matching.Matched{})

	t.Run("equals FindAll and subset of prior", func(t *testing.T) {
		t.Parallel()

		prev := matching.FindAll("ap", slice)
		got := matching.FindAllMatched("app", slice, prev)
		want := matching.FindAll("app", slice)
		if diff := cmp.Diff(want, got, ignoreScore); diff != "" {
			t.Fatalf("FindAllMatched != FindAll (-want +got):\n%s", diff)
		}
		prior := idxSet(prev)
		for _, m := range got {
			if !prior[m.Idx] {
				t.Fatalf("idx %d not in prior matched set %v", m.Idx, idxs(prev))
			}
		}
	})

	t.Run("skips out of range Idx", func(t *testing.T) {
		t.Parallel()

		prev := []matching.Matched{
			{Idx: 0},
			{Idx: -1},
			{Idx: len(slice)},
			{Idx: 4},
		}
		got := matching.FindAllMatched("ap", slice, prev)
		want := matching.FindAll("ap", []string{slice[0], slice[4]})
		for i := range want {
			want[i].Idx = []int{0, 4}[want[i].Idx]
		}
		if diff := cmp.Diff(want, got, ignoreScore); diff != "" {
			t.Fatalf("OOB FindAllMatched (-want +got):\n%s", diff)
		}
	})

	t.Run("exact strategy", func(t *testing.T) {
		t.Parallel()

		items := []string{"ab c", "xabcy", "aXbXc", "xabcyz"}
		opts := []matching.Option{matching.WithMatchStrategy(matching.MatchExact)}
		prev := matching.FindAll("abc", items, opts...)
		got := matching.FindAllMatched("abcy", items, prev, opts...)
		want := matching.FindAll("abcy", items, opts...)
		if diff := cmp.Diff(want, got, ignoreScore); diff != "" {
			t.Fatalf("exact FindAllMatched != FindAll (-want +got):\n%s", diff)
		}
	})

	t.Run("ModeSmart shared with FindAll", func(t *testing.T) {
		t.Parallel()

		items := []string{"HelloWorld", "hello", "HELLO", "helix"}
		cases := []struct {
			name string
			from string
			to   string
			mode matching.Mode
		}{
			{name: "smart lower", from: "hel", to: "hell", mode: matching.ModeSmart},
			{name: "smart upper", from: "Hel", to: "Hell", mode: matching.ModeSmart},
			{name: "insensitive", from: "hel", to: "hell", mode: matching.ModeCaseInsensitive},
			{name: "sensitive", from: "hel", to: "hell", mode: matching.ModeCaseSensitive},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				opts := []matching.Option{matching.WithMode(tc.mode)}
				prev := matching.FindAll(tc.from, items, opts...)
				got := matching.FindAllMatched(tc.to, items, prev, opts...)
				want := matching.FindAll(tc.to, items, opts...)
				if diff := cmp.Diff(want, got, ignoreScore); diff != "" {
					t.Fatalf("%s FindAllMatched != FindAll (-want +got):\n%s", tc.name, diff)
				}
			})
		}
	})
}

func idxSet(m []matching.Matched) map[int]bool {
	out := make(map[int]bool, len(m))
	for _, x := range m {
		out[x.Idx] = true
	}
	return out
}

func TestMatchExactVsFuzzy(t *testing.T) {
	t.Parallel()

	slice := []string{
		"ab c",
		"xabcy",
		"aXbXc",
		"zzz",
	}

	cases := []struct {
		name     string
		in       string
		strategy matching.MatchStrategy
		wantIdx  []int
		wantPos  map[int][2]int
	}{
		{
			name:     "fuzzy finds gappy",
			in:       "abc",
			strategy: matching.MatchFuzzy,
			wantIdx:  []int{1, 0, 2},
			wantPos: map[int][2]int{
				1: {1, 3},
			},
		},
		{
			name:     "exact rejects gappy",
			in:       "abc",
			strategy: matching.MatchExact,
			wantIdx:  []int{1},
			wantPos: map[int][2]int{
				1: {1, 3},
			},
		},
		{
			name:     "exact finds substring",
			in:       "ab",
			strategy: matching.MatchExact,
			wantIdx:  []int{0, 1},
			wantPos: map[int][2]int{
				0: {0, 1},
				1: {1, 2},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := matching.FindAll(c.in, slice, matching.WithMatchStrategy(c.strategy))
			if len(got) != len(c.wantIdx) {
				t.Fatalf("len=%d want %d got=%v", len(got), len(c.wantIdx), idxs(got))
			}
			for i, want := range c.wantIdx {
				if got[i].Idx != want {
					t.Fatalf("order[%d]=%d want %d full=%v", i, got[i].Idx, want, idxs(got))
				}
				if pos, ok := c.wantPos[want]; ok {
					if got[i].Pos != pos {
						t.Fatalf("idx %d Pos=%v want %v", want, got[i].Pos, pos)
					}
					from, to := got[i].Pos[0], got[i].Pos[1]
					runes := []rune(slice[want])
					span := to - from + 1
					if span != len([]rune(c.in)) {
						t.Fatalf("idx %d Pos span %d want query len %d", want, span, len([]rune(c.in)))
					}
					if string(runes[from:to+1]) != c.in {
						t.Fatalf("idx %d highlight %q want %q", want, string(runes[from:to+1]), c.in)
					}
				}
			}
		})
	}
}

func TestMatchExactCaseModes(t *testing.T) {
	t.Parallel()

	slice := []string{"HelloWorld", "hello", "HELLO"}

	cases := []struct {
		name string
		in   string
		mode matching.Mode
		want []int
	}{
		{name: "insensitive", in: "hello", mode: matching.ModeCaseInsensitive, want: []int{2, 1, 0}},
		{name: "sensitive", in: "hello", mode: matching.ModeCaseSensitive, want: []int{1}},
		{name: "smart lower", in: "hello", mode: matching.ModeSmart, want: []int{2, 1, 0}},
		{name: "smart upper", in: "Hello", mode: matching.ModeSmart, want: []int{0}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := matching.FindAll(c.in, slice,
				matching.WithMode(c.mode),
				matching.WithMatchStrategy(matching.MatchExact),
			)
			if diff := cmp.Diff(c.want, idxs(got)); diff != "" {
				t.Fatalf("idxs (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMatchExactSkipsSWPosIsContiguous(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		hay     string
		in      string
		wantPos [2]int
	}{
		{name: "ascii first hit", hay: "prefix-TARGET-suffix-TARGET", in: "TARGET", wantPos: [2]int{7, 12}},
		{name: "unicode runes", hay: "你好世界", in: "世界", wantPos: [2]int{2, 3}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := matching.FindAll(c.in, []string{c.hay}, matching.WithMatchStrategy(matching.MatchExact))
			if len(got) != 1 {
				t.Fatalf("len=%d want 1", len(got))
			}
			if got[0].Pos != c.wantPos {
				t.Fatalf("Pos=%v want %v", got[0].Pos, c.wantPos)
			}
		})
	}
}

func TestTieredRanking(t *testing.T) {
	t.Parallel()

	t.Run("equality over prefix over contiguous over fuzzy", func(t *testing.T) {
		t.Parallel()
		slice := []string{
			"aXb",
			"xxabxx",
			"abzzz",
			"ab",
		}
		got := matching.FindAll("ab", slice)
		want := []int{3, 2, 1, 0}
		if diff := cmp.Diff(want, idxs(got)); diff != "" {
			t.Fatalf("idxs (-want +got):\n%s", diff)
		}
	})

	t.Run("short exact beats long fuzzy", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("x", 200) + "a" + strings.Repeat("y", 200) + "b" + strings.Repeat("z", 200)
		slice := []string{long, "ab"}
		got := matching.FindAll("ab", slice)
		if len(got) < 2 {
			t.Fatalf("len=%d want >= 2", len(got))
		}
		if got[0].Idx != 1 {
			t.Fatalf("best Idx=%d want 1 short exact", got[0].Idx)
		}
	})

	t.Run("exact strategy still tiers", func(t *testing.T) {
		t.Parallel()
		slice := []string{"xxabxx", "abzzz", "ab", "aXb"}
		got := matching.FindAll("ab", slice, matching.WithMatchStrategy(matching.MatchExact))
		want := []int{2, 1, 0}
		if diff := cmp.Diff(want, idxs(got)); diff != "" {
			t.Fatalf("idxs (-want +got):\n%s", diff)
		}
	})
}

func TestMergeMatchedPreservesTierAndStrategy(t *testing.T) {
	t.Parallel()

	slice := []string{"ab", "xxabxx", "aXb", "abzzz", "nope"}
	in := "ab"
	ignore := cmpopts.IgnoreUnexported(matching.Matched{})

	for _, strategy := range []matching.MatchStrategy{matching.MatchFuzzy, matching.MatchExact} {
		t.Run(fmt.Sprintf("strategy=%d", strategy), func(t *testing.T) {
			t.Parallel()
			opts := []matching.Option{matching.WithMatchStrategy(strategy)}
			full := matching.FindAll(in, slice, opts...)
			prefix := matching.FindAll(in, slice[:2], opts...)
			suffix := matching.FindAllFrom(in, slice, 2, opts...)
			merged := matching.MergeMatched(prefix, suffix)
			if diff := cmp.Diff(full, merged, ignore); diff != "" {
				t.Fatalf("merge != full (-want +got):\n%s", diff)
			}
		})
	}
}

func idxs(m []matching.Matched) []int {
	out := make([]int, len(m))
	for i := range m {
		out[i] = m[i].Idx
	}
	return out
}

func TestInsensitiveFoldLadder(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		hay     string
		in      string
		mode    matching.Mode
		wantPos [2]int
		wantLen int
	}{
		{
			name:    "ascii mixed contiguous",
			hay:     "HelloWorld",
			in:      "helloworld",
			mode:    matching.ModeCaseInsensitive,
			wantPos: [2]int{0, 9},
			wantLen: 1,
		},
		{
			name:    "ascii mixed fuzzy",
			hay:     "Twinkle Snow",
			in:      "ink now",
			mode:    matching.ModeCaseInsensitive,
			wantPos: [2]int{2, 11},
			wantLen: 1,
		},
		{
			name:    "ascii already lower",
			hay:     "helloworld",
			in:      "hello",
			mode:    matching.ModeCaseInsensitive,
			wantPos: [2]int{0, 4},
			wantLen: 1,
		},
		{
			name:    "non-ascii insensitive fold",
			hay:     "ÄBCDEF",
			in:      "äbc",
			mode:    matching.ModeCaseInsensitive,
			wantPos: [2]int{0, 2},
			wantLen: 1,
		},
		{
			name:    "non-ascii already lower",
			hay:     "äbcdef",
			in:      "äbc",
			mode:    matching.ModeCaseInsensitive,
			wantPos: [2]int{0, 2},
			wantLen: 1,
		},
		{
			name:    "non-ascii sensitive rejects",
			hay:     "ÄBCDEF",
			in:      "äbc",
			mode:    matching.ModeCaseSensitive,
			wantLen: 0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := matching.FindAll(c.in, []string{c.hay}, matching.WithMode(c.mode))
			if len(got) != c.wantLen {
				t.Fatalf("len=%d want %d", len(got), c.wantLen)
			}
			if c.wantLen == 0 {
				return
			}
			if got[0].Pos != c.wantPos {
				t.Fatalf("Pos=%v want %v", got[0].Pos, c.wantPos)
			}
		})
	}

	t.Run("folded hay into Calculate", func(t *testing.T) {
		t.Parallel()
		opts := []matching.Option{matching.WithMode(matching.ModeCaseInsensitive)}
		mixed := matching.FindAll("hlwrd", []string{"HelloWorld"}, opts...)
		lower := matching.FindAll("hlwrd", []string{"helloworld"}, opts...)
		if diff := cmp.Diff(lower, mixed, cmpopts.IgnoreFields(matching.Matched{}, "Idx"), cmp.AllowUnexported(matching.Matched{})); diff != "" {
			t.Fatalf("mixed-case fuzzy != prefolded (-lower +mixed):\n%s", diff)
		}
	})
}

func BenchmarkMatch(b *testing.B) {
	benchSlice := []string{
		"Lorem ipsum dolor sit amet, consectetuer adipiscing elit",
		"Aenean commodo ligula eget dolor",
		"Aenean massa",
		"Cum sociis natoque penatibus et magnis dis parturient montes, nascetur ridiculus mus",
		"Donec quam felis, ultricies nec, pellentesque eu, pretium quis, sem",
		"Nulla consequat massa quis enim",
		"Donec pede justo, fringilla vel, aliquet nec, vulputate eget, arcu",
		"In enim justo, rhoncus ut, imperdiet a, venenatis vitae, justo",
		"Nullam dictum felis eu pede mollis pretium",
		"Integer tincidunt",
		"Cras dapibus",
		"Vivamus elementum semper nisi",
		"Aenean vulputate eleifend tellus",
		"Aenean leo ligula, porttitor eu, consequat vitae, eleifend ac, enim",
		"Aliquam lorem ante, dapibus in, viverra quis, feugiat a, tellus",
		"Phasellus viverra nulla ut metus varius laoreet",
		"Quisque rutrum",
		"Aenean imperdiet",
		"Etiam ultricies nisi vel augue",
		"Curabitur ullamcorper ultricies nisi",
		"Nam eget dui",
		"Etiam rhoncus",
		"Maecenas tempus, tellus eget condimentum rhoncus, sem quam semper libero, sit amet adipiscing sem neque sed ipsum",
		"Nam quam nunc, blandit vel, luctus pulvinar, hendrerit id, lorem",
		"Maecenas nec odio et ante tincidunt tempus",
		"Donec vitae sapien ut libero venenatis faucibus",
		"Nullam quis ante",
		"Etiam sit amet orci eget eros faucibus tincidunt",
		"Duis leo",
		"Sed fringilla mauris sit amet nibh",
		"Donec sodales sagittis magna",
		"Sed consequat, leo eget bibendum sodales, augue velit cursus nunc, quis gravida magna mi a libero",
		"Fusce vulputate eleifend sapien",
		"Vestibulum purus quam, scelerisque ut, mollis sed, nonummy id, metus",
		"Nullam accumsan lorem in dui",
		"Cras ultricies mi eu turpis hendrerit fringilla",
		"Vestibulum ante ipsum primis in faucibus orci luctus et ultrices posuere cubilia Curae; In ac dui quis mi consectetuer lacinia",
		"Nam pretium turpis et arcu",
		"Duis arcu tortor, suscipit eget, imperdiet nec, imperdiet iaculis, ipsum",
		"Sed aliquam ultrices mauris",
		"Integer ante arcu, accumsan a, consectetuer eget, posuere ut, mauris",
		"Praesent adipiscing",
		"Phasellus ullamcorper ipsum rutrum nunc",
		"Nunc nonummy metus",
		"Vestibulum volutpat pretium libero",
		"Cras id dui",
		"Aenean ut eros et nisl sagittis vestibulum",
		"Nullam nulla eros, ultricies sit amet, nonummy id, imperdiet feugiat, pede",
		"Sed lectus",
		"Donec mollis hendrerit risus",
		"Phasellus nec sem in justo pellentesque facilisis",
		"Etiam imperdiet imperdiet orci",
		"Nunc nec neque",
		"Phasellus leo dolor, tempus non, auctor et, hendrerit quis, nisi",
		"Curabitur ligula sapien, tincidunt non, euismod vitae, posuere imperdiet, leo",
		"Maecenas malesuada",
		"Praesent congue erat at massa",
		"Sed cursus turpis vitae tortor",
		"Donec posuere vulputate arcu",
		"Phasellus accumsan cursus velit",
		"Vestibulum ante ipsum primis in faucibus orci luctus et ultrices posuere cubilia Curae; Sed aliquam, nisi quis porttitor congue, elit erat euismod orci, ac placerat dolor lectus quis orci",
		"Phasellus consectetuer vestibulum elit",
		"Aenean tellus metus, bibendum sed, posuere ac, mattis non, nunc",
		"Vestibulum fringilla pede sit amet augue",
		"In turpis",
		"Pellentesque posuere",
		"Praesent turpis",
		"Aenean posuere, tortor sed cursus feugiat, nunc augue blandit nunc, eu sollicitudin urna dolor sagittis lacus",
		"Donec elit libero, sodales nec, volutpat a, suscipit non, turpis",
		"Nullam sagittis",
		"Suspendisse pulvinar, augue ac venenatis condimentum, sem libero volutpat nibh, nec pellentesque velit pede quis nunc",
		"Vestibulum ante ipsum primis in faucibus orci luctus et ultrices posuere cubilia Curae; Fusce id purus",
		"Ut varius tincidunt libero",
		"Phasellus dolor",
		"Maecenas vestibulum mollis diam",
		"Pellentesque ut neque",
		"Pellentesque habitant morbi tristique senectus et netus et malesuada fames ac turpis egestas",
		"In dui magna, posuere eget, vestibulum et, tempor auctor, justo",
		"In ac felis quis tortor malesuada pretium",
		"Pellentesque auctor neque nec urna",
		"Proin sapien ipsum, porta a, auctor quis, euismod ut, mi",
		"Aenean viverra rhoncus pede",
		"Pellentesque habitant morbi tristique senectus et netus et malesuada fames ac turpis egestas",
		"Ut non enim eleifend felis pretium feugiat",
		"Vivamus quis mi",
		"Phasellus a est",
		"Phasellus magna",
		"In hac habitasse platea dictumst",
		"Curabitur at lacus ac velit ornare lobortis",
		"Curabitur a felis in nunc fringilla tristique",
		"Morbi mattis ullamcorper velit",
		"Phasellus gravida semper nisi",
		"Nullam vel sem",
		"Pellentesque libero tortor, tincidunt et, tincidunt eget, semper nec, quam",
		"Sed hendrerit",
		"Morbi ac felis",
		"Nunc egestas, augue at pellentesque laoreet, felis eros vehicula leo, at malesuada velit leo quis pede",
		"Donec interdum, metus et hendrerit aliquet, dolor diam sagittis ligula, eget egestas libero turpis vel mi",
		"Nunc nulla",
		"Fusce risus nisl, viverra et, tempor et, pretium in, sapien",
		"Donec venenatis vulputate lorem",
		"Morbi nec metus",
		"Phasellus blandit leo ut odio",
		"Maecenas ullamcorper, dui et placerat feugiat, eros pede varius nisi, condimentum viverra felis nunc et lorem",
		"Sed magna purus, fermentum eu, tincidunt eu, varius ut, felis",
		"In auctor lobortis lacus",
		"Quisque libero metus, condimentum nec, tempor a, commodo mollis, magna",
		"Vestibulum ullamcorper mauris at ligula",
		"Fusce fermentum",
		"Nullam cursus lacinia erat",
		"Praesent blandit laoreet nibh",
		"Fusce convallis metus id felis luctus adipiscing",
		"Pellentesque egestas, neque sit amet convallis pulvinar, justo nulla eleifend augue, ac auctor orci leo non est",
		"Quisque id mi",
		"Ut tincidunt tincidunt erat",
		"Etiam feugiat lorem non metus",
		"Vestibulum dapibus nunc ac augue",
		"Curabitur vestibulum aliquam leo",
		"Praesent egestas neque eu enim",
		"In hac habitasse platea dictumst",
		"Fusce a quam",
		"Etiam ut purus mattis mauris sodales aliquam",
		"Curabitur nisi",
		"Quisque malesuada placerat nisl",
		"Nam ipsum risus, rutrum vitae, vestibulum eu, molestie vel, lacus",
		"Sed augue ipsum, egestas nec, vestibulum et, malesuada adipiscing, dui",
		"Vestibulum facilisis, purus nec pulvinar iaculis, ligula mi congue nunc, vitae euismod ligula urna in dolor",
		"Mauris sollicitudin fermentum libero",
		"Praesent nonummy mi in odio",
		"Nunc interdum lacus sit amet orci",
		"Vestibulum rutrum, mi nec elementum vehicula, eros quam gravida nisl, id fringilla neque ante vel mi",
		"Morbi mollis tellus ac sapien",
		"Phasellus volutpat, metus eget egestas mollis, lacus lacus blandit dui, id egestas quam mauris ut lacus",
		"Fusce vel dui",
		"Sed in libero ut nibh placerat accumsan",
		"Proin faucibus arcu quis ante",
		"In consectetuer turpis ut velit",
		"Nulla sit amet est",
		"Praesent metus tellus, elementum eu, semper a, adipiscing nec, purus",
		"Cras risus ipsum, faucibus ut, ullamcorper id, varius ac, leo",
		"Suspendisse feugiat",
		"Suspendisse enim turpis, dictum sed, iaculis a, condimentum nec, nisi",
		"Praesent nec nisl a purus blandit viverra",
		"Praesent ac massa at ligula laoreet iaculis",
		"Nulla neque dolor, sagittis eget, iaculis quis, molestie non, velit",
		"Mauris turpis nunc, blandit et, volutpat molestie, porta ut, ligula",
		"Fusce pharetra convallis urna",
		"Quisque ut nisi",
		"Donec mi odio, faucibus at, scelerisque quis, convallis in, nisi",
		"Suspendisse non nisl sit amet velit hendrerit rutrum",
		"Ut leo",
		"Ut a nisl id ante tempus hendrerit",
		"Proin pretium, leo ac pellentesque mollis, felis nunc ultrices eros, sed gravida augue augue mollis justo",
		"Suspendisse eu ligula",
		"Nulla facilisi",
		"Donec id justo",
		"Praesent porttitor, nulla vitae posuere iaculis, arcu nisl dignissim dolor, a pretium mi sem ut ipsum",
		"Curabitur suscipit suscipit tellus",
		"Praesent vestibulum dapibus nibh",
		"Etiam iaculis nunc ac metus",
		"Ut id nisl quis enim dignissim sagittis",
		"Etiam sollicitudin, ipsum eu pulvinar rutrum, tellus ipsum laoreet sapien, quis venenatis ante odio sit amet eros",
		"Proin magna",
		"Duis vel nibh at velit scelerisque suscipit",
		"Curabitur turpis",
		"Vestibulum suscipit nulla quis orci",
		"Fusce ac felis sit amet ligula pharetra condimentum",
		"Maecenas egestas arcu quis ligula mattis placerat",
		"Duis lobortis massa imperdiet quam",
		"Suspendisse potenti",
		"Pellentesque commodo eros a enim",
		"Vestibulum turpis sem, aliquet eget, lobortis pellentesque, rutrum eu, nisl",
		"Sed libero",
		"Aliquam erat volutpat",
		"Etiam vitae tortor",
		"Morbi vestibulum volutpat enim",
		"Aliquam eu nunc",
		"Nunc sed turpis",
		"Sed mollis, eros et ultrices tempus, mauris ipsum aliquam libero, non adipiscing dolor urna a orci",
		"Nulla porta dolor",
		"Class aptent taciti sociosqu ad litora torquent per conubia nostra, per inceptos hymenaeos",
		"Pellentesque dapibus hendrerit tortor",
		"Praesent egestas tristique nibh",
		"Sed a libero",
		"Cras varius",
		"Donec vitae orci sed dolor rutrum auctor",
		"Fusce egestas elit eget lorem",
		"Suspendisse nisl elit, rhoncus eget, elementum ac, condimentum eget, diam",
		"Nam at tortor in tellus interdum sagittis",
		"Aliquam lobortis",
		"Donec orci lectus, aliquam ut, faucibus non, euismod id, nulla",
		"Curabitur blandit mollis lacus",
		"Nam adipiscing",
		"Vestibulum eu odio",
		"Vivamus laoreet",
		"Nullam tincidunt adipiscing enim",
		"Phasellus tempus",
		"Proin viverra, ligula sit amet ultrices semper, ligula arcu tristique sapien, a accumsan nisi mauris ac eros",
		"Fusce neque",
		"Suspendisse faucibus, nunc et pellentesque egestas, lacus ante convallis tellus, vitae iaculis lacus elit id tortor",
	}
	in := "cas hr "

	b.ReportAllocs()

	b.Run("case insensitive", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			matching.FindAll(in, benchSlice)
		}
	})
	b.Run("case sensitive", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			matching.FindAll(in, benchSlice, matching.WithMode(matching.ModeCaseSensitive))
		}
	})
}
