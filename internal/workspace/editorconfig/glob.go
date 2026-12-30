package editorconfig

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// match reports whether name matches an EditorConfig glob: `*` is any run
// without a slash, `**` any run, `?` one character but a slash, `[seq]` and
// `[!seq]` one character in or out of a set, `{a,b}` any of the alternatives
// and `{n..m}` any integer in the range. A backslash takes the next character
// literally.
func match(glob, name string) bool {
	// Every alternative of a brace group is tried, so the work is bounded by
	// the steps taken rather than by the pattern's shape.
	budget := 100000
	return matchFrom(glob, name, &budget)
}

func matchFrom(glob, name string, budget *int) bool {
	for len(glob) > 0 {
		if *budget--; *budget < 0 {
			return false
		}
		switch glob[0] {
		case '*':
			any := strings.HasPrefix(glob, "**")
			rest := strings.TrimLeft(glob, "*")
			// `**/` also matches no directory at all.
			if any && strings.HasPrefix(rest, "/") && matchFrom(rest[1:], name, budget) {
				return true
			}
			for i := 0; ; i++ {
				if matchFrom(rest, name[i:], budget) {
					return true
				}
				if i == len(name) || (!any && name[i] == '/') {
					return false
				}
			}
		case '?':
			if name == "" || name[0] == '/' {
				return false
			}
			_, size := utf8.DecodeRuneInString(name)
			glob, name = glob[1:], name[size:]
		case '[':
			end := strings.IndexByte(glob, ']')
			if end < 0 || name == "" {
				return name != "" && name[0] == '[' && matchFrom(glob[1:], name[1:], budget)
			}
			set, negate := glob[1:end], false
			if strings.HasPrefix(set, "!") {
				set, negate = set[1:], true
			}
			c, size := utf8.DecodeRuneInString(name)
			if c == '/' || inSet(set, c) == negate {
				return false
			}
			glob, name = glob[end+1:], name[size:]
		case '{':
			end := closingBrace(glob)
			if end < 0 {
				if name == "" || name[0] != '{' {
					return false
				}
				glob, name = glob[1:], name[1:]
				continue
			}
			body, rest := glob[1:end], glob[end+1:]
			if lo, hi, ok := numberRange(body); ok {
				for i := 1; i <= len(name); i++ {
					if n, err := strconv.Atoi(name[:i]); err == nil && n >= lo && n <= hi &&
						strconv.Itoa(n) == name[:i] && matchFrom(rest, name[i:], budget) {
						return true
					}
				}
				return false
			}
			alternatives := splitAlternatives(body)
			if len(alternatives) < 2 {
				// `{single}` is literal braces around the text.
				alternatives = []string{"\\{" + body + "\\}"}
			}
			for _, alt := range alternatives {
				if matchFrom(alt+rest, name, budget) {
					return true
				}
			}
			return false
		case '\\':
			if len(glob) > 1 {
				glob = glob[1:]
			}
			fallthrough
		default:
			if name == "" || name[0] != glob[0] {
				return false
			}
			glob, name = glob[1:], name[1:]
		}
	}
	return name == ""
}

func inSet(set string, c rune) bool {
	runes := []rune(set)
	for i := 0; i < len(runes); i++ {
		if i+2 < len(runes) && runes[i+1] == '-' {
			if runes[i] <= c && c <= runes[i+2] {
				return true
			}
			i += 2
			continue
		}
		if runes[i] == c {
			return true
		}
	}
	return false
}

// closingBrace is the index of the `}` matching the `{` glob opens with.
func closingBrace(glob string) int {
	depth := 0
	for i := 0; i < len(glob); i++ {
		switch glob[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// splitAlternatives splits a brace group's body at its top-level commas.
func splitAlternatives(body string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, body[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, body[start:])
}

func numberRange(body string) (lo, hi int, ok bool) {
	a, b, found := strings.Cut(body, "..")
	if !found {
		return 0, 0, false
	}
	lo, errLo := strconv.Atoi(a)
	hi, errHi := strconv.Atoi(b)
	return lo, hi, errLo == nil && errHi == nil
}
