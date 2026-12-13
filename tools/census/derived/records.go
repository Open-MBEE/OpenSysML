package derived

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/baseline"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/cellmerge"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// CommittedRecords holds every root's rule counts, one line per rule and root, by
// root then rule, beside the header CommittedBaseline keeps; the totals are derived.
const CommittedRecords = "internal/semantic/metamodel/derived_census_records.tsv"

const recordsHeader = "# One line per served rule and corpus root, root by root; re-record with " + refreshCommand + "\n" +
	"# rule\troot\tours.carriers\tours.value\tours.empty\tours.notDerived\tpilot.carriers\tpilot.value\tpilot.empty\tpilot.notDerived\tpilot.nondeterministic\n"

// recordFields is a record's width: the rule, the root, our four counts and the pilot's five.
const recordFields = 11

// pilotField is the index of a record's first pilot count.
const pilotField = 6

// encodeRecords writes each root's rules in rule order, root after root under a line naming it, so
// two branches that move different roots' counts rewrite no neighbouring lines.
func encodeRecords(r *Report) []byte {
	var b bytes.Buffer
	b.WriteString(recordsHeader)
	for _, root := range r.Roots {
		if len(root.Rules) == 0 {
			continue
		}
		fmt.Fprintf(&b, "# %s\n", root.Name)
		for _, name := range slices.Sorted(maps.Keys(root.Rules)) {
			counts := root.Rules[name]
			fmt.Fprintf(&b, "%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", name, root.Name,
				counts.Ours.Carriers, counts.Ours.Value, counts.Ours.Empty, counts.Ours.NotDerived,
				counts.Pilot.Carriers, counts.Pilot.Value, counts.Pilot.Empty, counts.Pilot.NotDerived, counts.Pilot.Nondeterministic)
		}
	}
	return b.Bytes()
}

// decodeRecords fills the roots' rules from the records file.
func decodeRecords(data []byte, r *Report) error {
	roots := map[string]*RootReport{}
	for i := range r.Roots {
		r.Roots[i].Rules = map[string]RuleCounts{}
		roots[r.Roots[i].Name] = &r.Roots[i]
	}
	for number, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != recordFields {
			return fmt.Errorf("%s:%d: want %d tab-separated fields, got %d", CommittedRecords, number+1, recordFields, len(fields))
		}
		root, ok := roots[fields[1]]
		if !ok {
			return fmt.Errorf("%s:%d: root %q is not in %s", CommittedRecords, number+1, fields[1], CommittedBaseline)
		}
		var n [recordFields - 2]int
		for i := range n {
			v, err := strconv.Atoi(fields[2+i])
			if err != nil {
				return fmt.Errorf("%s:%d: field %d: %w", CommittedRecords, number+1, 3+i, err)
			}
			n[i] = v
		}
		root.Rules[fields[0]] = RuleCounts{Ours: Counts{Carriers: n[0], Value: n[1], Empty: n[2], NotDerived: n[3]},
			Pilot: Counts{Carriers: n[4], Value: n[5], Empty: n[6], NotDerived: n[7], Nondeterministic: n[8]}}
	}
	return nil
}

// headerView is the committed header: the report without the rules the records
// carry and the totals, summary and silent list the reader derives.
type headerView struct {
	Provenance baseline.Record `json:"provenance"`
	Structure  string          `json:"structure"`
	Policy     []string        `json:"policy"`
	Roots      []rootHeader    `json:"roots"`
}

// rootHeader is a RootReport without its rules.
type rootHeader struct {
	Name            string `json:"name"`
	Dir             string `json:"dir"`
	Files           int    `json:"files"`
	Rejected        int    `json:"rejected"`
	Elements        int    `json:"elements"`
	Implied         int    `json:"implied"`
	PilotElements   int    `json:"pilotElements"`
	PilotImplied    int    `json:"pilotImplied"`
	PilotDuplicates int    `json:"pilotDuplicates"`
	PilotFailed     int    `json:"pilotFailed"`
	// PilotRecords digests the root's pilot totals and its records' pilot columns, which a run reusing
	// them cannot re-measure; per root and record by record, so the merge driver merges two re-exports.
	PilotRecords string `json:"pilotRecords"`
}

func header(r *Report) headerView {
	h := headerView{Provenance: r.Provenance, Structure: r.Structure, Policy: r.Policy}
	for _, root := range r.Roots {
		h.Roots = append(h.Roots, rootHeader{
			Name: root.Name, Dir: root.Dir, Files: root.Files, Rejected: root.Rejected,
			Elements: root.Elements, Implied: root.Implied,
			PilotElements: root.PilotElements, PilotImplied: root.PilotImplied,
			PilotDuplicates: root.PilotDuplicates, PilotFailed: root.PilotFailed,
			PilotRecords: pilotRecordsDigest(root),
		})
	}
	return h
}

// pilotRecordsDigest digests a root's pilot totals and each of its records' rule and pilot counts. It is
// the XOR of the lines' digests, so the merge driver states two recordings' lines as base ^ ours ^ theirs.
func pilotRecordsDigest(root RootReport) string {
	var sum [sha256.Size]byte
	add := func(line string) {
		digest := sha256.Sum256([]byte(line))
		for i := range sum {
			sum[i] ^= digest[i]
		}
	}
	add(fmt.Sprintf("%s\t%d\t%d\t%d\t%d", root.Name, root.PilotElements, root.PilotImplied, root.PilotDuplicates, root.PilotFailed))
	for name, counts := range root.Rules {
		pilot := counts.Pilot
		add(fmt.Sprintf("%s\t%s\t%d\t%d\t%d\t%d\t%d", root.Name, name, pilot.Carriers, pilot.Value, pilot.Empty, pilot.NotDerived, pilot.Nondeterministic))
	}
	return cellmerge.SumScheme + hex.EncodeToString(sum[:])
}

// formerPilotRecordsDigest is the digest a baseline stated before SumScheme: one SHA-256 over the
// root's pilot totals and its records in rule order, which no merge restates.
func formerPilotRecordsDigest(root RootReport) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\t%d\t%d\t%d\t%d\n", root.Name, root.PilotElements, root.PilotImplied, root.PilotDuplicates, root.PilotFailed)
	for _, name := range slices.Sorted(maps.Keys(root.Rules)) {
		pilot := root.Rules[name].Pilot
		fmt.Fprintf(hash, "%s\t%d\t%d\t%d\t%d\t%d\n", name, pilot.Carriers, pilot.Value, pilot.Empty, pilot.NotDerived, pilot.Nondeterministic)
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}
