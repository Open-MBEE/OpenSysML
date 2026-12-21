package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// graphOf writes notation in a graph format, as a client holding a model another tool wrote would send it.
func graphOf(t *testing.T, name, notation string, to convert.Format) string {
	t.Helper()
	data, err := convert.Convert(name, []byte(notation), convert.FormatSysML, to)
	if err != nil {
		t.Fatalf("convert %s to %s: %v", name, to, err)
	}
	return string(data)
}

// requireSymbol fails unless the cached model declares the qualified name.
func requireSymbol(t *testing.T, srv *Service, hash, qualified string) {
	t.Helper()
	cached, ok := srv.cache.Get(hash)
	if !ok {
		t.Fatalf("model %s was not cached", hash)
	}
	if len(symbolfacts.LookupNamed(cached.Index, qualified)) == 0 {
		t.Errorf("the model read from a graph does not declare %s", qualified)
	}
}

func TestParseFileReadsInlineGraphContent(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	for language, format := range map[string]convert.Format{"api-json": convert.FormatAPIJSON, "ttl": convert.FormatTurtle} {
		resp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source:   &pb.ParseFileRequest_Content{Content: graphOf(t, "lib.sysml", sourcesLibrary, format)},
			Language: language,
		})
		if err != nil {
			t.Fatalf("ParseFile(%s): %v", language, err)
		}
		for _, diagnostic := range resp.Diagnostics {
			if diagnostic.Severity == "error" {
				t.Errorf("%s: error diagnostic %q", language, diagnostic.Message)
			}
		}
		requireSymbol(t, srv, resp.ModelHash, "Lib::Engine::power")
	}
}

func TestParseFileReadsAKerMLGraphAsKerML(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	kerml := "package K {\n\tclassifier C {\n\t\tfeature f;\n\t}\n}\n"
	resp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source:   &pb.ParseFileRequest_Content{Content: graphOf(t, "k.kerml", kerml, convert.FormatAPIJSON)},
		Language: "api-json",
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, diagnostic := range resp.Diagnostics {
		if diagnostic.Severity == "error" {
			t.Errorf("a KerML graph read as SysML: %q", diagnostic.Message)
		}
	}
	requireSymbol(t, srv, resp.ModelHash, "K::C::f")
}

func TestParseSourcesResolvesBetweenGraphAndNotationDocuments(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	documents := inlineDocuments("lib.json", graphOf(t, "lib.sysml", sourcesLibrary, convert.FormatAPIJSON), "top.sysml", sourcesTop)
	documents[0].Language = "api-json"
	resp, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	for _, diagnostic := range resp.Diagnostics {
		if diagnostic.Severity == "error" {
			t.Errorf("error diagnostic %q", diagnostic.Message)
		}
	}
	requireSymbol(t, srv, resp.ModelHash, "Lib::Engine")
	requireSymbol(t, srv, resp.ModelHash, "Top::Car::motor")
}

func TestParseReadsATurtleFile(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	turtle := graphOf(t, "lib.sysml", sourcesLibrary, convert.FormatTurtle)
	for _, name := range []string{"lib.ttl", "lib.turtle", "LIB.TTL"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(turtle), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_FilePath{FilePath: path}})
		if err != nil {
			t.Fatalf("ParseFile(%s): %v", name, err)
		}
		requireSymbol(t, srv, file.ModelHash, "Lib::Engine::power")

		sources, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{
			{Source: &pb.SourceDocument_FilePath{FilePath: path}},
			{Source: &pb.SourceDocument_Content{Content: sourcesTop}, Name: "top.sysml"},
		}})
		if err != nil {
			t.Fatalf("ParseSources(%s): %v", name, err)
		}
		requireSymbol(t, srv, sources.ModelHash, "Top::Car::motor")
	}
}

func TestParseRefusesAMalformedGraph(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	for language, content := range map[string]string{
		"api-json": `[{"@id": `,
		"ttl":      "@prefix sysml: <https://www.omg.org/spec/SysML#> .\n<urn:a> sysml:declaredName ",
	} {
		_, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: content}, Language: language,
		})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("ParseFile(%s) of a malformed graph: err = %v, want INVALID_ARGUMENT", language, err)
		}
		documents := inlineDocuments("broken", content)
		documents[0].Language = language
		_, err = srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("ParseSources(%s) of a malformed graph: err = %v, want INVALID_ARGUMENT", language, err)
		}
	}
}

// The language names one format: an alias Convert takes, or another format, is no language.
func TestParseRefusesALanguageThatIsNoGraphFormat(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	for _, language := range []string{"json", "turtle", "rdf", "xmi", "fmu", "API-JSON"} {
		_, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: sourcesLibrary}, Language: language,
		})
		if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "api-json or ttl") {
			t.Errorf("ParseFile(language=%q): err = %v, want INVALID_ARGUMENT naming the languages", language, err)
		}
	}
}

