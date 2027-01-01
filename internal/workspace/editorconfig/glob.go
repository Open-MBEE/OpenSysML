package editorconfig

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// match reports whether name matches an EditorConfig glob: `*`, `**`, `?`, `[seq]`, `[!seq]`, `{a,b}` and `{n..m}`,
// with a backslash taking the next character literally. `*` and `?` stop at a slash.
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
			return matchStar(glob, name, budget)
		case '{':
			if end := closingBrace(glob); end >= 0 {
				return matchBrace(glob[1:end], glob[end+1:], name, budget)
			}
		}
		var ok bool
		if glob, name, ok = matchOne(glob, name); !ok {
			return false
		}
	}
	return name == ""
}

// matchStar matches a glob that opens with `*` or `**` against name.
func matchStar(glob, name string, budget *int) bool {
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
}

// matchBrace matches a closed brace group's body, a number range or
// alternatives, followed by the rest of the glob, against name.
func matchBrace(body, rest, name string, budget *int) bool {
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
}

// matchOne matches the `?`, `[seq]` or literal character glob opens with against
// the start of name, and returns what is left of both; an unclosed `{` is literal.
func matchOne(glob, name string) (string, string, bool) {
	switch glob[0] {
	case '?':
		if name == "" || name[0] == '/' {
			return glob, name, false
		}
		_, size := utf8.DecodeRuneInString(name)
		return glob[1:], name[size:], true
	case '[':
		return matchSet(glob, name)
	case '\\':
		if len(glob) > 1 {
			glob = glob[1:]
		}
	}
	if name == "" || name[0] != glob[0] {
		return glob, name, false
	}
	return glob[1:], name[1:], true
}

// matchSet matches the `[seq]` or `[!seq]` glob opens with against the first
// character of name; an unclosed `[` is literal.
func matchSet(glob, name string) (string, string, bool) {
	end := strings.IndexByte(glob, ']')
	if end < 0 || name == "" {
		if name == "" || name[0] != '[' {
			return glob, name, false
		}
		return glob[1:], name[1:], true
	}
	set, negate := glob[1:end], false
	if strings.HasPrefix(set, "!") {
		set, negate = set[1:], true
	}
	c, size := utf8.DecodeRuneInString(name)
	if c == '/' || inSet(set, c) == negate {
		return glob, name, false
	}
	return glob[end+1:], name[size:], true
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
