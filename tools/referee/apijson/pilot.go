package apijson

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/tools/oracle/exporter"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/subprocess"
)

// pilotExport is one corpus root exported through the pinned pilot.
type pilotExport struct {
	Elements []*element
	// Failed names the files the pilot read or exported with an exception.
	Failed []string
	// Library counts the standard-library elements the pilot wrote, which this
	// repository's writer never does; each file that refers to one writes it again.
	Library int
	// LibraryKeys maps those elements' normative ids to the bridge's keys, so a
	// reference of ours to a library element by the same id is keyed alike.
	LibraryKeys idKeys
	// Duplicates counts the identical copies dropped; Ambiguous the elements two
	// of which share a key but differ; Shared names the first such keys.
	Duplicates int
	Ambiguous  int
	Shared     []string
	// Unkeyable counts the elements the bridge's key table does not address,
	// Unkeyed per metaclass.
	Unkeyable int
	Unkeyed   map[string]int
	// Files keeps the pilot's share of each file's summary: its failure, library
	// elements and diagnostics.
	Files map[string]*FileSummary
	// Log keeps the launcher's diagnostics for the text report.
	Log string
}

// file is the pilot's share of one source file's summary.
func (p *pilotExport) file(name string) *FileSummary {
	if p.Files == nil {
		p.Files = make(map[string]*FileSummary)
	}
	summary := p.Files[name]
	if summary == nil {
		summary = &FileSummary{}
		p.Files[name] = summary
	}
	return summary
}

// pilotDocument is what the bridge writes per input file.
type pilotDocument struct {
	File     string `json:"file"`
	Elements []struct {
		Payload map[string]any `json:"payload"`
	} `json:"elements"`
	Keys idKeys `json:"keys"`
}

// readPilotDocument decodes one bridge document and spells its keys unquoted
// (see canonicalKey).
func readPilotDocument(content []byte) (pilotDocument, error) {
	var document pilotDocument
	if err := json.Unmarshal(content, &document); err != nil {
		return pilotDocument{}, err
	}
	for id, key := range document.Keys {
		document.Keys[id] = canonicalKey(key)
	}
	return document, nil
}

// pilotArgs spells the bridge's command line: the pinned standard library is
// the launcher's, every extra library directory is named explicitly, then the
// root's files.
func pilotArgs(dir, out string, libraries, files []string) []string {
	args := []string{"--root", dir, "--out", out}
	for _, library := range libraries {
		args = append(args, "--extension-library", library)
	}
	for _, rel := range files {
		args = append(args, filepath.Join(dir, filepath.FromSlash(rel)))
	}
	return args
}

// runPilot exports one root's files in one pilot process, so the pilot
// resolves cross-file imports the way it resolves ours, then reads the per-file
// documents it wrote.
func runPilot(launcher, dir string, libraries, files []string, timeout time.Duration) (*pilotExport, error) {
	out, err := os.MkdirTemp("", toolName+"-pilot-*")
	if err != nil {
		return nil, fmt.Errorf("create pilot output: %w", err)
	}
	defer os.RemoveAll(out)
	run, err := launchPilot(launcher, dir, out, libraries, files, timeout)
	if err != nil {
		return nil, err
	}
	return readPilot(dir, out, files, run)
}

// pilotRun is what one launcher run left beside the documents it wrote.
type pilotRun struct {
	Status int    `json:"status"`
	Stderr string `json:"stderr"`
}

// maxPilotStderr bounds what one launcher run may write to standard error.
const maxPilotStderr = 64 << 20

// launchPilot runs the launcher over dir's files, writing the bridge's documents under out.
func launchPilot(launcher, dir, out string, libraries, files []string, timeout time.Duration) (pilotRun, error) {
	args := pilotArgs(dir, out, libraries, files)
	ctx, cancel := subprocess.Timeout(context.Background(), timeout)
	defer cancel()
	// #nosec G204 -- launcher is an explicit CLI override or repo-local artifact.
	command := exec.CommandContext(ctx, launcher, args...)
	subprocess.Group(command)
	command.WaitDelay = subprocess.WaitDelay
	stderr := subprocess.Stream(maxPilotStderr, cancel)
	command.Stdout, command.Stderr = os.Stdout, stderr
	runErr := command.Run()
	if stderr.Over() {
		return pilotRun{}, fmt.Errorf("pilot export of %s wrote more than %d bytes to standard error", dir, maxPilotStderr)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return pilotRun{}, fmt.Errorf("pilot export of %s exceeded %s", dir, timeout)
	}
	if ctx.Err() != nil {
		return pilotRun{}, fmt.Errorf("pilot export of %s: %w", dir, subprocess.ErrInterrupted)
	}
	status, err := exporter.Status(dir, runErr, string(stderr.Bytes()))
	if err != nil {
		return pilotRun{}, err
	}
	return pilotRun{Status: status, Stderr: string(stderr.Bytes())}, nil
}

