package sysmlapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// endlessServer answers every request with one full page of fresh elements.
func endlessServer(t *testing.T) *httptest.Server {
	t.Helper()
	served := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
		page := make([]map[string]any, size)
		for i := range page {
			served++
			page[i] = map[string]any{"@id": fmt.Sprintf("e%d", served), "@type": "Package"}
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(server.Close)
	return server
}

// A server that never reaches a last page is refused at the page bound, with
// what was read beside the error, rather than answered as a whole listing.
func TestElementsRefusesAListingPastThePageBound(t *testing.T) {
	server := endlessServer(t)
	listing, err := New(Config{BaseURL: server.URL}).Elements(context.Background(), "p", "c", 1)
	var incomplete *IncompleteListingError
	if !errors.As(err, &incomplete) {
		t.Fatalf("err = %v with %d elements, want an IncompleteListingError", err, len(listing.Elements))
	}
	if listing.Responses != maxPages || incomplete.Read != maxPages || len(listing.Elements) != maxPages {
		t.Errorf("%d responses, %d elements, error counts %d; want %d of each", listing.Responses, len(listing.Elements), incomplete.Read, maxPages)
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("past %d pages", maxPages)) {
		t.Errorf("the error does not name the bound: %v", err)
	}
}

// A listing that ends exactly on the last allowed page is whole.
func TestElementsReadsAListingEndingOnTheLastAllowedPage(t *testing.T) {
	served := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		served++
		page := []map[string]any{}
		if served < maxPages {
			page = append(page, map[string]any{"@id": fmt.Sprintf("e%d", served), "@type": "Package"})
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer server.Close()
	listing, err := New(Config{BaseURL: server.URL}).Elements(context.Background(), "p", "c", 1)
	if err != nil {
		t.Fatal(err)
	}
	if listing.Responses != maxPages || len(listing.Elements) != maxPages-1 {
		t.Errorf("%d elements in %d responses, want %d in %d", len(listing.Elements), listing.Responses, maxPages-1, maxPages)
	}
}

// A full page whose last element has no id, on a server linking no next page,
// leaves nothing to name the page after it: the listing is refused, not cut short.
func TestElementsRefusesAFullPageWithoutACursor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{"@id": "e1", "@type": "Package"}, {"@type": "Package"}})
	}))
	defer server.Close()
	listing, err := New(Config{BaseURL: server.URL}).Elements(context.Background(), "p", "c", 2)
	var incomplete *IncompleteListingError
	if !errors.As(err, &incomplete) {
		t.Fatalf("err = %v with %d elements, want an IncompleteListingError", err, len(listing.Elements))
	}
	if incomplete.Read != 2 || !strings.Contains(err.Error(), "without an id") {
		t.Errorf("error = %v, want 2 elements read and the missing id named", err)
	}
}

// A short page ending on an element without an id is the last page as before.
func TestElementsReadsAShortLastPageWithoutACursor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{"@type": "Package"}})
	}))
	defer server.Close()
	listing, err := New(Config{BaseURL: server.URL}).Elements(context.Background(), "p", "c", 2)
	if err != nil || len(listing.Elements) != 1 {
		t.Fatalf("%d elements, err = %v; want the one element", len(listing.Elements), err)
	}
}

// The repository graph is never built from a listing cut short.
func TestGraphAtRefusesAnIncompleteListing(t *testing.T) {
	server := endlessServer(t)
	repository := New(Config{BaseURL: server.URL}).Repository("p", "main")
	graph, err := repository.GraphAt(context.Background(), "c")
	var incomplete *IncompleteListingError
	if !errors.As(err, &incomplete) || graph != nil {
		t.Fatalf("graph = %v, err = %v; want no graph and an IncompleteListingError", graph, err)
	}
}
