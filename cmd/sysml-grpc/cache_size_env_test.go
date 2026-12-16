// The model cache of a service whose command line the caller does not write:
// a client's private child is bounded through the environment it inherits.
package main

import (
	"flag"
	"io"
	"strings"
	"testing"
	"time"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func parsedFlags(t *testing.T, args ...string) (*flag.FlagSet, *options) {
	t.Helper()
	fs := flag.NewFlagSet(grpcCommand, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	opts := registerFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parsing %v: %v", args, err)
	}
	return fs, opts
}

func TestCacheSizeIsReadFromTheEnvironment(t *testing.T) {
	t.Setenv(cacheSizeEnv, "5")
	fs, opts := parsedFlags(t)
	if err := applyEnvironment(fs); err != nil {
		t.Fatalf("applyEnvironment: %v", err)
	}
	if opts.cacheSize != 5 {
		t.Errorf("cacheSize = %d, want the 5 of %s", opts.cacheSize, cacheSizeEnv)
	}
}

func TestTheCacheSizeFlagWinsOverTheEnvironment(t *testing.T) {
	t.Setenv(cacheSizeEnv, "5")
	fs, opts := parsedFlags(t, "-cache-size", "7")
	if err := applyEnvironment(fs); err != nil {
		t.Fatalf("applyEnvironment: %v", err)
	}
	if opts.cacheSize != 7 {
		t.Errorf("cacheSize = %d, want the 7 of the command line", opts.cacheSize)
	}
}

func TestAnUnreadableCacheSizeIsRefusedByName(t *testing.T) {
	t.Setenv(cacheSizeEnv, "many")
	fs, _ := parsedFlags(t)
	err := applyEnvironment(fs)
	if err == nil || !strings.Contains(err.Error(), cacheSizeEnv) {
		t.Errorf("applyEnvironment = %v, want an error naming %s", err, cacheSizeEnv)
	}
}

// The clients set OPENSYSML_GRPC_VERSION and OPENSYSML_GRPC_TOKEN for their own
// use, and a child inherits them: neither may become -version or -token.
func TestNoOtherFlagIsReadFromTheEnvironment(t *testing.T) {
	t.Setenv("OPENSYSML_GRPC_VERSION", "true")
	t.Setenv("OPENSYSML_GRPC_PORT", "1")
	t.Setenv("OPENSYSML_GRPC_TOKEN", "secret")
	fs, opts := parsedFlags(t)
	if err := applyEnvironment(fs); err != nil {
		t.Fatalf("applyEnvironment: %v", err)
	}
	if opts.showVersion || opts.port == 1 || opts.auth.Token != "" {
		t.Errorf("flags were set from the environment: version=%v port=%d token set=%v",
			opts.showVersion, opts.port, opts.auth.Token != "")
	}
	fs.Visit(func(f *flag.Flag) { t.Errorf("-%s was set from the environment", f.Name) })
}

// What a long-running client relies on: a private child started with the
// variable evicts past the bound, and the evicted model is NOT_FOUND.
func TestAPrivateChildBoundsItsCacheFromTheEnvironment(t *testing.T) {
	t.Setenv(cacheSizeEnv, "1")
	c := startChild(t, "-port", "0", "-health-port", "0", "-report-address", "-exit-with-parent")
	client := dial(t, c.reportedAddress(30*time.Second))

	parse := func(content string) string {
		t.Helper()
		parsed, err := client.ParseFile(callContext(t), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: content},
		})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		return parsed.GetModelHash()
	}
	first := parse("package A { attribute x = 1; }")
	second := parse("package B { attribute y = 2; }")

	if _, err := client.GetDiagnostics(callContext(t), &pb.DiagnosticsRequest{ModelHash: second}); err != nil {
		t.Errorf("the model still cached: %v", err)
	}
	_, err := client.GetDiagnostics(callContext(t), &pb.DiagnosticsRequest{ModelHash: first})
	if status.Code(err) != codes.NotFound {
		t.Errorf("the model past a cache of 1: %v, want NOT_FOUND", err)
	}
}