// readPilot keys the documents a run wrote under out for dir's files.
func readPilot(dir, out string, files []string, run pilotRun) (*pilotExport, error) {
	status := run.Status
	result := &pilotExport{Log: pilotLog(run.Stderr), Unkeyed: make(map[string]int)}
	written := 0
	unique := newDeduplicator()
	for _, rel := range files {
		path := filepath.Join(out, filepath.FromSlash(rel)+".json")
		content, err := os.ReadFile(path) // #nosec G304 -- the bridge wrote it under the output directory we named
		if err != nil {
			if os.IsNotExist(err) {
				result.Failed = append(result.Failed, rel)
				result.file(rel).PilotFailed = true
				continue
			}
			return nil, fmt.Errorf("read pilot export %s: %w", rel, err)
		}
		document, err := readPilotDocument(content)
		if err != nil {
			return nil, fmt.Errorf("parse pilot export %s: %w", rel, err)
		}
		written++
		unique.add(keyPilot(document, result))
	}
	if err := exporter.Wrote(dir, status, written, len(files)); err != nil {
		return nil, err
	}
	var duplicates, ambiguous map[string]int
	result.Elements, duplicates, ambiguous, result.Shared = unique.result()
	for file, count := range duplicates {
		result.Duplicates += count
		result.file(file).DuplicateElements.Pilot += count
	}
	for file, count := range ambiguous {
		result.Ambiguous += count
		result.file(file).AmbiguousKeys.Pilot += count
	}
	return result, nil
}

// pilotLog keeps the bridge's per-file diagnostics and drops the logging
// framework's start-up noise.
func pilotLog(stderr string) string {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "log4j:") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// keyPilot turns one bridge document into keyed elements: the bridge's key
// table addresses every element and reference it wrote, library ones included.
func keyPilot(document pilotDocument, result *pilotExport) []*element {
	elements := make([]*element, 0, len(document.Elements))
	written := make(map[string]bool, len(document.Elements))
	for _, item := range document.Elements {
		if id, _ := item.Payload["@id"].(string); item.Payload["isLibraryElement"] != true {
			written[id] = true
		}
	}
	// The bridge's table keys every element a file refers to, library elements it
	// does not write included; those keys serve our references to the same ids.
	for id, key := range document.Keys {
		if !written[id] && key != "" {
			if result.LibraryKeys == nil {
				result.LibraryKeys = make(idKeys)
			}
			result.LibraryKeys[id] = key
		}
	}
	for _, item := range document.Elements {
		payload := item.Payload
		id, _ := payload["@id"].(string)
		key := document.Keys[id]
		typ, _ := payload["@type"].(string)
		if payload["isLibraryElement"] == true {
			result.Library++
			result.file(document.File).PilotLibraryElements++
			continue
		}
		if key == "" {
			result.Unkeyable++
			result.file(document.File).UnkeyableElements.Pilot++
			result.Unkeyed[typ]++
			continue
		}
		e := &element{Key: key, Type: typ, File: document.File, Implied: payload["isImplied"] == true, Props: make(map[string]any, len(payload))}
		for property, value := range payload {
			if property == "@id" || property == "@type" {
				continue
			}
			e.Props[property] = normalizeValue(property, value, document.Keys)
		}
		elements = append(elements, e)
	}
	return elements
}

// ambiguousSamples is how many shared keys a side's report names.
const ambiguousSamples = 8

// dropAmbiguous keeps one of identical copies of an element and removes elements sharing a
// key with a different one; both are counted in their own files, the first shared keys named.
func dropAmbiguous(elements []*element) (kept []*element, duplicates, ambiguous map[string]int, shared []string) {
	d := newDeduplicator()
	d.add(elements)
	return d.result()
}

// deduplicator is dropAmbiguous over elements that arrive a document at a time, holding one
// copy of each: a root's files repeat one another's elements, which do not fit in memory together.
type deduplicator struct {
	first   map[string]*element
	order   []*element
	copies  map[string][]string // the files of a key's later copies
	differs map[string]bool
}

func newDeduplicator() *deduplicator {
	return &deduplicator{first: make(map[string]*element), copies: make(map[string][]string), differs: make(map[string]bool)}
}

func (d *deduplicator) add(elements []*element) {
	for _, e := range elements {
		first := d.first[e.Key]
		if first == nil {
			d.first[e.Key] = e
			d.order = append(d.order, e)
			continue
		}
		d.copies[e.Key] = append(d.copies[e.Key], e.File)
		if !d.differs[e.Key] && (e.Type != first.Type || !reflect.DeepEqual(e.Props, first.Props)) {
			d.differs[e.Key] = true
		}
	}
}

func (d *deduplicator) result() (kept []*element, duplicates, ambiguous map[string]int, shared []string) {
	duplicates, ambiguous = make(map[string]int), make(map[string]int)
	kept = make([]*element, 0, len(d.order))
	for _, e := range d.order {
		if !d.differs[e.Key] {
			for _, file := range d.copies[e.Key] {
				duplicates[file]++
			}
			kept = append(kept, e)
			continue
		}
		ambiguous[e.File]++
		for _, file := range d.copies[e.Key] {
			ambiguous[file]++
		}
		if len(shared) < ambiguousSamples {
			shared = append(shared, e.Key+" ("+e.File+")")
		}
	}
	return kept, duplicates, ambiguous, shared
}
