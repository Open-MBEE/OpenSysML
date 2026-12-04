package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

// A transition lists the members it owns by the ids the element form gives them, as the gRPC
// service does: the link parameter, the trigger with its payload, the succession and the link.
func TestGetSymbolTransitionListsItsOwnedMembers(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	content := `package P {
	attribute def Sig;
	state def M { state s1; state s2; transition t first s1 accept s : Sig then s2; }
}`
	params, _ := json.Marshal(&JParseSourcesRequest{Documents: []*JSourceDocument{{Content: &content}}})
	body, err := c.Call(ctx, "ParseSources", params)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.ModelHash == "" {
		t.Fatalf("ParseSources answered %s (%v)", body, err)
	}
	body, err = c.Call(ctx, "GetSymbol", []byte(fmt.Sprintf(`{"modelHash":%q,"symbolId":"P::M::t"}`, parsed.ModelHash)))
	if err != nil {
		t.Fatalf("GetSymbol: %v", err)
	}
	var response JSymbolResponse
	if err := json.Unmarshal(body, &response); err != nil || response.Symbol == nil {
		t.Fatalf("GetSymbol answered %s (%v)", body, err)
	}
	want := []string{"P__M__t_linkparam", "P__M__t_triggerparam", "P__M__t___40trigger", "P__M__t_succession", "P__M__t_transitionlink"}
	if !slices.Equal(response.Symbol.ChildIds, want) {
		t.Errorf("children of P::M::t = %v, want %v", response.Symbol.ChildIds, want)
	}
}

// A model one document of which has a syntax error converts to no element form, so a connector of
// a clean document keeps its unnamed ends under the composed ids, and each id finds its end.
func TestGetSymbolConnectorEndsOfAModelWithASyntaxError(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	clean := `package P { part a; part b; connection c connect a to b; }`
	broken := `package Q { part def {{{`
	params, _ := json.Marshal(&JParseSourcesRequest{Documents: []*JSourceDocument{
		{Name: "clean.sysml", Content: &clean}, {Name: "broken.sysml", Content: &broken},
	}})
	body, err := c.Call(ctx, "ParseSources", params)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.ModelHash == "" {
		t.Fatalf("ParseSources answered %s (%v)", body, err)
	}
	symbol := func(id string) *JSymbolInfo {
		t.Helper()
		body, err := c.Call(ctx, "GetSymbol", []byte(fmt.Sprintf(`{"modelHash":%q,"symbolId":%q}`, parsed.ModelHash, id)))
		if err != nil {
			t.Fatalf("GetSymbol %s: %v", id, err)
		}
		var response JSymbolResponse
		if err := json.Unmarshal(body, &response); err != nil || response.Symbol == nil {
			t.Fatalf("GetSymbol %s answered %s (%v)", id, body, err)
		}
		return response.Symbol
	}
	want := []string{"P__c_pend0", "P__c_pend1"}
	if got := symbol("P::c").ChildIds; !slices.Equal(got, want) {
		t.Fatalf("children of P::c = %v, want %v", got, want)
	}
	for _, id := range want {
		if kind := symbol(id).Kind; kind != "connectorEnd" {
			t.Errorf("%s is a %v, want a connectorEnd", id, kind)
		}
	}
}
