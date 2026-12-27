package hygiene

import (
	"encoding/xml"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

func TestREADMEClientScopeAndDistribution(t *testing.T) {
	const path = "README.md"
	readme := readRepoFile(t, path)
	requireFragments(t, path, readme,
		"| Public Go API (`client/opensysml`) | ✅ Every service RPC",
		"`InstancePaths` and `GetInstance` require `Connection::call`",
		"no public API for `GetInstance`",
		"`GetInstance` requires `connection.rpc`",
		"(protobuf or JSON), wrapping every service RPC",
		"Go, Python, .NET and MATLAB/Octave wrap every service RPC. Rust, Node/TypeScript and Julia\nuse raw calls for RPCs without wrappers",
		"The Connect transport covers every service RPC",
		"[Maven Central](https://central.sonatype.com/artifact/org.openmbee/opensysml)",
		"[NuGet](https://www.nuget.org/packages/OpenMBEE.OpenSysML)",
	)
	for _, stale := range []string{"All of these surfaces reach every service RPC", "typed methods for every RPC", "v1 scope", "v1 subset", "no release is on", "never from NuGet", "nothing is published to NuGet", "not published; a checkout `ProjectReference`"} {
		if strings.Contains(readme, stale) {
			t.Errorf("%s: stale client status %q", path, stale)
		}
	}
}

func TestJavaClientDocsDistinguishTransportFromRuntimeDeps(t *testing.T) {
	const pomPath = "client/java/opensysml-client/pom.xml"
	var pom struct {
		Dependencies []struct {
			GroupID    string `xml:"groupId"`
			ArtifactID string `xml:"artifactId"`
			Optional   bool   `xml:"optional"`
		} `xml:"dependencies>dependency"`
	}
	if err := xml.Unmarshal([]byte(readRepoFile(t, pomPath)), &pom); err != nil {
		t.Fatal(err)
	}
	requiredVerifier := false
	for _, dep := range pom.Dependencies {
		if dep.GroupID == "dev.sigstore" && dep.ArtifactID == "sigstore-java" && !dep.Optional {
			requiredVerifier = true
		}
	}
	if !requiredVerifier {
		t.Fatalf("%s: required sigstore-java dependency changed; review Java footprint docs", pomPath)
	}
	for _, path := range []string{"README.md", "docs/reference/clients.md", "docs/reference/java-api.md", "client/java/README.md"} {
		doc := readRepoFile(t, path)
		requireFragments(t, path, doc, "`java.net.http.HttpClient`", "`sigstore-java`")
		for _, stale := range []string{"no gRPC", "no Netty", "never enters the build", "only compile-scope dependency"} {
			if strings.Contains(doc, stale) {
				t.Errorf("%s: stale Java footprint claim %q", path, stale)
			}
		}
	}
	requireFragments(t, "README.md", readRepoFile(t, "README.md"),
		"Connect via the JDK HTTP client; `sigstore-java` brings in gRPC libraries and shaded Netty at runtime")
}

func TestDocumentedClientRPCGaps(t *testing.T) {
	const path = "docs/reference/client-parity.md"
	doc := readRepoFile(t, path)
	methods := pb.File_sysml_proto.Services().ByName("SysMLService").Methods()
	// Scan handwritten RPC dispatch sites, not generated stubs or conformance runners.
	for _, client := range []struct {
		name, glob, dispatch, raw string
	}{
		{"Go", "client/opensysml/*.go", `\bc\.caller\.(?P<lower>\w+)\s*\(`, "Not needed"},
		{"Python", "client/python/opensysml/*.py", `\b_?stub\.(?P<rpc>\w+)\s*\(`, "Not needed"},
		{"Node/TypeScript (Connect)", "client/node/src/core/*.ts", `\brpc\.(?P<lower>\w+)\s*\(`, "`connection.rpc.getInstance`"},
		{"Java", "client/java/opensysml-client/src/main/java/org/openmbee/opensysml/*.java", `\bcall\(\s*"(?P<rpc>\w+)"`, "None"},
		{"Rust", "client/rust/opensysml/src/*.rs", `\b(?:rpc|gated_rpc|gated_rpc_view)\(\s*"(?P<rpc>\w+)"|\brpc_raw_at\(\s*[^,]+,\s*&base_url,\s*token\.as_deref\(\),\s*"(?P<rpc>\w+)"`, "`Connection::call`"},
		{".NET", "client/dotnet/src/OpenMBEE.OpenSysML/*.cs", `\bWire\.(?P<request>\w+Request)\b`, "`Connection.CallAsync`"},
		{"Julia", "client/julia/OpenSysML/src/*.jl", `\b(?:call|_verification_call)\(\s*[^,\n]+,\s*"(?P<rpc>\w+)"`, "`OpenSysML.call`"},
		{"MATLAB/Octave", "client/matlab/+opensysml/*.m client/matlab/+opensysml/+internal/*.m", `\bopensysml\.(?:call\(\s*[^,]+,\s*|internal\.verifyOne\(\s*[^,]+,\s*[^,]+,\s*)(?:\.\.\.\s*)?'(?P<rpc>\w+)'`, "`opensysml.call` or `opensysml.callRaw`"},
	} {
		t.Run(client.name, func(t *testing.T) {
			dispatch := regexp.MustCompile(client.dispatch)
			sites := make(map[string]bool)
			for _, pattern := range strings.Fields(client.glob) {
				files, err := fs.Glob(os.DirFS("../.."), pattern)
				if err != nil || len(files) == 0 {
					t.Fatalf("no sources for %s: %v", pattern, err)
				}
				for _, file := range files {
					if strings.HasSuffix(file, "_test.go") {
						continue
					}
					for _, match := range dispatch.FindAllStringSubmatch(readRepoFile(t, file), -1) {
						for i, name := range match[1:] {
							if name != "" {
								sites[dispatch.SubexpNames()[i+1]+":"+name] = true
							}
						}
					}
				}
			}
			var gaps []string
			for i := range methods.Len() {
				method := methods.Get(i)
				name := string(method.Name())
				lower := strings.ToLower(name[:1]) + name[1:]
				if client.name == "Go" && name == "GetServerInfo" {
					lower = "serverInfo"
				}
				if !sites["rpc:"+name] && !sites["lower:"+lower] && !sites["request:"+string(method.Input().Name())] {
					gaps = append(gaps, "`"+name+"`")
				}
			}
			gapList := strings.Join(gaps, ", ")
			if gapList == "" {
				gapList = "None"
			}
			requireFragments(t, path, doc, "| "+client.name+" | "+gapList+" | "+client.raw+" |")
		})
	}
}

func TestClientInstallExamplesDoNotPinOutdatedReleases(t *testing.T) {
	for _, path := range []string{"docs/clients.md", "docs/clients/rust.md", "docs/reference/rust-api.md", "docs/guide/09-clients.md"} {
		requireFragments(t, path, readRepoFile(t, path), "cargo add opensysml")
	}
	requireFragments(t, "README.md", readRepoFile(t, "README.md"), "go get github.com/Open-MBEE/OpenSysML@latest")
}

func TestDocumentationDescribesServiceRPCsAndCapabilityFallbacks(t *testing.T) {
	const path = "docs/reference/service-transports.md"
	doc := readRepoFile(t, path)
	requireFragments(t, path, doc, "the RPCs defined in", "Without `"+grpc.CapabilitySymbolMemberDirection+"`, `GetSymbol` still answers but ignores `member_of`")
	var rows []string
	for _, row := range []struct {
		label string
		caps  []string
	}{
		{"what the service can be *asked*", []string{grpc.CapabilityInstanceFetch, grpc.CapabilityUserLibrary, grpc.CapabilityInstancePaths, grpc.CapabilityQueryResultView}},
		{"how a response is *populated*", []string{grpc.CapabilityInstancePaths, grpc.CapabilityQueryResultView, grpc.CapabilitySymbolMemberDirection, grpc.CapabilitySymbolDerivedReads, grpc.CapabilityElementPropertiesImplied, grpc.CapabilityGraphCutoffWarnings}},
	} {
		line := regexp.MustCompile(`(?m)^\| ` + regexp.QuoteMeta(row.label) + `[^\n]*`).FindString(doc)
		for _, capability := range row.caps {
			requireFragments(t, path, line, "`"+capability+"`")
		}
		rows = append(rows, line)
	}
	table := strings.Join(rows, "\n")
	for _, capability := range grpc.Capabilities() {
		requireFragments(t, path, table, "`"+capability+"`")
	}

	const rust = "client/rust/README.md"
	requireFragments(t, rust, readRepoFile(t, rust), "All service RPCs are unary")
	methods := pb.File_sysml_proto.Services().ByName("SysMLService").Methods()
	for i := range methods.Len() {
		method := methods.Get(i)
		if method.IsStreamingClient() || method.IsStreamingServer() {
			t.Errorf("%s: %s is no longer unary", rust, method.Name())
		}
	}
}

func TestInternalsRoundTripDocumentation(t *testing.T) {
	const architecture = "docs/internals/architecture.md"
	requireFragments(t, architecture, readRepoFile(t, architecture), "(testing.md#3-round-trip-serialization)")
	const testingGuide = "docs/internals/testing.md"
	requireFragments(t, testingGuide, readRepoFile(t, testingGuide),
		"(../../internal/syntax/format/)", "(../../internal/frontend/repl/save_test.go)",
		"(../../tests/corpus/roundtrip_test.go)")
}

func TestArchitectureLinksToTheCanonicalStatusTable(t *testing.T) {
	const path = "docs/internals/architecture.md"
	doc := readRepoFile(t, path)
	requireFragments(t, path, doc, "(../../README.md#status)")
	if strings.Contains(doc, "| Component | Status |") {
		t.Errorf("%s: duplicate component status table", path)
	}
}

func TestReferenceSummariesDoNotHardCodeCounts(t *testing.T) {
	const repl = "docs/reference/repl-commands.md"
	requireFragments(t, repl, readRepoFile(t, repl), "| `%budget` | Show the bounds one run may spend")
	const reference = "docs/reference/README.md"
	requireFragments(t, reference, readRepoFile(t, reference), "[Client libraries](clients.md)** — the in-process Go API and service clients")
}

func TestREADMEContactPointsToDiscussions(t *testing.T) {
	const path = "README.md"
	doc := readRepoFile(t, path)
	requireFragments(t, path, doc, "## Contact\n", "[GitHub Discussions](https://github.com/Open-MBEE/OpenSysML/discussions)")
	if strings.Contains(doc, "[Contact information to be added]") {
		t.Errorf("%s: unfinished contact section", path)
	}
}
