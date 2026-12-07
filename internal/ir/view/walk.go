package view

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// What a tree or interconnection rendering walks below each exposed element is
// bounded three ways, all applied by the one walk: the view's filter conditions
// prune the members they reject (and their subtrees), the view's depth — or the
// caller's, which overrides it — cuts the walk so many levels below each root,
// and a collapsed Layout folds an element's children away.

// SetPictureGuard confines the picture files the renderings that follow read, and an import
// of one reads, to those guard accepts; nil confines none.
func (r *Renderer) SetPictureGuard(guard func(path string) error) {
	r.pictureGuard = guard
}

// SetDepth overrides the depth every view states for the renders that follow:
// each exposed element is drawn with depth levels of nested elements below it.
// 0 restores the model's say.
func (r *Renderer) SetDepth(depth int) {
	if depth < 0 {
		depth = 0
	}
	r.depth = depth
}

// walkBound is how many levels below an exposed root a walk of view draws: the
// caller's depth, else the view's, each capped by the cycle guard treeDepth.
func (r *Renderer) walkBound(view *symbols.Symbol) int {
	bound := r.treeDepth()
	if depth := r.statedDepth(view); depth > 0 && depth < bound {
		return depth
	}
	return bound
}

// statedDepth is the depth the caller or the view states, 0 for neither.
func (r *Renderer) statedDepth(view *symbols.Symbol) int {
	if r.depth > 0 {
		return r.depth
	}
	if view == nil {
		return 0
	}
	return r.model.ViewDepth(view)
}

// walkMembers is containedMembers less the members view's filter conditions
// reject: the conditions that admit what a view exposes prune its walk too, so
// the roots and what is drawn beneath them cannot disagree. A view stating no
// condition walks every member.
func (r *Renderer) walkMembers(view, sym *symbols.Symbol) []*symbols.Symbol {
	members := r.effectiveMembers(sym)
	filters := r.walkFilters(view)
	if filters.none() {
		return members
	}
	kept := members[:0:0]
	for _, member := range members {
		if r.admits(filters, member) {
			kept = append(kept, member)
		}
	}
	return kept
}

// walkFilter is a view's filter conditions: a drawn member satisfies every body filter and,
// where an expose states a clause, is exposed or, reached by no expose, passes one such clause.
type walkFilter struct {
	every    []symbols.ElementFilter
	clauses  []symbols.ElementFilter
	exposed  map[*symbols.Symbol]bool
	rejected map[*symbols.Symbol]bool
}

// none reports a view stating no condition, whose walk draws every member.
func (f walkFilter) none() bool { return len(f.every) == 0 && f.exposed == nil }

// walkFilters is the filter conditions governing view's walk, read once per view.
func (r *Renderer) walkFilters(view *symbols.Symbol) walkFilter {
	if view == nil {
		return walkFilter{}
	}
	if filters, ok := r.filters[view]; ok {
		return filters
	}
	every, clauses := r.model.ViewExposureFilters(view)
	filters := walkFilter{every: every, clauses: clauses}
	if len(clauses) != 0 {
		filters.exposed = map[*symbols.Symbol]bool{}
		members, _ := r.model.ExposedMembers(view)
		for _, member := range members {
			filters.exposed[member] = true
		}
		filters.rejected = map[*symbols.Symbol]bool{}
		reaches, _ := r.model.ExposeReaches(view)
		for _, reach := range reaches {
			r.reachBelow(reach, filters)
		}
		for _, reach := range reaches {
			for _, member := range reach.Members {
				if !filters.exposed[member] {
					filters.rejected[member] = true
				}
			}
		}
		for member := range filters.exposed {
			delete(filters.rejected, member)
		}
	}
	if r.filters == nil {
		r.filters = map[*symbols.Symbol]walkFilter{}
	}
	r.filters[view] = filters
	return filters
}

// reachBelow judges by an expose's clause what name resolution leaves out of its reach: the members a `::*` or `::**`
// inherits and, under a filtered expose not recursive, every member below its reach, each with its body's annotations.
func (r *Renderer) reachBelow(reach semantics.ExposeReach, filters walkFilter) {
	below := !reach.Recursive && !reach.Clause.IsZero()
	seen := map[*symbols.Symbol]bool{}
	var judge func(owner *symbols.Symbol, owned bool)
	judge = func(owner *symbols.Symbol, owned bool) {
		if seen[owner] {
			return
		}
		seen[owner] = true
		members := r.effectiveMembers(owner)
		if owned {
			members = append(members, r.annotatingMembers(owner)...)
		}
		for _, member := range members {
			if !owned && member.Owner() == owner {
				continue
			}
			if reach.Clause.IsZero() || r.model.SatisfiesElementFilter(reach.Clause, member) {
				filters.exposed[member] = true
			} else {
				filters.rejected[member] = true
			}
			if reach.Recursive || below {
				judge(member, true)
			}
		}
	}
	if reach.Namespace != nil {
		judge(reach.Namespace, false)
	}
	if reach.Recursive || below {
		for _, member := range reach.Members {
			judge(member, below)
		}
	}
}

