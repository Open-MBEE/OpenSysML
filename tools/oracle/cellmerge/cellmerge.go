// Package cellmerge merges three versions of a line-oriented count baseline cell by cell, where
// git's line merge conflicts as soon as two branches move counts on neighbouring lines.
package cellmerge

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// line is one line of a baseline: its text with every cell replaced by a placeholder, the
// cells themselves, and the key that addresses it in the other versions.
type line struct {
	key    string
	parts  []string
	counts []cell
}

// SumScheme opens a digest that merges: the XOR of one SHA-256 per record, in hex, so the digest
// of the records two sides wrote apart is base ^ ours ^ theirs.
const SumScheme = "xor-sha256:"

// sumDigits is the length of a sum as written.
const sumDigits = 64

// cell is a value a merge combines: a count, or the sum that follows a SumScheme.
type cell struct {
	count int
	sum   []byte
}

func (c cell) equal(other cell) bool { return c.count == other.count && bytes.Equal(c.sum, other.sum) }

func (c cell) String() string {
	if c.sum != nil {
		return hex.EncodeToString(c.sum)
	}
	return strconv.Itoa(c.count)
}

// moved is the cell both sides moved from base, each its own way: the sum of the movements.
func moved(base, ours, theirs cell) cell {
	if ours.sum == nil {
		return cell{count: ours.count + theirs.count - base.count}
	}
	sum := make([]byte, len(ours.sum))
	for i := range sum {
		sum[i] = base.sum[i] ^ ours.sum[i] ^ theirs.sum[i]
	}
	return cell{sum: sum}
}

// Conflict is a movement the cells cannot merge; the caller falls back to re-recording.
type Conflict struct{ Reason string }

func (c *Conflict) Error() string { return c.Reason }

// Result is a merged baseline and what the merge did to it.
type Result struct {
	Content []byte
	// Summed names the lines a count of which both sides moved differently, merged as
	// ours + theirs - base; only a check that reproduces the result makes it the measurement.
	Summed []string
}

// Merge merges ours and theirs over base: a count one side moved takes that side's value, one both
// moved takes the sum of the movements. Lines are addressed by text and enclosing lines, not position.
func Merge(base, ours, theirs []byte) (*Result, error) {
	b, err := parse(base)
	if err != nil {
		return nil, err
	}
	o, err := parse(ours)
	if err != nil {
		return nil, err
	}
	t, err := parse(theirs)
	if err != nil {
		return nil, err
	}
	inOurs, inTheirs := index(o), index(t)
	if err := replacedByBoth(b, o, t, inOurs, inTheirs); err != nil {
		return nil, err
	}
	if err := changedAmongPlacedObjects(b, o, t); err != nil {
		return nil, err
	}
	result := &Result{}
	at := make(map[string]int, len(b))
	for i, l := range b {
		at[l.key] = i
	}
	ourKept, theirKept := inPlace(o, at), inPlace(t, at)
	// A line one side moved takes the other side's movement of its counts to where it went.
	carry := func(side []line, kept, otherKept map[string]bool, other map[string]line) {
		result.Summed = append(result.Summed, carryCounts(b, at, side, kept, otherKept, other)...)
	}
	carry(o, ourKept, theirKept, inTheirs)
	carry(t, theirKept, ourKept, inOurs)
	ourEdits, theirEdits := editsOf(o, b, at, ourKept), editsOf(t, b, at, theirKept)
	ourPlaces, theirPlaces := ourEdits.places(), theirEdits.places()
	ourEdits.follow(theirPlaces)
	theirEdits.follow(ourPlaces)
	// Base gives the places, so that the sides merge alike whichever is ours: before each line of
	// base come the lines either side added there, and a line of base both kept stays, or else
	// the line a side wrote in its stead or the lines a side wrote where it dropped the lines from there on.
	m := &merging{placed: make(map[string]line)}
	for i := 0; i <= len(b); i++ {
		mine, yours := ourEdits.added[i], theirEdits.added[i]
		if i < len(b) && !(ourKept[b[i].key] && theirKept[b[i].key]) && !ourEdits.rewrote(i) && !theirEdits.rewrote(i) {
			// The line goes with none in its stead: what a side wrote there is in one place with
			// what was added before it, as an added line may sort behind a written one.
			mine, yours = slices.Concat(mine, ourEdits.written[i]), slices.Concat(yours, theirEdits.written[i])
		}
		if err := m.emit(interleave(mine, yours)); err != nil {
			return nil, err
		}
		if i == len(b) {
			break
		}
		ourLine, oursMoved := inOurs[b[i].key]
		theirLine, theirsMoved := inTheirs[b[i].key]
		summed, err := m.emitBaseLine(b[i],
			sideLine{line: ourLine, kept: ourKept[b[i].key], moved: oursMoved && !ourKept[b[i].key], rewritten: rewrittenAt(ourEdits, i)},
			sideLine{line: theirLine, kept: theirKept[b[i].key], moved: theirsMoved && !theirKept[b[i].key], rewritten: rewrittenAt(theirEdits, i)})
		if err != nil {
			return nil, err
		}
		result.Summed = append(result.Summed, summed...)
	}
	// A line a side moved is where that side put it, which is not where the other has it.
	moves := func(key string) bool {
		_, known := at[key]
		return known && !(ourKept[key] && theirKept[key])
	}
	for _, side := range [][]line{o, t} {
		if !m.ordered(side, moves) {
			return nil, &Conflict{Reason: "the sides order the lines they both added differently"}
		}
	}
	if l, ok := oftener(m.merged, o, t); ok {
		return nil, &Conflict{Reason: fmt.Sprintf("the merged lines have %q more often than either side", l.text())}
	}
	var out strings.Builder
	for _, l := range m.merged {
		out.WriteString(l.text())
		out.WriteByte('\n')
	}
	content := out.String()
	if !ended(ours, base, theirs) {
		content = strings.TrimSuffix(content, "\n")
	}
	result.Content = []byte(content)
	if err := stillJSON(result.Content, ours, theirs); err != nil {
		return nil, err
	}
	return result, nil
}

