package reference

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/envvar"
)

// maxLoaded bounds the fetched releases a catalog holds in memory at once.
const maxLoaded = 4

// Catalog answers which releases can be looked up and yields each one's content.
type Catalog struct {
	bundled *Set
	remote  *Remote

	mu     sync.Mutex
	loaded map[string]*Set
	order  []string
}

// NewCatalog is the catalog of this build: the bundled release, and with a
// remote any other release the remote can fetch.
func NewCatalog(remote *Remote) *Catalog {
	return &Catalog{bundled: Bundled(), remote: remote, loaded: map[string]*Set{}}
}

// CatalogFromEnvironment is the catalog the environment asks for: the bundled
// release alone, or with RemoteEnvVar set the releases that can be fetched
// too, cached under the user's cache directory when there is one.
func CatalogFromEnvironment() *Catalog {
	switch strings.ToLower(envvar.Lookup(RemoteEnvVar)) {
	case "1", "true":
	default:
		return NewCatalog(nil)
	}
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		base, _ = os.UserCacheDir()
	}
	if base == "" {
		return NewCatalog(NewRemote(""))
	}
	return NewCatalog(NewRemote(filepath.Join(base, "sysml-ls", "reference")))
}

// UnavailableReleaseError reports a release the catalog cannot answer about.
type UnavailableReleaseError struct {
	Release string
	Bundled string
}

func (e *UnavailableReleaseError) Error() string {
	return fmt.Sprintf("release %s is not available: this build carries release %s, and fetching another is off (set %s=1 to allow it)",
		e.Release, e.Bundled, RemoteEnvVar)
}

// Bundled is the release this build carries.
func (c *Catalog) Bundled() Release { return c.bundled.Release() }

// Remote reports whether a release other than the bundled one can be fetched.
func (c *Catalog) Remote() bool { return c.remote != nil }

// Set yields the content of the release with the given ID; the empty ID is
// the bundled release.
func (c *Catalog) Set(ctx context.Context, id string) (*Set, error) {
	if id == "" || id == c.bundled.release.ID {
		return c.bundled, nil
	}
	if c.remote == nil {
		return nil, &UnavailableReleaseError{Release: id, Bundled: c.bundled.release.ID}
	}
	// One fetch at a time, so concurrent calls for a release download it once.
	c.mu.Lock()
	defer c.mu.Unlock()
	if set, ok := c.loaded[id]; ok {
		return set, nil
	}
	set, err := c.remote.Set(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(c.order) == maxLoaded {
		delete(c.loaded, c.order[0])
		c.order = c.order[1:]
	}
	c.loaded[id] = set
	c.order = append(c.order, id)
	return set, nil
}
