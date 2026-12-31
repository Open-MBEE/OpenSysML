//go:build review_repro

package translate_repro_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/sysmlapi"
)

// Client.Elements pages until maxPages and then returns the partial listing
// with a nil error. Repository.GraphAt consumes the listing without checking
// for a truncation signal, silently returning an incomplete repository graph.
func TestElementsSilentTruncation(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		// Always a full page of one new element; no Link header -> client pages by cursor.
		fmt.Fprintf(w, `[{"@id":"e%d","@type":"Package"}]`, requests)
	}))
	defer srv.Close()
	c := sysmlapi.New(sysmlapi.Config{BaseURL: srv.URL})
	listing, err := c.Elements(context.Background(), "p", "c", 1)
	if err == nil {
		t.Logf("Elements returned %d elements after %d requests with nil error (IgnoredPaging=%v)",
			len(listing.Elements), listing.Responses, listing.IgnoredPaging)
		t.Fatalf("paging past maxPages returned a partial listing with nil error: %d elements after %d requests",
			len(listing.Elements), listing.Responses)
	}
}

var _ = http.MethodGet
