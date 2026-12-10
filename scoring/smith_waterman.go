package scoring

import (
	"fmt"
	"os"
	"sync"
	"unicode"
)

type scratch struct {
	h, d, bonus []int32
}

var scratchPool = sync.Pool{
	New: func() any { return &scratch{} },
}

func growInt32(b []int32, n int) []int32 {
	if cap(b) < n {
		return make([]int32, n)
	}
	return b[:n]
}

func (sc *scratch) ensure(n1, n2 int) {
	need := (n1 + 1) * (n2 + 1)
	sc.h = growInt32(sc.h, need)
	sc.d = growInt32(sc.d, need)
	sc.bonus = growInt32(sc.bonus, n1)
}

const (
	openGap int32 = 5 // Gap opening penalty.
	extGap  int32 = 1 // Gap extension penalty.

	matchScore    int32 = 5
	mismatchScore int32 = 1

	firstCharBonus int32 = 3 // Bonus for an s1 rune that starts s1 or follows a delimiter.
)

// smithWaterman calculates a simularity score between s1 and s2
// by smith-waterman algorithm. smith-waterman algorithm is one of
// local alignment algorithms and it uses dynamic programming.
//
// In this smith-waterman algorithm, we use the affine gap penalty.
// Please see https://en.wikipedia.org/wiki/Gap_penalty#Affine for additional
// information about the affine gap penalty.
//
// We calculate the gap penalty with the Gotoh algorithm, which reduces
// the calculation from M squared times N steps to M times N.
// Please see ftp://150.128.97.71/pub/Bioinformatica/gotoh1982.pdf for more details.
func smithWaterman(s1, s2 []rune) (int, [2]int) {
	if len(s1) == 0 {
		// If the length of s1 is 0, also the length of s2 is 0.
		return 0, [2]int{-1, -1}
	}

	n1, n2 := len(s1), len(s2)
	stride := n2 + 1

	sc := scratchPool.Get().(*scratch)
	defer scratchPool.Put(sc)
	sc.ensure(n1, n2)
	clear(sc.h)
	clear(sc.d)
	clear(sc.bonus)
	H, D, bonus := sc.h, sc.d, sc.bonus

	for i := 0; i <= n1; i++ {
		D[i*stride] = -openGap - int32(i)*extGap
	}

	fillBonuses(bonus, s1)

	var maxScore int32
	var maxI int
	var maxJ int
	for i := 1; i <= n1; i++ {
		row := i * stride
		prevRow := (i - 1) * stride
		for j := 1; j <= n2; j++ {
			var score int32
			if s1[i-1] != s2[j-1] {
				score = H[prevRow+j-1] - mismatchScore
			} else {
				score = H[prevRow+j-1] + matchScore + bonus[i-1]
			}
			H[row+j] += max(D[prevRow+j], score, 0)

			D[row+j] = max(H[prevRow+j]-openGap, D[prevRow+j]-extGap)

			// Update the max score.
			// Do not pick a position that is less than the length of s2.
			if H[row+j] > maxScore && i >= j {
				maxScore = H[row+j]
				maxI = i - 1
				maxJ = j - 1
			}
		}
	}

	if isDebug() {
		fmt.Printf("max score = %d (%d, %d)\n\n", maxScore, maxI, maxJ)
		printMatrix(s1, s2, H)
		printMatrix(s1, s2, D)
	}

	from, to := matchedRange(s1, s2, maxI, maxJ)

	// We adjust scores by the weight per one rune.
	return int(float32(maxScore) * (float32(maxScore) / float32(n1))), [2]int{from, to}
}

// fillBonuses sets the bonus for each s1 rune that starts a word.
func fillBonuses(bonus []int32, s1 []rune) {
	bonus[0] = firstCharBonus
	prevIsDelimiter := isDelimiter(s1[0])
	for i, r := range s1[1:] {
		isDelimiter := isDelimiter(r)
		if prevIsDelimiter && !isDelimiter {
			bonus[i+1] = firstCharBonus
		}
		prevIsDelimiter = isDelimiter
	}
}

// matchedRange finds the s1 range that contains the matched s2 runes around the best score cell.
func matchedRange(s1, s2 []rune, maxI, maxJ int) (from, to int) {
	n1, n2 := len(s1), len(s2)
	cnt := 1

	// maxJ is the last index of s2.
	// If maxJ is equal to the length of s2, it means there are no matched runes after maxJ.
	if maxJ == n2-1 {
		to = maxI
	} else {
		j := maxJ + 1
		for i := maxI + 1; i < n1; i++ {
			if unicode.ToLower(s1[i]) == unicode.ToLower(s2[j]) {
				cnt++
				j++
				if j == n2 {
					to = i + 1
					break
				}
			}
		}
	}

	for i := maxI - 1; i > 0; i-- {
		if cnt == n2 {
			from = i + 1
			break
		}
		if unicode.ToLower(s1[i]) == unicode.ToLower(s2[n2-1-cnt]) {
			cnt++
		}
	}
	return from, to
}

// printMatrix dumps a score matrix for DEBUG output.
func printMatrix(s1, s2 []rune, m []int32) {
	n1, n2 := len(s1), len(s2)
	stride := n2 + 1
	fmt.Printf("%4c     ", '|')
	for i := range n2 {
		fmt.Printf("%3c ", s2[i])
	}
	fmt.Printf("\n-------------------------\n")

	fmt.Print("   | ")
	for i := 0; i <= n1; i++ {
		if i != 0 {
			fmt.Printf("%3c| ", s1[i-1])
		}
		base := i * stride
		for j := 0; j <= n2; j++ {
			fmt.Printf("%3d ", m[base+j])
		}
		fmt.Println()
	}
	fmt.Println()
}

func isDebug() bool {
	return os.Getenv("DEBUG") != ""
}

var delimiterRunes = map[rune]any{
	'(': nil,
	'[': nil,
	'{': nil,
	'/': nil,
	'-': nil,
	'_': nil,
	'.': nil,
}

func isDelimiter(r rune) bool {
	if _, ok := delimiterRunes[r]; ok {
		return true
	}
	return unicode.IsSpace(r)
}