// carryCounts merges, into each line side moved from where base has it and the other side kept,
// the other side's movement of its counts, and names the lines a count of which was summed.
func carryCounts(base []line, at map[string]int, side []line, kept, otherKept map[string]bool, other map[string]line) []string {
	var summedLines []string
	for j, l := range side {
		i, known := at[l.key]
		yours, has := other[l.key]
		if !known || kept[l.key] || !has || !otherKept[l.key] {
			continue
		}
		cells, summed := mergeCounts(base[i].counts, l.counts, yours.counts)
		side[j].counts = cells
		if summed {
			summedLines = append(summedLines, side[j].text())
		}
	}
	return summedLines
}

// sideLine is what one side did with a line of base: its line where the side still has it,
// whether it kept the line in place or moved it, and the line it wrote in its stead, if any.
type sideLine struct {
	line        line
	kept, moved bool
	rewritten   *line
}

// rewrittenAt is the line a side wrote in the stead of line i of base, or nil.
func rewrittenAt(e edits, i int) *line {
	if l, ok := e.rewritten[i]; ok {
		return &l
	}
	return nil
}

// emitBaseLine places what the sides made of a line of base: the line both kept, with its counts
// merged, or the line a side wrote in its stead. It names the line if a count of it was summed.
func (m *merging) emitBaseLine(base line, ours, theirs sideLine) ([]string, error) {
	switch {
	case ours.kept && theirs.kept:
		cells, summed := mergeCounts(base.counts, ours.line.counts, theirs.line.counts)
		ours.line.counts = cells
		var names []string
		if summed {
			names = []string{ours.line.text()}
		}
		return names, m.emit([]line{ours.line})
	case ours.kept && !theirs.moved && !equal(ours.line.counts, base.counts), theirs.kept && !ours.moved && !equal(theirs.line.counts, base.counts):
		// A removal stands unless the other side moved a count on the line.
		return nil, &Conflict{Reason: fmt.Sprintf("one side removed %q and the other moved its counts", base.text())}
	case ours.rewritten != nil && theirs.rewritten != nil:
		return nil, m.emit([]line{*ours.rewritten, *theirs.rewritten})
	case ours.rewritten != nil && theirs.kept:
		return nil, m.emit([]line{*ours.rewritten})
	case theirs.rewritten != nil && ours.kept:
		return nil, m.emit([]line{*theirs.rewritten})
	case ours.rewritten != nil || theirs.rewritten != nil:
		return nil, &Conflict{Reason: fmt.Sprintf("one side removed %q and the other rewrote it", base.text())}
	}
	return nil, nil
}

