package export

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// ErrNoInclusionRecord is why an export including implied relationships that came without a record is unverified.
var ErrNoInclusionRecord = errors.New("no inclusion record came with it")

// InclusionReader is the program reading an export against its record; the zero value states no tool.
type InclusionReader struct {
	Tool, ToolVersion string
}

// Current checks that r vouches for exported as reader would include it: VerifyModel, then the library,
// the specifications and the tool of the run. A difference is an *InclusionMismatchError.
func (r *InclusionRecord) Current(exported []byte, format string, reader InclusionReader) error {
	if r.Format != format {
		return &InclusionMismatchError{What: "the form of the export", Recorded: r.Format, Found: format}
	}
	if err := r.VerifyModel(exported); err != nil {
		return err
	}
	checks := []struct{ what, recorded, found string }{
		{"the standard library", r.LibraryVersion, libs.Version()},
		{"the pilot release of the specifications", r.SpecificationTag, ontology.SourceTag},
	}
	for _, entry := range r.Relationships {
		for _, spec := range []semantics.Specification{semantics.KerML, semantics.SysML} {
			if entry.Specification == spec.String() {
				checks = append(checks, struct{ what, recorded, found string }{"the version of " + spec.String(), entry.SpecificationVersion, spec.Version()})
			}
		}
	}
	if reader.Tool != "" {
		checks = append(checks, struct{ what, recorded, found string }{
			"the tool", r.Tool + " " + r.ToolVersion, reader.Tool + " " + reader.ToolVersion,
		})
	}
	for _, check := range checks {
		if check.recorded != check.found {
			return &InclusionMismatchError{What: check.what, Recorded: check.recorded, Found: check.found}
		}
	}
	return nil
}

// Inclusion is what inclusion added to one export: the digest of the statements it added of each
// element, an added one or a written one that owns one, by IRI, beside the digest of the model as written.
type Inclusion struct {
	ModelDigest string
	Elements    map[string]string
}

// ReadInclusion reads what inclusion added to an export in format (ttl or api-json).
func ReadInclusion(exported []byte, format string) (*Inclusion, error) {
	parts, err := readIncludingExport(exported, format)
	if err != nil {
		return nil, err
	}
	return &Inclusion{ModelDigest: parts.model, Elements: parts.elements}, nil
}

// InclusionDifferences is how what inclusion added to an export differs from what the model implies
// when it is analyzed again, each list the IRIs of the elements the statements are of, in order.
type InclusionDifferences struct {
	// Missing are implied by the model and absent from the export, Unrequired in the export and not
	// implied by the model, Changed in both with different statements.
	Missing, Unrequired, Changed []string
}

// Empty reports that the export includes exactly what the model implies.
func (d InclusionDifferences) Empty() bool {
	return len(d.Missing) == 0 && len(d.Unrequired) == 0 && len(d.Changed) == 0
}

// Count is how many elements differ.
func (d InclusionDifferences) Count() int {
	return len(d.Missing) + len(d.Unrequired) + len(d.Changed)
}

// Lines is one line for each element that differs, saying how.
func (d InclusionDifferences) Lines() []string {
	var out []string
	for _, group := range []struct {
		how      string
		elements []string
	}{
		{"the model implies statements of it and the input makes none of them", d.Missing},
		{"the input includes statements of it and the model implies none", d.Unrequired},
		{"the input states it differently from what the model implies", d.Changed},
	} {
		for _, element := range group.elements {
			out = append(out, fmt.Sprintf("<%s>: %s", element, group.how))
		}
	}
	return out
}

// Differences compares what i, an export as read, includes with recomputed, the same model analyzed again.
func (i *Inclusion) Differences(recomputed *Inclusion) InclusionDifferences {
	var d InclusionDifferences
	for element, digest := range i.Elements {
		switch again, ok := recomputed.Elements[element]; {
		case !ok:
			d.Unrequired = append(d.Unrequired, element)
		case again != digest:
			d.Changed = append(d.Changed, element)
		}
	}
	for element := range recomputed.Elements {
		if _, ok := i.Elements[element]; !ok {
			d.Missing = append(d.Missing, element)
		}
	}
	slices.Sort(d.Missing)
	slices.Sort(d.Unrequired)
	slices.Sort(d.Changed)
	return d
}
