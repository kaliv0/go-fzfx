package scoring

import "testing"

func TestCalculate(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		s1, s2    string
		willPanic bool
	}{
		"must not panic":  {s1: "foo", s2: "foo"},
		"must not panic2": {s1: "", s2: ""},
		"must panic":      {s1: "foo", s2: "foobar", willPanic: true},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			panicked := true
			func() {
				defer func() { _ = recover() }()
				Calculate(c.s1, c.s2)
				panicked = false
			}()
			if panicked != c.willPanic {
				t.Fatalf("panicked = %v, want %v", panicked, c.willPanic)
			}
		})
	}
}