func TestParseGraphFormatsIsCapabilityGated(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityParseGraphFormats)
	defer srv.Close()

	turtle := graphOf(t, "lib.sysml", sourcesLibrary, convert.FormatTurtle)
	path := filepath.Join(t.TempDir(), "lib.ttl")
	if err := os.WriteFile(path, []byte(turtle), 0o600); err != nil {
		t.Fatal(err)
	}
	inline := inlineDocuments("lib", turtle)
	inline[0].Language = "ttl"
	for name, call := range map[string]func() error{
		"inline ParseFile": func() error {
			_, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
				Source: &pb.ParseFileRequest_Content{Content: turtle}, Language: "ttl",
			})
			return err
		},
		"inline ParseSources": func() error {
			_, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inline})
			return err
		},
		"path ParseFile": func() error {
			_, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_FilePath{FilePath: path}})
			return err
		},
	} {
		if err := call(); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Errorf("%s: err = %v, want UNIMPLEMENTED", name, err)
		}
	}

	// A .json path predates the capability and is read without it.
	jsonPath := filepath.Join(t.TempDir(), "lib.json")
	if err := os.WriteFile(jsonPath, []byte(graphOf(t, "lib.sysml", sourcesLibrary, convert.FormatAPIJSON)), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_FilePath{FilePath: jsonPath}})
	if err != nil {
		t.Fatalf("ParseFile of a .json path: %v", err)
	}
	requireSymbol(t, srv, resp.ModelHash, "Lib::Engine")
}

func TestConvertWritesAModelReadFromAKerMLGraphAsKerML(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	kerml := "package K {\n\tclassifier C {\n\t\tfeature f;\n\t}\n}\n"
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source:   &pb.ParseFileRequest_Content{Content: graphOf(t, "k.kerml", kerml, convert.FormatAPIJSON)},
		Language: "api-json",
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	cached, _ := srv.cache.Get(parsed.ModelHash)
	notation := cached.Documents[0].Source.Bytes()
	for _, to := range []convert.Format{convert.FormatTurtle, convert.FormatAPIJSON} {
		resp, err := srv.Convert(context.Background(), &pb.ConvertRequest{
			Source: &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash}, ToFormat: to.String(),
		})
		if err != nil || resp.Error != "" {
			t.Fatalf("Convert to %s: %v %s", to, err, resp.GetError())
		}
		want, err := convert.Convert("k.kerml", notation, convert.FormatSysML, to)
		if err != nil {
			t.Fatalf("convert the notation as KerML to %s: %v", to, err)
		}
		if resp.Content != string(want) {
			t.Errorf("Convert to %s did not read the model's notation as KerML:\n%s\nwant:\n%s", to, resp.Content, want)
		}
	}
}

func TestGraphModelKeyNamesTheGrammarOfItsNotation(t *testing.T) {
	t.Parallel()
	graph := sourceInput{name: "m", language: "api-json", content: "package P;\n"}
	sysml, kerml := graph, graph
	sysml.kind, kerml.kind = source.KindSysML, source.KindKerML
	srv := new(Service)
	if a, b := srv.modelHashOf(diag.ConformanceStrict, []sourceInput{sysml}), srv.modelHashOf(diag.ConformanceStrict, []sourceInput{kerml}); a == b {
		t.Errorf("one key %s for the same notation in two grammars", a)
	}
}

// Convert and the elementId a query reads take a document's grammar the same way: from its
// name, and from the grammar it was parsed in when the name gives none.
func TestQueryReadsTheElementIDConvertWritesForAKerMLGraph(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	kerml := "package K {\n\tclass B;\n\ttype T specializes B {\n\t\tfeature f;\n\t}\n}\n"
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source:   &pb.ParseFileRequest_Content{Content: graphOf(t, "k.kerml", kerml, convert.FormatAPIJSON)},
		Language: "api-json",
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	converted, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source: &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash}, ToFormat: "api-json",
	})
	if err != nil || converted.Error != "" {
		t.Fatalf("Convert: %v %s", err, converted.GetError())
	}
	queried, err := srv.Query(context.Background(), &pb.QueryRequest{
		ModelHash: parsed.ModelHash,
		Query:     &pb.Query{Scope: []string{"K::T::f"}, Select: []string{"elementId"}},
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(queried.Elements) == 0 {
		t.Fatal("the query selected nothing")
	}
	id := queried.Elements[0].Properties["elementId"]
	if id == "" || !strings.Contains(converted.Content, `"`+id+`"`) {
		t.Errorf("K::T::f reads elementId %q, which the converted model does not hold", id)
	}
}

// A document's name still decides the grammar Convert reads it in, whatever grammar it was parsed in.
func TestConvertReadsACachedDocumentInTheGrammarOfItsName(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()

	kerml := "package K {\n\tclass B;\n\ttype T specializes B;\n}\n"
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{
		Documents: inlineDocuments("k.kerml", kerml),
	})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	resp, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source: &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash}, ToFormat: "ttl",
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if resp.Error != "" {
		t.Errorf("Convert read k.kerml as SysML: %s", resp.Error)
	}
}