// admits reports whether the view's filters admit sym: one included or exposed, or one no
// expose reaches that passes an expose's clause; one an expose reached and rejected stays out.
func (r *Renderer) admits(filters walkFilter, sym *symbols.Symbol) bool {
	return slices.Contains(r.included, sym) || r.passes(filters, sym)
}

// passes is admits for an element the caller did not include.
func (r *Renderer) passes(filters walkFilter, sym *symbols.Symbol) bool {
	for _, filter := range filters.every {
		if !r.model.SatisfiesElementFilter(filter, sym) {
			return false
		}
	}
	if filters.exposed == nil || filters.exposed[sym] {
		return true
	}
	if filters.rejected[sym] {
		return false
	}
	for _, clause := range filters.clauses {
		if r.model.SatisfiesElementFilter(clause, sym) {
			return true
		}
	}
	return false
}

// collapsedIn reports whether a Layout in view folds sym's children away — what
// collapsed reads off the drawn node, for a walk that draws nothing.
func (r *Renderer) collapsedIn(view, sym *symbols.Symbol) bool {
	site, ok := r.model.LayoutOf(view, sym)
	return ok && site.Layout != nil && site.Layout.Collapsed
}

// collapsed reports whether the Layout drawn for node folds its children away.
func collapsed(node *Node) bool {
	return node != nil && node.Geometry != nil && node.Geometry.Collapsed
}

// cutNote is the detail a node at the depth bound carries when members lie below it.
func cutNote(bound int) string {
	return fmt.Sprintf("nested deeper than %d %s; not shown", bound, plural(bound, "level", "levels"))
}

// noteDepthCuts reports, once, how many elements a stated depth kept the walk
// from drawing; the cycle guard alone reports nothing, as before.
func (r *Renderer) noteDepthCuts(view *symbols.Symbol, out *Rendering) {
	if out.depthCut == 0 || r.statedDepth(view) == 0 {
		return
	}
	bound := r.walkBound(view)
	out.Notices = append(out.Notices, fmt.Sprintf("%d %s nested deeper than %d %s not shown",
		out.depthCut, plural(out.depthCut, "element", "elements"), bound, plural(bound, "level", "levels")))
}

// DepthError is a depth option naming no non-negative integer.
type DepthError struct {
	Value string
}

func (e *DepthError) Error() string {
	return fmt.Sprintf("depth %q is no non-negative integer; a depth is how many levels of nested elements to draw below each exposed element, 0 for every level", e.Value)
}

// ParseDepth reads a depth option: a non-negative integer, 0 for every level.
func ParseDepth(value string) (int, error) {
	depth, err := strconv.Atoi(value)
	if err != nil || depth < 0 {
		return 0, &DepthError{Value: value}
	}
	return depth, nil
}

// foldCollapsed folds the collapsed behaviour nodes registered in out.folds once every edge is
// drawn: what they nest is not drawn, and an edge or Note at a node no longer drawn goes with it.
func foldCollapsed(out *Rendering) {
	pruned := map[string]bool{}
	var prune func(*Node)
	prune = func(node *Node) {
		pruned[node.ID] = true
		for _, child := range node.Children {
			prune(child)
		}
	}
	var walk func(*Node)
	walk = func(node *Node) {
		if collapsed(node) {
			for _, child := range node.Children {
				prune(child)
			}
			node.Children = nil
			return
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range out.folds {
		walk(root)
	}
	out.folds = nil
	if len(pruned) == 0 {
		return
	}
	edges := out.Edges[:0]
	for _, edge := range out.Edges {
		if !pruned[edge.From] && !pruned[edge.To] {
			edges = append(edges, edge)
		}
	}
	out.Edges = edges
	notes := out.Notes[:0]
	for _, note := range out.Notes {
		if !pruned[note.Anchor] && !pruned[note.EdgeFrom] && !pruned[note.EdgeTo] {
			notes = append(notes, note)
		}
	}
	out.Notes = notes
}
