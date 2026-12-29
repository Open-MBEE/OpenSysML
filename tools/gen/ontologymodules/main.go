// Command ontologymodules writes the Open-MBEE SysML v2 OWL ontology as one
// Turtle module per package of the normative KerML and SysML metamodel, from
// the sources scripts/download-ontology-sources.sh stages. The modules are a
// rendering of another repository's ontology, so they are written on demand
// and never committed.
//
// See node.go for how a term is placed.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	ontologyRepo = "https://github.com/Open-MBEE/sysmlv2-rdf-ontology"
	// ModuleBase is the IRI every module and layer ontology is named under: the
	// one place it is stated. It is on Open-MBEE's own domain, because the
	// modules are Open-MBEE's cut of the ontology and not OMG's, and it is
	// permanent once a module is published: importers name modules by it.
	ModuleBase = "https://www.openmbee.org/sysmlv2-rdf-ontology/modules/"
)

func main() {
	var (
		sources = flag.String("sources", "../build/ontology-sources", "directory staged by scripts/download-ontology-sources.sh")
		out     = flag.String("out", "../build/ontology-modules", "directory to write the modules to")
	)
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "ontologymodules takes no arguments")
		os.Exit(2)
	}
	if err := run(*sources, *out, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ontologymodules:", err)
		os.Exit(1)
	}
}

func run(sources, out string, report io.Writer) error {
	outputs, partition, err := generateFrom(sources)
	if err != nil {
		return err
	}
	if err := WriteOutputs(out, outputs); err != nil {
		return err
	}
	_, err = fmt.Fprintf(report, "wrote %d files to %s (%d modules, %d layers)\n", len(outputs), out, len(partition.Modules), len(partition.Layers))
	return err
}

// generateFrom reads the staged sources and returns the files of the modular ontology.
func generateFrom(sources string) ([]Output, *Partition, error) {
	pin, err := readPin(filepath.Join(sources, ".pin"))
	if err != nil {
		return nil, nil, err
	}
	var triples []Triple
	err = withFile(filepath.Join(sources, "sysmlv2-rdf-ontology", "sysml2", "owl", "www.omg.org", "spec", "SysML.owl"), func(r io.Reader) error {
		triples, err = ReadRDFXML(r)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	meta := &Metamodel{}
	for _, name := range []string{"KerML.xmi", "SysML.xmi"} {
		if err := withFile(filepath.Join(sources, "omg-xmi", name), meta.ReadXMI); err != nil {
			return nil, nil, err
		}
	}
	partition, err := meta.Partition(triples)
	if err != nil {
		return nil, nil, err
	}
	outputs, err := Generate(partition, ModuleBase, pin)
	return outputs, partition, err
}

// maxSourceBytes bounds one source document; the largest pinned one is under 3 MiB.
const maxSourceBytes = 64 << 20

// withFile runs read over the named file and reports Close failures too.
func withFile(path string, read func(io.Reader) error) (err error) {
	f, err := os.Open(path) // #nosec G304 -- the operator names the staged source tree via -sources
	if err != nil {
		return fmt.Errorf("%w (run scripts/download-ontology-sources.sh)", err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = cerr
		}
	}()
	if err := readBounded(f, maxSourceBytes, read); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

// readBounded runs read over at most limit bytes of r, refusing a longer source
// rather than reading part of it.
func readBounded(r io.Reader, limit int64, read func(io.Reader) error) error {
	bounded := &io.LimitedReader{R: r, N: limit + 1}
	err := read(bounded)
	if bounded.N == 0 {
		return fmt.Errorf("source is over %d bytes", limit)
	}
	return err
}

// readPin parses the .pin file the download script writes:
// "<ontology commit> <xmi release> <kerml sha256> <sysml sha256>".
func readPin(path string) (Sources, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the operator names the staged source tree via -sources
	if err != nil {
		return Sources{}, fmt.Errorf("%w (run scripts/download-ontology-sources.sh)", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 4 {
		return Sources{}, fmt.Errorf("%s: want 4 fields, got %d", path, len(fields))
	}
	return Sources{OntologyRepo: ontologyRepo, OntologyCommit: fields[0], XMIRelease: fields[1]}, nil
}