// stillJSON refuses merged lines that are not the JSON document both sides are: lines are merged
// without their syntax, so a separator may go astray or a row both sides added come out twice.
func stillJSON(merged, ours, theirs []byte) error {
	if !json.Valid(ours) || !json.Valid(theirs) {
		return nil
	}
	switch {
	case !json.Valid(merged):
		return &Conflict{Reason: "the merged lines are no JSON document, as both sides are"}
	case twiceNamed(merged) && !twiceNamed(ours) && !twiceNamed(theirs):
		return &Conflict{Reason: "the merged lines name a member of a JSON object twice, as neither side does"}
	}
	return nil
}

// oftener finds a line the merged lines have more often under one parent than either side does,
// counts aside. A side may repeat a line, as the elements of a list do, and the merge keeps as
// many as the side that has the most; one more is a line both sides wrote, written twice.
func oftener(merged, ours, theirs []line) (line, bool) {
	tally := func(lines []line) map[string]int {
		times := make(map[string]int, len(lines))
		for _, l := range lines {
			times[unnumbered(l.key)]++
		}
		return times
	}
	mine, yours := tally(ours), tally(theirs)
	times := make(map[string]int, len(merged))
	for _, l := range merged {
		r := unnumbered(l.key)
		times[r]++
		if times[r] > max(mine[r], yours[r]) {
			return l, true
		}
	}
	return line{}, false
}

// unnumbered is a line's key without the ordinal that tells its repeats under one parent apart.
func unnumbered(key string) string {
	own := strings.LastIndex(key, "\x01")
	if ordinal := strings.LastIndex(key, "\x02"); ordinal > own {
		return key[:ordinal]
	}
	return key
}

// twiceNamed reports a JSON document an object of which names a member twice, of which a reader
// keeps one value without a word.
func twiceNamed(document []byte) bool {
	// names is nil in a list; name tells that an object's next token names a member.
	type level struct {
		names map[string]bool
		name  bool
	}
	var open []level
	decoder := json.NewDecoder(bytes.NewReader(document))
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		switch token {
		case json.Delim('{'):
			open = append(open, level{names: make(map[string]bool), name: true})
			continue
		case json.Delim('['):
			open = append(open, level{})
			continue
		case json.Delim('}'), json.Delim(']'):
			open = open[:len(open)-1]
		}
		if len(open) == 0 {
			continue
		}
		top := &open[len(open)-1]
		if top.names == nil {
			continue
		}
		if !top.name {
			top.name = true
			continue
		}
		name := token.(string)
		if top.names[name] {
			return true
		}
		top.names[name], top.name = true, false
	}
}

// ended reports whether the merged file ends in a newline, which it does as ours does unless
// only theirs changed that.
func ended(ours, base, theirs []byte) bool {
	end := func(content []byte) bool { return bytes.HasSuffix(content, []byte("\n")) }
	if end(ours) == end(base) {
		return end(theirs)
	}
	return end(ours)
}

// edits is what a side did to the lines of base it does not have any more, by their index in base.
type edits struct {
	// added lists the lines the side added before a line of base, or after the last at len(base).
	added map[int][]line
	// rewritten holds the line the side wrote in the stead of a line of base, which is the next
	// line of that name it wrote where it dropped the line.
	rewritten map[int]line
	// written lists the other lines the side wrote where it dropped lines of base from one on.
	written map[int][]line
}

// rewrote reports whether the side wrote a line in the stead of the line of base.
func (e edits) rewrote(i int) bool {
	_, rewrote := e.rewritten[i]
	return rewrote
}

// place is where a side wrote a line it added: before a line of base it kept, or where it dropped
// the lines of base from one on.
type place struct {
	at      int
	dropped bool
}

// places tells where the side wrote each line it added.
func (e edits) places() map[string]place {
	places := make(map[string]place)
	for i, lines := range e.added {
		for _, l := range lines {
			places[l.key] = place{at: i}
		}
	}
	for i, lines := range e.written {
		for _, l := range lines {
			places[l.key] = place{at: i, dropped: true}
		}
	}
	return places
}

