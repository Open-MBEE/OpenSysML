package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// cancellationFleetParts is how many parts the fleet model declares: several strides of a query's rows.
const cancellationFleetParts = 4 * cancellationStride

// cancellationFleet is a model of many parts with a query, a document, a view and an action over them.
func cancellationFleet(name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s {\n", name)
	b.WriteString("\tprivate import DocumentQueries::*;\n\tprivate import KerML::Root::Element;\n\tprivate import Views::*;\n")
	b.WriteString("\tpart def Unit { attribute mass : ScalarValues::Real; }\n\tpart fleet {\n")
	for i := range cancellationFleetParts {
		fmt.Fprintf(&b, "\t\tpart u%d : Unit { attribute :>> mass = %d; }\n", i, i)
	}
	b.WriteString("\t}\n")
	b.WriteString("\tcalc def Masses :> Query {\n\t\tin root : Element = fleet;\n")
	b.WriteString("\t\tProject(source = WhereType(source = Descendants(source = root), type = \"PartUsage\"), properties = (\"name\", \"mass\"))\n\t}\n")
	b.WriteString("\tpart def Report :> Document {\n\t\tattribute redefines title = \"Fleet\";\n")
	b.WriteString("\t\tpart masses : Table {\n\t\t\tattribute redefines caption = \"Masses\";\n\t\t\tcalc rows : Masses;\n\t\t}\n\t}\n")
	b.WriteString("\tview structure {\n\t\texpose fleet;\n\t\trender asTreeDiagram;\n\t}\n")
	b.WriteString("\taction def Step;\n\taction run {\n\t\taction a : Step;\n\t\taction b : Step;\n\t\tfirst a then b;\n\t}\n}\n")
	return b.String()
}

// stoppableCall is one query or render RPC over the fleet model, answering its response as a message.
type stoppableCall struct {
	name string
	// looks is the fewest looks an undisturbed call takes at its context.
	looks int
	call  func(context.Context, *Service, string) (proto.Message, error)
}

// messageOrNil is resp as a message, nil for a nil response of any type.
func messageOrNil[M interface {
	comparable
	proto.Message
}](resp M) proto.Message {
	var zero M
	if resp == zero {
		return nil
	}
	return resp
}

func stoppableCalls(pkg string) []stoppableCall {
	return []stoppableCall{
		// The candidates, the filter and the result rows are each several strides long.
		{"Query", 9, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.Query(ctx, &pb.QueryRequest{ModelHash: hash, Query: &pb.Query{Scope: []string{pkg + "::fleet"}, Select: []string{"name"}}})
			return messageOrNil(resp), err
		}},
		{"Query as view", 9, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.Query(ctx, &pb.QueryRequest{ModelHash: hash, Query: &pb.Query{Select: []string{"name"}}, AsView: true})
			return messageOrNil(resp), err
		}},
		{"RunDocumentQuery", 9, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.RunDocumentQuery(ctx, &pb.RunDocumentQueryRequest{ModelHash: hash, QueryId: pkg + "::Masses"})
			return messageOrNil(resp), err
		}},
		{"RenderDocument", 6, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.RenderDocument(ctx, &pb.RenderDocumentRequest{ModelHash: hash, DocumentId: pkg + "::Report"})
			return messageOrNil(resp), err
		}},
		{"RenderView", 4, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.RenderView(ctx, &pb.RenderViewRequest{ModelHash: hash, View: pkg + "::structure", Form: "dot"})
			return messageOrNil(resp), err
		}},
		{"ExportGraphs", 3, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.ExportGraphs(ctx, &pb.ExportGraphsRequest{ModelHash: hash, Subject: pkg + "::run"})
			return messageOrNil(resp), err
		}},
	}
}

func TestQueryAndRenderStopAtEveryCheck(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash := mustParse(t, srv, cancellationFleet("Fleet"))
	for _, rpc := range stoppableCalls("Fleet") {
		want, err := rpc.call(context.Background(), srv, hash)
		if err != nil {
			t.Fatalf("%s undisturbed: %v", rpc.name, err)
		}
		for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
			t.Run(rpc.name+"/"+cause.Error(), func(t *testing.T) {
				var got proto.Message
				looks := -1
				for live := 0; live < 10_000 && looks < 0; live++ {
					ctx := cancelAfter(live, cause)
					resp, err := rpc.call(ctx, srv, hash)
					switch {
					case ctx.looks.Load() <= int64(live):
						if err != nil {
							t.Fatalf("a call whose context stayed live failed: %v", err)
						}
						got, looks = resp, live
					case err != cause:
						t.Fatalf("context done at look %d: error = %v, want %v itself", live+1, err, cause)
					case resp != nil:
						t.Fatalf("context done at look %d: a response came back with the error", live+1)
					}
				}
				if looks < rpc.looks {
					t.Errorf("the call looked at its context %d times, want at least %d", looks, rpc.looks)
				}
				if !proto.Equal(got, want) {
					t.Errorf("the answer after the cancelled calls differs from the one before them")
				}
			})
		}
	}
}

func TestPreCancelledQueryAndRenderDoNoWork(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash := mustParse(t, srv, cancellationFleet("Fleet"))
	for _, rpc := range stoppableCalls("Fleet") {
		// The first look is the one before any work.
		ctx := cancelAfter(0, context.Canceled)
		resp, err := rpc.call(ctx, srv, hash)
		if !errors.Is(err, context.Canceled) || resp != nil {
			t.Errorf("%s: response %v, error %v", rpc.name, resp, err)
		}
		if looks := ctx.looks.Load(); looks != 1 {
			t.Errorf("%s: %d looks at a context done from the first, want 1", rpc.name, looks)
		}
	}
}

func TestCancelledQueryLeavesOtherCallsAlone(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash := mustParse(t, srv, cancellationFleet("Fleet"))
	other := mustParse(t, srv, cancellationFleet("Other"))
	calls := stoppableCalls("Other")
	wants := make([]proto.Message, len(calls))
	for i, rpc := range calls {
		var err error
		if wants[i], err = rpc.call(context.Background(), srv, other); err != nil {
			t.Fatalf("%s undisturbed: %v", rpc.name, err)
		}
	}
	var wg sync.WaitGroup
	for i, rpc := range stoppableCalls("Fleet") {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if resp, err := rpc.call(cancelAfter(2, context.Canceled), srv, hash); !errors.Is(err, context.Canceled) || resp != nil {
				t.Errorf("cancelled %s: response %v, error %v", rpc.name, resp, err)
			}
		}()
		go func() {
			defer wg.Done()
			got, err := calls[i].call(context.Background(), srv, other)
			if err != nil {
				t.Errorf("undisturbed %s: %v", rpc.name, err)
				return
			}
			if !proto.Equal(got, wants[i]) {
				t.Errorf("undisturbed %s differs from the one before the cancelled calls", rpc.name)
			}
		}()
	}
	wg.Wait()
}
