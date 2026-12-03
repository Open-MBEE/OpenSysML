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