// follow moves the lines the side wrote where it dropped lines of base to where the other side
// wrote them too, if that is further on, with the lines that follow them: the other side kept
// more of the lines around them, so it tells where they go.
func (e edits) follow(places map[string]place) {
	moved := make(map[place][]line)
	for _, from := range slices.Sorted(maps.Keys(e.written)) {
		lines := e.written[from]
		to, moving := place{at: from, dropped: true}, false
		for i, l := range lines {
			if other, ok := places[l.key]; ok && (other.at > to.at || other.at == to.at && to.dropped && !other.dropped) {
				if !moving {
					moving = true
					e.written[from] = lines[:i:i]
					if other.at == from {
						// Lines added there come before those written there, so the ones before go along.
						moved[other] = lines[:i:i]
						delete(e.written, from)
					}
				}
				to = other
			}
			if moving {
				moved[to] = append(moved[to], l)
			}
		}
	}
	for to, lines := range moved {
		if to.dropped {
			e.written[to.at] = append(lines, e.written[to.at]...)
		} else {
			e.added[to.at] = append(lines, e.added[to.at]...)
		}
	}
}

// inPlace names the lines of base a side kept in their order: the longest run of its lines that
// follows base's. A line of base outside it the side moved, which is to drop it and write it anew;
// so the elements of a list are, behind one a side added, as the n-th of them is told by its place.
func inPlace(side []line, at map[string]int) map[string]bool {
	var ends, before []int // ends[n] is the line a run of n+1 lines ends on at the least index of base
	chosen := make([]int, 0, len(side))
	for j, l := range side {
		i, known := at[l.key]
		if !known {
			continue
		}
		n, _ := slices.BinarySearchFunc(ends, i, func(end, i int) int { return at[side[chosen[end]].key] - i })
		previous := -1
		if n > 0 {
			previous = ends[n-1]
		}
		chosen = append(chosen, j)
		before = append(before, previous)
		if n == len(ends) {
			ends = append(ends, len(chosen)-1)
		} else {
			ends[n] = len(chosen) - 1
		}
	}
	kept := make(map[string]bool)
	if len(ends) == 0 {
		return kept
	}
	for c := ends[len(ends)-1]; c >= 0; c = before[c] {
		kept[side[chosen[c]].key] = true
	}
	return kept
}

// editsOf reads a side's edits off its lines, given base, the index in it of each of its lines
// and those of them the side kept in place.
func editsOf(side, base []line, at map[string]int, kept map[string]bool) edits {
	e := edits{added: make(map[int][]line), rewritten: make(map[int]line), written: make(map[int][]line)}
	// settle files the lines the side wrote where it dropped the lines of base from one to another.
	settle := func(from, to int, fresh []line) {
		switch {
		case len(fresh) == 0:
		case from == to:
			e.added[from] = fresh
		default:
			e.written[from] = fresh
		}
	}
	next := 0
	var fresh []line
	between := func(to int) {
		from, unpaired := next, 0
		for i := next; i < to; i++ {
			for j := unpaired; j < len(fresh); j++ {
				if name(fresh[j]) != name(base[i]) {
					continue
				}
				settle(from, i, fresh[unpaired:j])
				e.rewritten[i] = fresh[j]
				from, unpaired = i+1, j+1
				break
			}
		}
		settle(from, to, fresh[unpaired:])
		fresh = nil
	}
	for _, l := range side {
		if !kept[l.key] {
			fresh = append(fresh, l)
			continue
		}
		i := at[l.key]
		between(i)
		next = i + 1
	}
	between(len(base))
	return e
}

// name is what a line is called whatever it tells: its first field, or the JSON string it opens with.
func name(l line) string {
	text := strings.TrimLeft(l.text(), " \t")
	if strings.HasPrefix(text, `"`) {
		if end := strings.Index(text[1:], `"`); end >= 0 {
			return text[:end+2]
		}
	}
	if end := strings.IndexAny(text, " \t"); end >= 0 {
		return text[:end]
	}
	return text
}

