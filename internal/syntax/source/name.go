package source

import "strings"

// NameText writes a name as the notation spells it: one that is no basic name is quoted
// as an unrestricted name with its escapes written (KerML §8.2.2), so it parses back.
func NameText(name string) string {
	if IsIdentifier(name) && !IsKeyword(name) {
		return name
	}
	return UnrestrictedNameText(name)
}

// QualifiedNameText writes a qualified name segment by segment, since each
// segment is a name of its own and is quoted on its own. An empty name is
// written as it stands.
func QualifiedNameText(fqn string) string {
	if fqn == "" {
		return fqn
	}
	return QualifiedNameOf(strings.Split(fqn, "::"))
}

// QualifiedNameOf writes names, outermost first, as one qualified name, each
// quoted on its own; a name may hold `::`, so the text is read back exactly.
func QualifiedNameOf(names []string) string {
	segments := make([]string, len(names))
	for i, name := range names {
		segments[i] = NameText(name)
	}
	return strings.Join(segments, "::")
}

// QualifiedNameSegments reads a qualified name back into its names, quotes dropped and
// escapes decoded. A bare segment is read as written, so names joined unquoted read back.
func QualifiedNameSegments(text string) ([]string, bool) {
	var names []string
	for {
		name, rest, ok := readName(text)
		if !ok {
			return nil, false
		}
		names = append(names, name)
		if rest == "" {
			return names, true
		}
		if !strings.HasPrefix(rest, "::") {
			return nil, false
		}
		text = rest[2:]
	}
}

// MetadataPathSegments splits a metadata path into the metadata definition's
// segments and the feature name.
func MetadataPathSegments(path string) (definition []string, feature string, ok bool) {
	if segments, ok := QualifiedNameSegments(path); ok && len(segments) >= 2 {
		return segments[:len(segments)-1], segments[len(segments)-1], true
	}
	separator := strings.LastIndex(path, "::")
	if separator <= 0 || separator+2 >= len(path) {
		return nil, "", false
	}
	definition, ok = QualifiedNameSegments(path[:separator])
	if !ok || len(definition) == 0 {
		return nil, "", false
	}
	feature = path[separator+2:]
	if segments, ok := MemberPathSegments(feature); ok && len(segments) == 1 {
		feature = segments[0]
	}
	return definition, feature, true
}

// MemberPathOf writes the segments of a member path, outermost first, joined
// by '.', each quoted on its own like a qualified name segment.
func MemberPathOf(names []string) string {
	segments := make([]string, len(names))
	for i, name := range names {
		segments[i] = NameText(name)
	}
	return strings.Join(segments, ".")
}

// PathName is one name of a member path: its text, decoded, and whether it was written 'quoted'.
type PathName struct {
	Name   string
	Quoted bool
}

// MemberPathNames reads a member path — `.`-joined basic or 'quoted' names, a bare name
// being a one-name path — keeping which names were quoted; false when malformed.
func MemberPathNames(text string) ([]PathName, bool) {
	var names []PathName
	for {
		name, rest, ok := readBasicOrQuotedName(text)
		if !ok {
			return nil, false
		}
		names = append(names, PathName{Name: name, Quoted: strings.HasPrefix(text, "'")})
		if rest == "" {
			return names, true
		}
		if !strings.HasPrefix(rest, ".") || rest == "." {
			return nil, false
		}
		text = rest[1:]
	}
}

// MemberPathSegments reads a member path as MemberPathNames does, into its names alone.
func MemberPathSegments(text string) ([]string, bool) {
	names, ok := MemberPathNames(text)
	if !ok {
		return nil, false
	}
	segments := make([]string, len(names))
	for i, name := range names {
		segments[i] = name.Name
	}
	return segments, true
}

// ReferenceEndNames rewrites a typing's references — `, ` apart, each a
// qualified name or feature chain, `$::` led or `~` conjugated — by the name
// each ends in, `~` kept; text that does not read as such is returned as it is.
func ReferenceEndNames(text string) string {
	var ends []string
	rest := text
	for {
		conjugated := strings.HasPrefix(rest, "~")
		rest = strings.TrimPrefix(strings.TrimPrefix(rest, "~"), "$::")
		var end string
		for {
			name, after, ok := readBasicOrQuotedName(rest)
			if !ok {
				return text
			}
			end, rest = name, after
			if strings.HasPrefix(rest, "::") {
				rest = rest[2:]
			} else if strings.HasPrefix(rest, ".") {
				rest = rest[1:]
			} else {
				break
			}
		}
		end = NameText(end)
		if conjugated {
			end = "~" + end
		}
		ends = append(ends, end)
		if rest == "" {
			return strings.Join(ends, ", ")
		}
		if !strings.HasPrefix(rest, ", ") {
			return text
		}
		rest = rest[2:]
	}
}

// ReferenceQualifiedNames reads a typing's references — `, ` apart, `$::` led or
// `~` conjugated — into each one's names; a feature chain, or text that does not
// read as references, contributes none.
func ReferenceQualifiedNames(text string) [][]string {
	var refs [][]string
	rest := text
	for {
		rest = strings.TrimPrefix(strings.TrimPrefix(rest, "~"), "$::")
		var names []string
		chain := false
		for {
			name, after, ok := readBasicOrQuotedName(rest)
			if !ok {
				return nil
			}
			names, rest = append(names, name), after
			if strings.HasPrefix(rest, "::") {
				rest = rest[2:]
			} else if strings.HasPrefix(rest, ".") {
				rest, chain = rest[1:], true
			} else {
				break
			}
		}
		if !chain {
			refs = append(refs, names)
		}
		if rest == "" {
			return refs
		}
		if !strings.HasPrefix(rest, ", ") {
			return nil
		}
		rest = rest[2:]
	}
}

// readName reads one name off the front of text: a quoted one up to its closing
// quote, else a bare one up to `::`.
func readName(text string) (name, rest string, ok bool) {
	if text == "" || text[0] == '\'' {
		return readQuotedName(text)
	}
	end := strings.Index(text, "::")
	if end < 0 {
		end = len(text)
	}
	name = text[:end]
	return name, text[end:], name != "" && !strings.Contains(name, "'")
}

// readBasicOrQuotedName reads one name off the front of text: a quoted one up to
// its closing quote, else a basic name up to the first byte that cannot continue it.
func readBasicOrQuotedName(text string) (name, rest string, ok bool) {
	if text == "" || text[0] == '\'' {
		return readQuotedName(text)
	}
	end := 0
	for end < len(text) && IsIdentCont(text[end]) {
		end++
	}
	name = text[:end]
	return name, text[end:], IsIdentifier(name)
}

// readQuotedName reads a quoted name off the front of text, its escapes decoded;
// An empty quoted body is the empty name, the repetition of KerML §8.2.2.3 admitting no character.
func readQuotedName(text string) (name, rest string, ok bool) {
	if text == "" || text[0] != '\'' {
		return "", "", false
	}
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '\'':
			return Unescape(text[1:i]), text[i+1:], true
		}
	}
	return "", "", false
}
