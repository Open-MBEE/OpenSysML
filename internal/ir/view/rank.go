package view

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// rankKey is what one node is ranked by: the index of the view's Rank
// annotation whose attribute the element binds, then the value bound.
type rankKey struct {
	rank  int
	value float64
}

func (k rankKey) compare(other rankKey) int {
	if k.rank != other.rank {
		return k.rank - other.rank
	}
	switch {
	case k.value < other.value:
		return -1
	case k.value > other.value:
		return 1
	}
	return 0
}

// statingViews is view and then the views it specializes or is typed by, nearest
// first: what view states itself applies before what a definition states for it.
func (r *Renderer) statingViews(view *symbols.Symbol) []*symbols.Symbol {
	if view == nil {
		return nil
	}
	out := []*symbols.Symbol{view}
	for _, super := range r.model.AllSupertypes(view) {
		if semantics.IsView(super) {
			out = append(out, super)
		}
	}
	return out
}

// directionOf is the direction an Arrangement annotation states for view: its
// own, else that of the nearest view it specializes or is typed by that states
// one. It is empty where none does and for a rendering outside any view.
func (r *Renderer) directionOf(view *symbols.Symbol, out *Rendering) Direction {
	for _, stating := range r.statingViews(view) {
		site, ok := r.model.ArrangementOf(stating)
		if !ok {
			continue
		}
		r.noteLayoutProblems(site, stating, out)
		if site.Arrangement == nil || site.Arrangement.Direction == "" {
			continue
		}
		direction, ok := ParseDirection(site.Arrangement.Direction)
		if !ok {
			out.Notices = append(out.Notices, fmt.Sprintf("Arrangement annotation of %s %s is not applied: %s is no direction a view is drawn in",
				declKind(stating), r.notationName(stating), site.Arrangement.Direction))
		}
		return direction
	}
	return ""
}

// rankSitesOf is the Rank annotations that rank view's elements and the view
// stating them: view's own, else those of the nearest view it specializes or is
// typed by that states any.
func (r *Renderer) rankSitesOf(view *symbols.Symbol) ([]*semantics.LayoutSite, *symbols.Symbol) {
	for _, stating := range r.statingViews(view) {
		if sites := r.model.RanksOf(stating); len(sites) > 0 {
			return sites, stating
		}
	}
	return nil, nil
}

// ranksOf is the attributes the Rank annotations for view rank its elements by,
// in the order stated; one that does not read is reported and ranks nothing.
func (r *Renderer) ranksOf(view *symbols.Symbol, out *Rendering) []*semantics.Rank {
	var ranks []*semantics.Rank
	sites, stating := r.rankSitesOf(view)
	for _, site := range sites {
		r.noteLayoutProblems(site, stating, out)
		if site.Rank != nil {
			ranks = append(ranks, site.Rank)
		}
	}
	return ranks
}

// noteUnrankedKind reports the Rank annotations for a view whose rendering
// orders no siblings by them: only the interconnection walk does.
func (r *Renderer) noteUnrankedKind(view *symbols.Symbol, kind Kind, out *Rendering) {
	sites, stating := r.rankSitesOf(view)
	if kind == KindInterconnection || kind == KindMixed || len(sites) == 0 {
		return
	}
	out.Notices = append(out.Notices, fmt.Sprintf("Rank annotation of %s %s is not applied: a %s rendering ranks no elements",
		declKind(stating), r.notationName(stating), kind))
}

// rank records the first of the view's Rank annotations whose attribute sym's
// annotations bind a number to; a value that is no number is reported and ranks nothing.
func (w *featureWalk) rank(node *Node, sym *symbols.Symbol) {
	for i, rank := range w.ranks {
		value := w.r.model.RankValueOf(sym, rank)
		if value.Problem != "" {
			notice := fmt.Sprintf("Rank annotation of %s %s does not rank %s %s: %s",
				declKind(w.view), w.r.notationName(w.view), declKind(sym), w.r.notationName(sym), value.Problem)
			if !slices.Contains(w.out.Notices, notice) {
				w.out.Notices = append(w.out.Notices, notice)
			}
			continue
		}
		if value.Ranked {
			w.ranked[node] = rankKey{rank: i, value: value.Value}
			return
		}
	}
}

