package grpc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/api/proto/protoconnect"
)

// TestEndedContextStatusOnTheWire pins the status a client reads when ImportData
// or SelfCheck is refused for a context that ended on the server: the service
// returns the context's own error, and each protocol carries it as its status.
func TestEndedContextStatusOnTheWire(t *testing.T) {
	svc := mustNewService(t, 4)
	closeAtEnd(t, svc)
	parsed, err := svc.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: "package P { part def A; part a : A; }"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, handler := protoconnect.NewSysMLServiceHandler(NewConnectAdapter(svc))
	protocols := []struct {
		name    string
		options []connect.ClientOption
	}{
		{"connect", nil},
		{"grpc", []connect.ClientOption{connect.WithGRPC()}},
		{"grpc-web", []connect.ClientOption{connect.WithGRPCWeb()}},
	}
	for _, ended := range []struct {
		name string
		end  func(context.Context) (context.Context, context.CancelFunc)
		want connect.Code
	}{
		{"expired", func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithDeadline(ctx, time.Now().Add(-time.Second))
		}, connect.CodeDeadlineExceeded},
		{"cancelled", func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx, cancel
		}, connect.CodeCanceled},
	} {
		// The server ends the context and the client sets no deadline, so the
		// status the client reads is the one the server answered with.
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := ended.end(r.Context())
			defer cancel()
			handler.ServeHTTP(w, r.WithContext(ctx))
		}))
		server.EnableHTTP2 = true
		server.StartTLS()
		t.Cleanup(server.Close)
		for _, protocol := range protocols {
			client := protoconnect.NewSysMLServiceClient(server.Client(), server.URL, protocol.options...)
			_, err := client.ImportData(context.Background(), connect.NewRequest(&pb.ImportDataRequest{ModelHash: parsed.ModelHash}))
			if got := connect.CodeOf(err); err == nil || got != ended.want {
				t.Errorf("%s ImportData over %s = %v (%v), want %v", ended.name, protocol.name, got, err, ended.want)
			}
			_, err = client.SelfCheck(context.Background(), connect.NewRequest(&pb.SelfCheckRequest{ModelHash: parsed.ModelHash}))
			if got := connect.CodeOf(err); err == nil || got != ended.want {
				t.Errorf("%s SelfCheck over %s = %v (%v), want %v", ended.name, protocol.name, got, err, ended.want)
			}
		}
	}
}
