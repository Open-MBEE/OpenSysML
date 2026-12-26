package grpc

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
)

const heldPrincipalModel = "package P { part def A; part car : A; }"

func asPrincipal(subject string) context.Context {
	return guard.WithPrincipal(context.Background(), guard.Principal{Subject: subject, Source: "test"})
}

func parseAs(t *testing.T, ctx context.Context, srv *Service) string {
	t.Helper()
	resp, err := srv.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: heldPrincipalModel}})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	return resp.ModelHash
}

func instantiateAs(t *testing.T, ctx context.Context, srv *Service, hash string) *pb.Instance {
	t.Helper()
	resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "P::car"})
	if err != nil || resp.GetError() != "" {
		t.Fatalf("Instantiate: %v %s", err, resp.GetError())
	}
	return resp.GetInstance()
}

func pathsAs(ctx context.Context, srv *Service, hash string, id int64) (*pb.InstancePathsResponse, error) {
	return srv.InstancePaths(ctx, &pb.InstancePathsRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: id}})
}

// Two principals parsing one model share its hash and nothing they instantiate on it.
func TestHeldObjects_AreThePrincipalsOwn(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	alice, bob := asPrincipal("alice"), asPrincipal("bob")
	hash := parseAs(t, alice, srv)
	if other := parseAs(t, bob, srv); other != hash {
		t.Fatalf("one model answered two hashes: %s and %s", hash, other)
	}
	hers := instantiateAs(t, alice, srv, hash)

	if resp, err := pathsAs(bob, srv, hash, hers.GetId()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("bob reading alice's object #%d: got %v %v, want NOT_FOUND", hers.GetId(), resp, err)
	}
	his := instantiateAs(t, bob, srv, hash)
	if his.GetGeneration() == hers.GetGeneration() {
		t.Errorf("both principals' objects are of generation %d", his.GetGeneration())
	}
	stale := &pb.DocumentObject{InstanceId: hers.GetId(), Generation: hers.GetGeneration()}
	_, err := srv.InstancePaths(bob, &pb.InstancePathsRequest{ModelHash: hash, Object: stale})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("bob naming alice's object by its generation: got %v, want FAILED_PRECONDITION", err)
	}
	resp, err := pathsAs(alice, srv, hash, hers.GetId())
	if err != nil || len(resp.GetPaths()) != 1 || resp.GetGeneration() != hers.GetGeneration() {
		t.Errorf("alice reading her own object: %v %v", resp, err)
	}
}

// One principal's calls, and the calls of a transport naming none, each share a population.
func TestHeldObjects_OnePrincipalHoldsOnePopulation(t *testing.T) {
	t.Parallel()
	static := guard.Principal{Subject: guard.StaticTokenSubject, Source: guard.SourceStaticToken}
	for name, ctx := range map[string]func() context.Context{
		"static token": func() context.Context { return guard.WithPrincipal(context.Background(), static) },
		"no principal": context.Background,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := mustNewService(t, 8)
			hash := parseAs(t, ctx(), srv)
			first := instantiateAs(t, ctx(), srv, hash)
			second := instantiateAs(t, ctx(), srv, hash)
			if second.GetGeneration() != first.GetGeneration() || second.GetId() == first.GetId() {
				t.Fatalf("two Instantiates answered #%d of %d and #%d of %d", first.GetId(), first.GetGeneration(), second.GetId(), second.GetGeneration())
			}
			if resp, err := pathsAs(ctx(), srv, hash, first.GetId()); err != nil || len(resp.GetPaths()) != 1 {
				t.Errorf("a later call reading #%d: %v %v", first.GetId(), resp, err)
			}
		})
	}
}

// Past maxHeldPopulations the principal who used the model longest ago loses their objects.
func TestHeldObjects_PopulationsAreBounded(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	first, second := asPrincipal("p0"), asPrincipal("p1")
	hash := parseAs(t, first, srv)
	kept := instantiateAs(t, first, srv, hash)
	dropped := instantiateAs(t, second, srv, hash)
	for i := 2; i < maxHeldPopulations; i++ {
		instantiateAs(t, asPrincipal(fmt.Sprintf("p%d", i)), srv, hash)
	}
	if _, err := pathsAs(first, srv, hash, kept.GetId()); err != nil {
		t.Fatalf("the first principal reading at the bound: %v", err)
	}
	instantiateAs(t, asPrincipal("one more"), srv, hash)

	cached, _ := srv.cache.Peek(hash)
	if got := len(cached.objects); got != maxHeldPopulations {
		t.Errorf("the model holds %d populations, want %d", got, maxHeldPopulations)
	}
	if _, err := pathsAs(first, srv, hash, kept.GetId()); err != nil {
		t.Errorf("the principal who read last lost their object: %v", err)
	}
	if _, err := pathsAs(second, srv, hash, dropped.GetId()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("the principal used longest ago kept their object: %v", err)
	}
}

