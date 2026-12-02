package reference

import (
	"context"
	"fmt"
)

// Catalog answers which releases can be looked up and yields each one's content.
type Catalog struct {
	bundled *Set
}

// NewCatalog is the catalog of this build: the bundled release.
func NewCatalog() *Catalog {
	return &Catalog{bundled: Bundled()}
}

// UnavailableReleaseError reports a release the catalog cannot answer about.
type UnavailableReleaseError struct {
	Release string
	Bundled string
}

func (e *UnavailableReleaseError) Error() string {
	return fmt.Sprintf("release %s is not available: this build carries release %s", e.Release, e.Bundled)
}

// Bundled is the release this build carries.
func (c *Catalog) Bundled() Release { return c.bundled.Release() }

// Set yields the content of the release with the given ID; the empty ID is
// the bundled release.
func (c *Catalog) Set(_ context.Context, id string) (*Set, error) {
	if id == "" || id == c.bundled.release.ID {
		return c.bundled, nil
	}
	return nil, &UnavailableReleaseError{Release: id, Bundled: c.bundled.release.ID}
}
