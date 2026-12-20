package source

import (
	"unicode"

	"golang.org/x/text/width"
)

// DisplayWidth is the number of terminal cells s occupies: two per East Asian
// wide or fullwidth rune, none per combining mark, one per other rune.
func DisplayWidth(s string) int {
	cells := 0
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r):
		case width.LookupRune(r).Kind() == width.EastAsianWide,
			width.LookupRune(r).Kind() == width.EastAsianFullwidth:
			cells += 2
		default:
			cells++
		}
	}
	return cells
}
