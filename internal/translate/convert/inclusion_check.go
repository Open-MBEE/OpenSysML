package convert

import (
	"bytes"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// InclusionInput is how a Turtle or API JSON input that includes implied relationships is read:
// against the inclusion record that came with it, and analyzed again where the record does not vouch for it.
type InclusionInput struct {
	// Record is the inclusion record that came with the input (export.InclusionRecord); nil when none did.
	Record []byte
	// Unread is why a record that came with the input could not be read; it makes the input unverified.
	Unread error
	// Refuse fails the conversion of an input whose record is missing or stale (*UnverifiedInclusionError)
	// instead of analyzing the model again.
	Refuse bool
	// Report receives what analyzing the model again found, once for an input its record does not vouch for.
	Report func(InclusionReport)
}

// InclusionReport is what reading an input whose record does not vouch for it found.
type InclusionReport struct {
	// Unverified is why: export.ErrNoInclusionRecord, an *export.InclusionMismatchError, or the record's read error.
	Unverified error
	// Differences is how the implied relationships the input includes differ from those the model, analyzed
	// again, implies; Unrecomputed is why the model could not be analyzed again, and then Differences is empty.
	Differences  export.InclusionDifferences
	Unrecomputed error
}

// UnverifiedInclusionError refuses an input including implied relationships whose record is missing or stale.
type UnverifiedInclusionError struct {
	Name   string
	Reason error
}

func (e *UnverifiedInclusionError) Error() string {
	return fmt.Sprintf("%s includes implied relationships that are not verified: %v", e.Name, e.Reason)
}

func (e *UnverifiedInclusionError) Unwrap() error { return e.Reason }

// checkInclusion reads graph, the input data parsed, as opts.Inclusion says when it includes implied relationships.
func (opts Options) checkInclusion(name string, data []byte, graph *rdf.Graph, from Format) error {
	in := opts.Inclusion
	if in == nil || !export.StatesImplied(graph) {
		return nil
	}
	reason := opts.unverifiedInclusion(data, from)
	if reason == nil {
		return nil
	}
	if in.Refuse {
		return &UnverifiedInclusionError{Name: name, Reason: reason}
	}
	if in.Report != nil {
		report := InclusionReport{Unverified: reason}
		report.Differences, report.Unrecomputed = recomputeInclusion(name, data, graph, from)
		in.Report(report)
	}
	return nil
}

// unverifiedInclusion is why the record that came with data does not vouch for it, or nil when it does.
func (opts Options) unverifiedInclusion(data []byte, from Format) error {
	if opts.Inclusion.Unread != nil {
		return opts.Inclusion.Unread
	}
	if opts.Inclusion.Record == nil {
		return export.ErrNoInclusionRecord
	}
	record, err := export.ParseInclusionRecord(opts.Inclusion.Record)
	if err != nil {
		return err
	}
	return record.Current(data, from.String(), export.InclusionReader{Tool: opts.Tool, ToolVersion: opts.ToolVersion})
}

// recomputeInclusion analyzes the model data states again, through the notation, and compares the implied
// relationships it then includes with those data includes.
func recomputeInclusion(name string, data []byte, graph *rdf.Graph, from Format) (export.InclusionDifferences, error) {
	var none export.InclusionDifferences
	stated, err := export.ReadInclusion(data, from.String())
	if err != nil {
		return none, err
	}
	// The written model is taken out here: the reader leaves an unmarked writer's implied relationships in.
	written, err := export.WrittenModel(graph)
	if err != nil {
		return none, err
	}
	// The notation is read back in the grammar it is written in: KerML does not imply what SysML does.
	notation, language, err := export.ToNotation(written, nil)
	if err != nil {
		return none, err
	}
	// The input does not say which form its ids are in: the one its written model reads back in is it.
	var closest *export.InclusionDifferences
	for _, form := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
		opts := Options{ID: form, IncludeImplied: true}
		graph, _, err := sysmlToGraph(name+"."+language, notation, opts, from == FormatTurtle)
		if err != nil {
			return none, err
		}
		var again bytes.Buffer
		if err := FromGraphTo(&again, graph, from, opts); err != nil {
			return none, err
		}
		recomputed, err := export.ReadInclusion(again.Bytes(), from.String())
		if err != nil {
			return none, err
		}
		differences := stated.Differences(recomputed)
		if recomputed.ModelDigest == stated.ModelDigest {
			return differences, nil
		}
		if closest == nil || differences.Count() < closest.Count() {
			closest = &differences
		}
	}
	return *closest, nil
}