// A principal holding nothing who reads at the bound releases no other principal's objects.
func TestHeldObjects_ReadsAtTheBoundReleaseNothing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	holders := make([]context.Context, maxHeldPopulations)
	held := make([]*pb.Instance, maxHeldPopulations)
	hash := parseAs(t, asPrincipal("p0"), srv)
	for i := range holders {
		holders[i] = asPrincipal(fmt.Sprintf("p%d", i))
		held[i] = instantiateAs(t, holders[i], srv, hash)
	}
	reads := map[string]func(ctx context.Context) error{
		"GetInstance": func(ctx context.Context) error {
			_, err := srv.GetInstance(ctx, &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: held[0].GetId()}})
			return err
		},
		"InstancePaths": func(ctx context.Context) error {
			_, err := pathsAs(ctx, srv, hash, held[0].GetId())
			return err
		},
		"Query": func(ctx context.Context) error {
			_, err := srv.Query(ctx, &pb.QueryRequest{ModelHash: hash, Query: &pb.Query{Select: []string{"name"}}})
			return err
		},
		"RunDocumentQuery": func(ctx context.Context) error {
			_, err := srv.RunDocumentQuery(ctx, &pb.RunDocumentQueryRequest{ModelHash: hash, QueryId: "P::none"})
			return err
		},
		"RenderDocument": func(ctx context.Context) error {
			_, err := srv.RenderDocument(ctx, &pb.RenderDocumentRequest{ModelHash: hash, DocumentId: "P::none"})
			return err
		},
	}
	for name, read := range reads {
		// Each read answers as it does for a caller holding nothing; none may cost a holder.
		_ = read(asPrincipal("reader of " + name))
	}
	if err := reads["Query"](asPrincipal("reader of Query")); err != nil {
		t.Errorf("a Query at the bound from a principal holding nothing: %v", err)
	}
	cached, _ := srv.cache.Peek(hash)
	if got := len(cached.objects); got != maxHeldPopulations {
		t.Errorf("the model holds %d populations, want %d", got, maxHeldPopulations)
	}
	for i, ctx := range holders {
		if _, err := pathsAs(ctx, srv, hash, held[i].GetId()); err != nil {
			t.Errorf("p%d lost their object to a read: %v", i, err)
		}
	}
}

// At the bound an Instantiate releases a population holding nothing before one that holds objects.
func TestHeldObjects_EmptyPopulationsAreReleasedFirst(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	holders := make([]context.Context, maxHeldPopulations-1)
	held := make([]*pb.Instance, len(holders))
	hash := parseAs(t, asPrincipal("p0"), srv)
	for i := range holders {
		holders[i] = asPrincipal(fmt.Sprintf("p%d", i))
		held[i] = instantiateAs(t, holders[i], srv, hash)
	}
	// The reader takes the last room and is the population used last.
	if _, err := srv.Query(asPrincipal("reader"), &pb.QueryRequest{ModelHash: hash, Query: &pb.Query{Select: []string{"name"}}}); err != nil {
		t.Fatalf("Query: %v", err)
	}
	instantiateAs(t, asPrincipal("one more"), srv, hash)
	for i, ctx := range holders {
		if _, err := pathsAs(ctx, srv, hash, held[i].GetId()); err != nil {
			t.Errorf("p%d lost their object while a population held nothing: %v", i, err)
		}
	}
}

// A principal's first Instantiate holds no root until it ends; another principal's
// Instantiate at the bound must not take that for a population holding nothing.
func TestHeldObjects_AnInstantiateAtWorkIsNotReleased(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	holders := make([]context.Context, maxHeldPopulations-1)
	held := make([]*pb.Instance, len(holders))
	hash := parseAs(t, asPrincipal("p0"), srv)
	for i := range holders {
		holders[i] = asPrincipal(fmt.Sprintf("p%d", i))
		held[i] = instantiateAs(t, holders[i], srv, hash)
	}
	cached, _ := srv.cache.Peek(hash)
	// The population of an Instantiate that has built no root yet takes the last room.
	atWork, built := srv.objects(asPrincipal("at work"), cached)
	instantiateAs(t, asPrincipal("one more"), srv, hash)
	built()
	if kept, ok := srv.heldObjects(asPrincipal("at work"), cached); !ok || kept != atWork {
		t.Error("the population of an Instantiate at work was released at the bound")
	}
	// The room came from the population used longest ago, as when all hold objects.
	if _, err := pathsAs(holders[0], srv, hash, held[0].GetId()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("p0 after the release: got %v, want NOT_FOUND", err)
	}
	for i, ctx := range holders[1:] {
		if _, err := pathsAs(ctx, srv, hash, held[i+1].GetId()); err != nil {
			t.Errorf("p%d lost their object: %v", i+1, err)
		}
	}
}

// New principals instantiating at once at the bound each keep the object their call answered.
func TestHeldObjects_ConcurrentNewPrincipalsAtTheBoundKeepTheirObjects(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	hash := parseAs(t, asPrincipal("p0"), srv)
	for i := range maxHeldPopulations {
		instantiateAs(t, asPrincipal(fmt.Sprintf("p%d", i)), srv, hash)
	}
	const newcomers = 8
	var wg sync.WaitGroup
	for i := range newcomers {
		wg.Go(func() {
			ctx := asPrincipal(fmt.Sprintf("new%d", i))
			resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "P::car"})
			if err != nil || resp.GetError() != "" {
				t.Errorf("new%d Instantiate: %v %s", i, err, resp.GetError())
				return
			}
			if _, err := pathsAs(ctx, srv, hash, resp.GetInstance().GetId()); err != nil {
				t.Errorf("new%d lost the object its Instantiate answered: %v", i, err)
			}
		})
	}
	wg.Wait()
}