// interleave merges the lines the two sides wrote in one place: a line both wrote is one line,
// and between two such lines each side's lines keep their order, the blocks of the two sides in
// the order of their first lines, so that the result is the same whichever side is ours.
func interleave(ours, theirs []line) []line {
	if len(ours) == 0 {
		return theirs
	}
	if len(theirs) == 0 {
		return ours
	}
	inTheirs := index(theirs)
	inOurs := index(ours)
	// run cuts the lines of a side before the first that the other side wrote too.
	run := func(lines []line, other map[string]line) (alone, rest []line) {
		for i, l := range lines {
			if _, ok := other[l.key]; ok {
				return lines[:i], lines[i:]
			}
		}
		return lines, nil
	}
	var merged []line
	for len(ours) > 0 || len(theirs) > 0 {
		var mine, yours []line
		mine, ours = run(ours, inTheirs)
		yours, theirs = run(theirs, inOurs)
		merged = append(merged, interleaveBlocks(blocks(mine), blocks(yours))...)
		// The line both wrote, once from each side: emit tells two orders or two tallies apart.
		if len(ours) > 0 {
			merged, ours = append(merged, ours[0]), ours[1:]
		}
		if len(theirs) > 0 {
			merged, theirs = append(merged, theirs[0]), theirs[1:]
		}
	}
	return merged
}

// blocks cuts lines into their least indented lines, each with the lines under it and the line
// that closes it.
func blocks(lines []line) [][]line {
	indent := func(l line) int {
		text := l.text()
		if strings.TrimSpace(text) == "" {
			return len(text) + 1
		}
		return len(text) - len(strings.TrimLeft(text, " \t"))
	}
	least := -1
	for _, l := range lines {
		if n := indent(l); least < 0 || n < least {
			least = n
		}
	}
	var cut [][]line
	for _, l := range lines {
		if len(cut) == 0 || indent(l) == least && !closes(l.text()) {
			cut = append(cut, nil)
		}
		cut[len(cut)-1] = append(cut[len(cut)-1], l)
	}
	return cut
}

func interleaveBlocks(ours, theirs [][]line) []line {
	var merged []line
	for len(ours) > 0 && len(theirs) > 0 {
		if mine, yours := ours[0][0], theirs[0][0]; mine.text() < yours.text() || mine.text() == yours.text() && mine.key < yours.key {
			merged, ours = append(merged, ours[0]...), ours[1:]
		} else {
			merged, theirs = append(merged, theirs[0]...), theirs[1:]
		}
	}
	for _, block := range append(ours, theirs...) {
		merged = append(merged, block...)
	}
	return merged
}

// merging is the merged file under construction.
type merging struct {
	merged []line
	placed map[string]line
}

// emit places lines; one placed before is the line both sides added, which stays where it is.
func (m *merging) emit(lines []line) error {
	for _, l := range lines {
		if placed, ok := m.placed[l.key]; ok {
			if !equal(l.counts, placed.counts) {
				return &Conflict{Reason: fmt.Sprintf("both sides added %q with different counts", l.text())}
			}
			continue
		}
		m.merged = append(m.merged, l)
		m.placed[l.key] = l
	}
	return nil
}

// ordered reports whether the merged lines keep the order of those of them a side has, but for
// the lines that moves names.
func (m *merging) ordered(side []line, moves func(key string) bool) bool {
	next := 0
	for _, l := range side {
		if _, ok := m.placed[l.key]; !ok || moves(l.key) {
			continue
		}
		for next < len(m.merged) && m.merged[next].key != l.key {
			next++
		}
		if next == len(m.merged) {
			return false
		}
	}
	return true
}