// rankSiblings orders siblings by rank, ascending and stably, the unranked last,
// and numbers the ranked ones: siblings ranked alike share a number.
func (w *featureWalk) rankSiblings(siblings []*Node) {
	if len(w.ranked) == 0 {
		return
	}
	slices.SortStableFunc(siblings, func(a, b *Node) int {
		ka, aRanked := w.ranked[a]
		kb, bRanked := w.ranked[b]
		switch {
		case aRanked && bRanked:
			return ka.compare(kb)
		case aRanked:
			return -1
		case bRanked:
			return 1
		}
		return 0
	})
	number := 0
	for i, node := range siblings {
		key, ranked := w.ranked[node]
		if !ranked {
			break
		}
		if i == 0 || key.compare(w.ranked[siblings[i-1]]) != 0 {
			number++
		}
		node.Rank = number
	}
}

// rankLink is one unseen link of a drawing: To is drawn after From in the
// direction the drawing flows.
type rankLink struct {
	From, To string
}

// rerank puts siblings regrouped after they were ranked back in rank order,
// the unranked last, and numbers them anew, under every node.
func rerank(siblings []*Node) {
	slices.SortStableFunc(siblings, func(a, b *Node) int {
		switch {
		case a.Rank == b.Rank:
			return 0
		case a.Rank == 0:
			return 1
		case b.Rank == 0:
			return -1
		}
		return a.Rank - b.Rank
	})
	number, last := 0, 0
	for _, node := range siblings {
		if node.Rank != 0 {
			if node.Rank != last {
				last = node.Rank
				number++
			}
			node.Rank = number
		}
		rerank(node.Children)
	}
}

// rankLinks are the unseen links keeping ranked siblings in order in a layered
// drawing: each node of a rank to each of the next, the last rank to the unranked.
func (r *Rendering) rankLinks() []rankLink {
	var links []rankLink
	var walk func(siblings []*Node)
	walk = func(siblings []*Node) {
		last := 0
		for _, node := range siblings {
			last = max(last, node.Rank)
		}
		for i, from := range siblings {
			if from.Rank == 0 {
				continue
			}
			for _, to := range siblings[i+1:] {
				if to.Rank == from.Rank+1 || to.Rank == 0 && from.Rank == last {
					links = append(links, rankLink{From: from.ID, To: to.ID})
				}
			}
		}
		for _, node := range siblings {
			walk(node.Children)
		}
	}
	walk(r.Roots)
	return links
}

// rankLinkCount is how many links rankLinks makes, counted without making them.
func (r *Rendering) rankLinkCount() int {
	count := 0
	var walk func(siblings []*Node)
	walk = func(siblings []*Node) {
		last := 0
		for _, node := range siblings {
			last = max(last, node.Rank)
		}
		// after is how many of the siblings still ahead have each rank.
		after := map[int]int{}
		for _, node := range siblings {
			after[node.Rank]++
		}
		for _, from := range siblings {
			after[from.Rank]--
			if from.Rank == 0 {
				continue
			}
			count += after[from.Rank+1]
			if from.Rank == last {
				count += after[0]
			}
		}
		for _, node := range siblings {
			walk(node.Children)
		}
	}
	walk(r.Roots)
	return count
}

// rankOrder tells which edges run against the rank order of a rendering.
type rankOrder struct {
	tree nodeTree
}

// rankOrder indexes the rendering's nodes for against.
func (r *Rendering) rankOrder() rankOrder {
	return rankOrder{tree: r.nodeTree()}
}

// against tells whether an edge from one node to another runs from a later rank to
// an earlier one, among the siblings the two ends sit in or under; a layered layout
// drawing such an edge down its ranks would draw the later rank first.
func (o rankOrder) against(from, to string) bool {
	above := map[string]string{}
	for id, below := from, ""; id != "" || below != ""; id, below = o.tree.parents[id], id {
		above[id] = below
		if id == "" {
			break
		}
	}
	for id, below := to, ""; ; id, below = o.tree.parents[id], id {
		if other, shared := above[id]; shared {
			a, b := o.tree.nodes[other], o.tree.nodes[below]
			if a == nil || b == nil || a == b || a.Rank == b.Rank {
				return false
			}
			return a.Rank == 0 || b.Rank != 0 && a.Rank > b.Rank
		}
		if id == "" {
			return false
		}
	}
}

// flow is the direction the rendering is written in: the one asked for, else
// the one its view states.
func (r *Rendering) flow(asked Direction) Direction {
	if asked != "" {
		return asked
	}
	return r.Direction
}
