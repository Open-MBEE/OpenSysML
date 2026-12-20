package flexo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// fakePut is a whole-graph write the fake Layer 1 received: the path it hit,
// the entity tag it was preconditioned on, the media type and the Turtle body.
type fakePut struct {
	url         string
	ifMatch     string
	contentType string
	body        []byte
}

// fakeStack fakes the two services for one repository: the branch path names
// the head, the Layer 1 branch path serves its etag, the graph path takes a
// conditional whole-graph write, the commit path records what it was sent and
// moves the head, the query path answers any commit with a fixed result set.
type fakeStack struct {
	head      string
	etag      string
	race412   bool        // every graph write answers 412 without writing, as a moved branch does
	commit412 bool        // a graph write commits but still answers 412, as the deployed service does
	putETag   string      // a graph write answers 2xx with this ETag and moves no head, as when another commit already stands there
	noETag    bool        // a graph write answers 2xx without an ETag, as a service that names no commit does
	refusePut *putRefusal // a graph write answers 412 carrying these headers without writing
	posted    [][]byte
	puts      []fakePut
}

// putRefusal is a rejected graph write's answer: the headers it carries.
type putRefusal struct {
	etag, location string
}

func stack(t *testing.T, results string) (*Client, *fakeStack) {
	t.Helper()
	fake := &fakeStack{head: "c-0", etag: "etag-0"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/projects/p/branches/b" && r.Method == http.MethodGet:
			fmt.Fprintf(w, `{"@id":"b","@type":"Branch","head":{"@id":%q}}`, fake.head)
		case r.URL.Path == "/projects/p/commits":
			if r.URL.Query().Get("branchId") != "b" {
				t.Errorf("commit posted to branch %q, want b", r.URL.Query().Get("branchId"))
			}
			fake.posted = append(fake.posted, body)
			fake.head = fmt.Sprintf("c-%d", len(fake.posted))
			fmt.Fprintf(w, `{"@id":%q,"@type":"Commit"}`, fake.head)
		case r.URL.Path == "/orgs/o/repos/p/branches/b" && r.Method == http.MethodGet:
			if r.Header.Get("Accept") != mediaTurtle {
				t.Errorf("branch read without a Turtle Accept: %q", r.Header.Get("Accept"))
			}
			w.Header().Set("ETag", fake.etag)
			fmt.Fprintln(w, `<> <urn:x:etag> "x" .`)
		case r.URL.Path == "/orgs/o/repos/p/branches/b/graph" && r.Method == http.MethodPut:
			fake.puts = append(fake.puts, fakePut{
				url:         r.URL.String(),
				ifMatch:     r.Header.Get("If-Match"),
				contentType: r.Header.Get("Content-Type"),
				body:        body,
			})
			ifMatch := r.Header.Get("If-Match")
			switch {
			case fake.refusePut != nil:
				if fake.refusePut.etag != "" {
					w.Header().Set("ETag", fake.refusePut.etag)
				}
				if fake.refusePut.location != "" {
					w.Header().Set("Location", fake.refusePut.location)
				}
				w.WriteHeader(http.StatusPreconditionFailed)
			case fake.race412:
				w.WriteHeader(http.StatusPreconditionFailed)
			case ifMatch != "*" && ifMatch != `"`+fake.etag+`"`:
				w.WriteHeader(http.StatusPreconditionFailed)
			default:
				if fake.putETag != "" {
					w.Header().Set("ETag", fake.putETag)
					break
				}
				fake.head = fmt.Sprintf("push-%d", len(fake.puts))
				fake.etag = fake.head
				switch {
				case fake.noETag:
				case fake.commit412:
					// The deployed service answers 412 for a write it just
					// committed; the commit is named by ETag and Location alike.
					w.Header().Set("ETag", fake.head)
					w.Header().Set("Location", "http://layer1.test/orgs/o/repos/p/commits/"+fake.head)
					w.WriteHeader(http.StatusPreconditionFailed)
				default:
					w.Header().Set("ETag", fake.head)
				}
			}
		case strings.HasPrefix(r.URL.Path, "/orgs/o/repos/p/locks/Commit.") && strings.HasSuffix(r.URL.Path, "/query"):
			if r.Header.Get("Accept") != "application/sparql-results+json" {
				t.Errorf("query without a JSON results Accept: %q", r.Header.Get("Accept"))
			}
			_, _ = io.WriteString(w, results)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return New(Config{Layer1URL: server.URL, SysMLV2URL: server.URL, Token: "t", Org: "o"}), fake
}

const sparqlFixture = `{"head":{"vars":["s","p","o"]},"results":{"bindings":[
{"s":{"type":"uri","value":"urn:sysmlv2:element:X1"},"p":{"type":"uri","value":"http://www.w3.org/1999/02/22-rdf-syntax-ns#type"},"o":{"type":"uri","value":"https://www.omg.org/spec/SysML#PartDefinition"}},
{"s":{"type":"uri","value":"urn:sysmlv2:element:X1"},"p":{"type":"uri","value":"https://www.omg.org/spec/SysML#declaredName"},"o":{"type":"literal","value":"X"}},
{"s":{"type":"uri","value":"urn:sysmlv2:element:X1"},"p":{"type":"uri","value":"https://www.omg.org/spec/SysML#count"},"o":{"type":"literal","datatype":"http://www.w3.org/2001/XMLSchema#integer","value":"3"}},
{"s":{"type":"uri","value":"urn:sysmlv2:element:X1"},"p":{"type":"uri","value":"https://www.omg.org/spec/SysML#note"},"o":{"type":"literal","xml:lang":"en","value":"hi"}}
]}}`

func TestRepositoryReadsGraphsAndWritesCommits(t *testing.T) {
	client, fake := stack(t, sparqlFixture)
	repo := client.Repository("p", "b")
	ctx := context.Background()

	if repo.Seen() != "" {
		t.Errorf("a repository has seen %q before any read", repo.Seen())
	}
	graph, err := repo.Graph(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Seen() != "c-0" {
		t.Errorf("the read stood at %q, want the head c-0", repo.Seen())
	}
	x := rdf.IRI(rdf.Element + "X1")
	if got, _ := graph.Object(x, rdf.SysML+"count"); got != rdf.TypedLiteral("3", rdf.XSD+"integer") {
		t.Errorf("typed literal read back as %s", got)
	}
	if got, _ := graph.Object(x, rdf.SysML+"declaredName"); got != rdf.String("X") {
		t.Errorf("plain literal read back as %s", got)
	}
	if got, _ := graph.Object(x, rdf.SysML+"note"); got.Lang() != "en" {
		t.Errorf("language tag lost: %s", got)
	}
	if at, err := repo.GraphAt(ctx, "c-0"); err != nil || len(at.Triples()) != 4 {
		t.Errorf("commit graph: %d triple(s), %v", len(at.Triples()), err)
	}

	commit, err := repo.Commit(ctx, []reposync.ElementChange{{Kind: reposync.KindDelete, ID: "X1"}}, "bye")
	if err != nil {
		t.Fatal(err)
	}
	if commit != "c-1" || len(fake.posted) != 1 || repo.Seen() != "c-1" {
		t.Errorf("commit %q from %d post(s), seen %q; want c-1 from 1, seen c-1", commit, len(fake.posted), repo.Seen())
	}
	// A second batch follows the repository's own commit without complaint.
	if commit, err = repo.Commit(ctx, []reposync.ElementChange{{Kind: reposync.KindDelete, ID: "X1"}}, "bye"); err != nil || commit != "c-2" {
		t.Errorf("second batch: %q, %v", commit, err)
	}
}

func TestRepositoryRefusesToCommitPastAMovedHead(t *testing.T) {
	client, fake := stack(t, sparqlFixture)
	repo := client.Repository("p", "b")
	ctx := context.Background()
	if _, err := repo.Graph(ctx); err != nil {
		t.Fatal(err)
	}
	fake.head = "c-elsewhere"

	_, err := repo.Commit(ctx, []reposync.ElementChange{{Kind: reposync.KindDelete, ID: "X1"}}, "bye")
	var stale *StaleBranchError
	if !errors.As(err, &stale) || stale.Seen != "c-0" || stale.Head != "c-elsewhere" {
		t.Fatalf("want a StaleBranchError from c-0 to c-elsewhere, got %v", err)
	}
	if len(fake.posted) != 0 {
		t.Errorf("a stale commit was still posted %d time(s)", len(fake.posted))
	}
	if repo.Seen() != "c-0" {
		t.Errorf("the refusal moved what was seen to %q", repo.Seen())
	}

	// Reading again moves to the new head, and the commit goes through.
	if _, err := repo.Graph(ctx); err != nil || repo.Seen() != "c-elsewhere" {
		t.Fatalf("re-read: seen %q, %v", repo.Seen(), err)
	}
	if _, err := repo.Commit(ctx, []reposync.ElementChange{{Kind: reposync.KindDelete, ID: "X1"}}, "bye"); err != nil || len(fake.posted) != 1 {
		t.Errorf("commit after re-read: %d post(s), %v", len(fake.posted), err)
	}
}

// TestSelectGraphRefusesMalformedLanguageTags checks an xml:lang that is not a
// language tag fails the read instead of entering the graph.
func TestSelectGraphRefusesMalformedLanguageTags(t *testing.T) {
	client, _ := stack(t, `{"results":{"bindings":[{"s":{"type":"uri","value":"urn:s"},"p":{"type":"uri","value":"urn:p"},"o":{"type":"literal","xml:lang":"en .\n<urn:s> <urn:p> \"injected\" .\n#","value":"hi"}}]}}`)
	if g, err := client.Repository("p", "b").Graph(context.Background()); err == nil || !strings.Contains(err.Error(), "malformed language tag") {
		t.Errorf("want a malformed language tag error, got %v and %v", g, err)
	}
}

func TestSelectGraphRefusesBlankNodes(t *testing.T) {
	client, _ := stack(t, `{"results":{"bindings":[{"s":{"type":"bnode","value":"b0"},"p":{"type":"uri","value":"p"},"o":{"type":"literal","value":"x"}}]}}`)
	if _, err := client.Repository("p", "b").Graph(context.Background()); !errors.Is(err, ErrBlankNode) {
		t.Errorf("want ErrBlankNode, got %v", err)
	}
}