// replacedByBoth refuses a place where both sides dropped a line of base and each wrote its own
// in its stead, as two recordings do to a date or a digest: keeping both lines is no version of the file.
func replacedByBoth(base, ours, theirs []line, inOurs, inTheirs map[string]line) error {
	common := func(key string) bool {
		_, o := inOurs[key]
		_, t := inTheirs[key]
		return o && t
	}
	dropped := make(map[string]string)
	anchor := ""
	for _, l := range base {
		_, o := inOurs[l.key]
		_, t := inTheirs[l.key]
		switch {
		case o && t:
			anchor = l.key
		case !o && !t:
			dropped[anchor] = l.text()
		}
	}
	written := func(side []line) map[string][]string {
		out := make(map[string][]string)
		anchor := ""
		for _, l := range side {
			if common(l.key) {
				anchor = l.key
				continue
			}
			if _, both := dropped[anchor]; both {
				out[anchor] = append(out[anchor], l.key)
			}
		}
		return out
	}
	theirsWrote := written(theirs)
	for anchor, mine := range written(ours) {
		if yours := theirsWrote[anchor]; len(yours) > 0 && strings.Join(mine, "\n") != strings.Join(yours, "\n") {
			return &Conflict{Reason: fmt.Sprintf("both sides replaced %q, each with its own text", dropped[anchor])}
		}
	}
	return nil
}

// placedObjects is the objects of one list that only their place tells apart, those without a
// name or of one name, or those a number names, as a side has them: their keys, and their lines
// as written, of the numbered ones by object.
type placedObjects struct {
	keys  map[string]bool
	lines []string
	of    map[string][]string
}

// renumberable reports whether side may hold an object of was under another number: it lost one
// of was's numbers, or has an object was lacks that reads as one of was's with the digits left out.
func renumberable(was, side *placedObjects) bool {
	reads := func(lines []string) string {
		var text strings.Builder
		for _, l := range lines {
			_, content, _ := strings.Cut(l, "\x00")
			text.WriteString(strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return -1
				}
				return r
			}, content))
			text.WriteByte('\n')
		}
		return text.String()
	}
	known := make(map[string]bool)
	for object, lines := range was.of {
		if !side.keys[object] {
			return true
		}
		known[reads(lines)] = true
	}
	for object, lines := range side.of {
		if !was.keys[object] && known[reads(lines)] {
			return true
		}
	}
	return false
}

// changedAmongPlacedObjects refuses a change one side made within objects of a list that only
// their place or a number tells apart, where the other side has more, fewer or other such objects
// there: the change would be written into whichever object then has that place or number.
func changedAmongPlacedObjects(base, ours, theirs []line) error {
	inBase, placedInBase := placedGroups(base)
	inOurs, placedInOurs := placedGroups(ours)
	inTheirs, placedInTheirs := placedGroups(theirs)
	if err := changedAmongNumbered(base, inBase, inOurs, inTheirs); err != nil {
		return err
	}
	for _, placed := range []map[string]bool{placedInBase, placedInOurs, placedInTheirs} {
		for group := range placed {
			was, mine, yours := inBase[group], inOurs[group], inTheirs[group]
			if was == nil || mine == nil || yours == nil || slices.Equal(mine.lines, yours.lines) {
				continue // objects a side added or removed altogether are merged as lines are
			}
			weChanged, theyChanged := !slices.Equal(mine.lines, was.lines), !slices.Equal(yours.lines, was.lines)
			if weChanged && !maps.Equal(yours.keys, was.keys) || theyChanged && !maps.Equal(mine.keys, was.keys) {
				return &Conflict{Reason: fmt.Sprintf(
					"one side changed an object of a list under %q that only its place tells from the others, and the other side has other objects there",
					strings.TrimSpace(index(base)[parentKey(group)].text()),
				)}
			}
		}
	}
	return nil
}

// parentKey is the key of the line that encloses the line of key.
func parentKey(key string) string { return key[:max(strings.LastIndex(key, "\x01"), 0)] }

// placedGroups finds the objects of side's lists that only their place or a number tells apart,
// by the key of their group, and names the groups that only a place tells apart.
func placedGroups(side []line) (map[string]*placedObjects, map[string]bool) {
	byKey := index(side)
	found, placed := make(map[string]*placedObjects), make(map[string]bool)
	for _, l := range side {
		for object := l.key; object != ""; object = parentKey(object) {
			if strings.TrimSpace(byKey[object].text()) != "{" || !strings.HasSuffix(byKey[parentKey(object)].text(), "[") {
				continue
			}
			group := unnumbered(object)
			if found[group] == nil {
				found[group] = &placedObjects{keys: make(map[string]bool)}
			}
			found[group].keys[object] = true
			found[group].lines = append(found[group].lines, l.key+"\x00"+l.text())
			if object != group || !strings.Contains(group[len(parentKey(group)):], "\x03") {
				placed[group] = true
			}
			if numbered(object) {
				list := parentKey(object) + "\x01\x03"
				if found[list] == nil {
					found[list] = &placedObjects{keys: make(map[string]bool), of: make(map[string][]string)}
				}
				found[list].keys[object] = true
				found[list].of[object] = append(found[list].of[object], l.key+"\x00"+l.text())
			}
		}
	}
	return found, placed
}

