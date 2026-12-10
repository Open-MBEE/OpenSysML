package derived

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/tools/oracle/baseline"
)

// CommittedInputs digests each file of the inputs this repository owns, one line per file, so two
// branches editing different models move different lines; pinned inputs stay in the provenance.
const CommittedInputs = "internal/semantic/metamodel/derived_census_inputs.tsv"

const inputsHeader = "# input\tfile\tdigest"

// inputFile is one file of an input this repository owns, File relative to the input's directory.
type inputFile struct {
	Input  string
	File   string
	Digest string
}

func (f inputFile) key() string { return f.Input + "\t" + f.File }

// digestInput digests each of an input's files, in the order given.
func digestInput(name, dir string, files []string) ([]inputFile, error) {
	out := make([]inputFile, 0, len(files))
	for _, file := range files {
		digest, err := baseline.DigestFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			return nil, fmt.Errorf("digest %s: %w", file, err)
		}
		out = append(out, inputFile{Input: name, File: file, Digest: digest})
	}
	return out, nil
}

// encodeInputs writes the files in the run's order: the provenance's inputs, each one's files sorted.
func encodeInputs(files []inputFile) []byte {
	var b strings.Builder
	b.WriteString(inputsHeader + "\n")
	for _, file := range files {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", file.Input, file.File, file.Digest)
	}
	return []byte(b.String())
}

// decodeInputs reads the committed file; a line a merge left in conflict or doubled is refused.
func decodeInputs(content []byte) ([]inputFile, error) {
	var out []inputFile
	seen := make(map[string]bool)
	for number, line := range strings.Split(string(content), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			return nil, fmt.Errorf("%s:%d: want an input, a file and a digest, got %q", CommittedInputs, number+1, line)
		}
		file := inputFile{Input: fields[0], File: fields[1], Digest: fields[2]}
		if seen[file.key()] {
			return nil, fmt.Errorf("%s:%d: %s %s is recorded twice", CommittedInputs, number+1, file.Input, file.File)
		}
		seen[file.key()] = true
		out = append(out, file)
	}
	return out, nil
}

// readInputs reads the inputs file beside a committed baseline header.
func readInputs(committed string) ([]inputFile, error) {
	content, err := os.ReadFile(inputsPath(committed)) // #nosec G304 -- the committed inputs beside the baseline
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", inputsPath(committed), err)
	}
	return decodeInputs(content)
}

// inputsPath names the inputs file beside a committed baseline header.
func inputsPath(committed string) string {
	return filepath.Join(filepath.Dir(committed), filepath.Base(filepath.FromSlash(CommittedInputs)))
}

// inputMismatches names each file of our inputs whose recorded digest is not the checkout's: one
// edited, added or removed since the pilot's column was exported over it.
func inputMismatches(recorded, current []inputFile) []baseline.Mismatch {
	const absent = "absent"
	field := func(f inputFile) string { return "inputs[" + f.Input + "].files[" + f.File + "]" }
	was := make(map[string]string, len(recorded))
	for _, file := range recorded {
		was[file.key()] = file.Digest
	}
	var out []baseline.Mismatch
	for _, file := range current {
		digest, ok := was[file.key()]
		if !ok {
			digest = absent
		}
		if digest != file.Digest {
			out = append(out, baseline.Mismatch{Field: field(file), Recorded: digest, Current: file.Digest, Cause: baseline.CauseOurs})
		}
		delete(was, file.key())
	}
	for _, file := range recorded {
		if _, removed := was[file.key()]; removed {
			out = append(out, baseline.Mismatch{Field: field(file), Recorded: file.Digest, Current: absent, Cause: baseline.CauseOurs})
		}
	}
	return out
}

// inputsCurrent holds the recorded files of our inputs to the checkout's.
func inputsCurrent(recorded, current []inputFile) error {
	if mismatches := inputMismatches(recorded, current); len(mismatches) > 0 {
		return fmt.Errorf("%s", baseline.Explain(CommittedInputs, refreshCommand, mismatches))
	}
	return nil
}