// changedAmongNumbered refuses a change one side made within an object of a list that a number
// tells from the others, where the other side has other objects there.
func changedAmongNumbered(base []line, inBase, inOurs, inTheirs map[string]*placedObjects) error {
	for _, list := range slices.Sorted(maps.Keys(inBase)) {
		was, mine, yours := inBase[list], inOurs[list], inTheirs[list]
		if was.of == nil || mine == nil || yours == nil || maps.EqualFunc(mine.of, yours.of, slices.Equal[[]string]) {
			continue
		}
		// Sides that added the same objects and kept base's tell base's apart as base does, unless
		// an added one reads as one of base's does and so may be that one under another number.
		if maps.Equal(mine.keys, yours.keys) && !renumberable(was, mine) && !renumberable(was, yours) {
			continue
		}
		changed := func(side *placedObjects) bool {
			for object, lines := range was.of {
				if side.keys[object] && !slices.Equal(side.of[object], lines) {
					return true
				}
			}
			return false
		}
		if changed(mine) && !maps.Equal(yours.keys, was.keys) || changed(yours) && !maps.Equal(mine.keys, was.keys) {
			return &Conflict{Reason: fmt.Sprintf(
				"one side changed an object of a list under %q that a number tells from the others, and the other side has other objects there",
				strings.TrimSpace(index(base)[parentKey(list)].text()),
			)}
		}
	}
	return nil
}

// mergeCounts merges one line's cells and reports whether a count took the sum of two movements;
// a digest that did is the digest of both sides' records, as it is made to be.
func mergeCounts(base, ours, theirs []cell) ([]cell, bool) {
	merged, summed := make([]cell, len(ours)), false
	for i := range ours {
		switch {
		case ours[i].equal(base[i]):
			merged[i] = theirs[i]
		case theirs[i].equal(base[i]), ours[i].equal(theirs[i]):
			merged[i] = ours[i]
		default:
			merged[i] = moved(base[i], ours[i], theirs[i])
			summed = summed || merged[i].sum == nil
		}
	}
	return merged, summed
}

func equal(a, b []cell) bool { return slices.EqualFunc(a, b, cell.equal) }

func index(lines []line) map[string]line {
	byKey := make(map[string]line, len(lines))
	for _, l := range lines {
		byKey[l.key] = l
	}
	return byKey
}

// text spells the line with its counts in place.
func (l line) text() string {
	var b strings.Builder
	for i, part := range l.parts {
		b.WriteString(part)
		if i < len(l.counts) {
			b.WriteString(l.counts[i].String())
		}
	}
	return b.String()
}

// parse splits content into lines keyed by their template under their less indented ancestors;
// the n-th line of one key under one parent is a distinct line, as the elements of a list are.
func parse(content []byte) ([]line, error) {
	text := strings.TrimSuffix(string(content), "\n")
	if strings.Contains(text, "\r") {
		return nil, &Conflict{Reason: "the file has carriage returns, which no recorder writes"}
	}
	type ancestor struct {
		indent int
		key    string
		raw    string
	}
	var stack []ancestor
	seen := make(map[string]int)
	var lines []line
	raws := strings.Split(text, "\n")
	for n, raw := range raws {
		l := split(raw)
		template := strings.Join(l.parts, "\x00")
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if strings.TrimSpace(raw) != "" {
			for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
				stack = stack[:len(stack)-1]
			}
		}
		parent := ""
		if len(stack) > 0 {
			parent = stack[len(stack)-1].key
		}
		key := parent + "\x01" + template
		if len(stack) > 0 && strings.HasSuffix(stack[len(stack)-1].raw, "[") && n+1 < len(raws) {
			key += named(raw, raws[n+1:])
		}
		seen[key]++
		if n := seen[key]; n > 1 {
			key += "\x02" + strconv.Itoa(n)
		}
		l.key = key
		lines = append(lines, l)
		if strings.TrimSpace(raw) != "" && !closes(raw) {
			stack = append(stack, ancestor{indent: indent, key: key, raw: raw})
		}
	}
	return lines, nil
}

// named is what tells the object a list element opens from the others of its list: its first
// member and its members that are a text, as a file's path or a diagnostic's line, severity and
// category are. One whose first is a list or an object is told by its place.
func named(opener string, rest []string) string {
	indent := func(raw string) int { return len(raw) - len(strings.TrimLeft(raw, " \t")) }
	first := strings.TrimSpace(rest[0])
	if strings.TrimSpace(opener) != "{" || closes(rest[0]) || strings.HasSuffix(first, "[") || strings.HasSuffix(first, "{") {
		return ""
	}
	name := "\x03" + strings.TrimSuffix(first, ",")
	for _, raw := range rest[1:] {
		if indent(raw) <= indent(opener) {
			break
		}
		member := strings.TrimSuffix(strings.TrimSpace(raw), ",")
		if indent(raw) == indent(rest[0]) && strings.HasSuffix(member, "\"") && strings.Contains(member, "\": \"") {
			// A sum is a cell of the object, not its name: the sides move it and the object stays.
			name += "\x03" + withoutSums(member)
		}
	}
	return name
}

// numbered reports an object of a list whose first member is a number, as a diagnostic's line is:
// a place in what was measured, which another measurement gives to another object.
func numbered(key string) bool {
	_, name, ok := strings.Cut(key[max(strings.LastIndex(key, "\x01"), 0):], "\x03")
	if !ok {
		return false
	}
	first, _, _ := strings.Cut(name, "\x03")
	first, _, _ = strings.Cut(first, "\x02")
	_, err := strconv.Atoi(first[strings.LastIndex(first, " ")+1:])
	return err == nil
}

// closes reports a line that only closes a JSON object or list, which heads nothing.
func closes(raw string) bool {
	switch strings.TrimSpace(raw) {
	case "}", "},", "]", "],":
		return true
	}
	return false
}

// sumAt reads the sum that follows a SumScheme at i, which ends where its digits do.
func sumAt(raw string, i int) ([]byte, bool) {
	from := i + len(SumScheme)
	if !strings.HasPrefix(raw[i:], SumScheme) || len(raw) < from+sumDigits {
		return nil, false
	}
	digits := raw[from : from+sumDigits]
	sum, err := hex.DecodeString(digits)
	if err != nil || digits != strings.ToLower(digits) {
		return nil, false
	}
	if end := from + sumDigits; end < len(raw) && strings.ContainsRune("0123456789abcdefABCDEF", rune(raw[end])) {
		return nil, false
	}
	return sum, true
}

// withoutSums is the text with every sum taken out of it, its scheme left standing.
func withoutSums(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if _, ok := sumAt(text, i); ok {
			b.WriteString(SumScheme)
			i += len(SumScheme) + sumDigits - 1
			continue
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

// split separates a line's cells from its text: a count is a run of digits between the line's
// start or a blank and its end, a blank or a comma, so a digit inside a name or a digest is text.
func split(raw string) line {
	var l line
	start := 0
	for i := 0; i < len(raw); {
		if sum, ok := sumAt(raw, i); ok {
			i += len(SumScheme)
			l.parts = append(l.parts, raw[start:i])
			l.counts = append(l.counts, cell{sum: sum})
			i += sumDigits
			start = i
			continue
		}
		if raw[i] < '0' || raw[i] > '9' {
			i++
			continue
		}
		end := i
		for end < len(raw) && raw[end] >= '0' && raw[end] <= '9' {
			end++
		}
		before := i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t'
		after := end == len(raw) || raw[end] == ' ' || raw[end] == '\t' || raw[end] == ','
		if count, err := strconv.Atoi(raw[i:end]); before && after && err == nil && (end-i == 1 || raw[i] != '0') {
			l.parts = append(l.parts, raw[start:i])
			l.counts = append(l.counts, cell{count: count})
			start = end
		}
		i = end
	}
	l.parts = append(l.parts, raw[start:])
	return l
}
