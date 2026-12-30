package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/editorconfig"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// applyEditorConfig sets the layout a notation → notation conversion of input
// writes from the .editorconfig files above it; standard input is laid out as
// a file in the working directory would be. A -keep-line-breaks on the command
// line outranks the files' sysml_keep_line_breaks.
func applyEditorConfig(input string, opts *convert.Options) error {
	path := input
	if project.IsStdin(input) {
		path = "stdin.sysml"
	}
	settings, err := editorconfig.For(path)
	if err != nil {
		return fmt.Errorf("reading the %s for %s: %w", editorconfig.FileName, inputLabel(input), err)
	}
	if settings.KeepLineBreaks != nil && !flagGiven("keep-line-breaks") {
		opts.KeepLineBreaks = *settings.KeepLineBreaks
	}
	opts.Layout = settings.Apply(opts.Layout)
	return nil
}

// checkFormat is `-convert sysml -check`: it names, one per line on stdout,
// each file whose text differs from what the conversion would write, and
// writes no file. The status is 1 when it named one.
func checkFormat(files []string, to convert.Format) (int, error) {
	if to != convert.FormatSysML {
		return 0, errors.New("-check applies to -convert sysml or kerml of a model in that notation")
	}
	if outputPath != "" {
		return 0, errors.New("-check writes nothing; drop -o")
	}
	if len(modelChecks.records) > 0 || len(dataImports) > 0 {
		return 0, errors.New("-check compares a file with its own conversion; drop -import and the recording flags")
	}
	if len(files) == 0 {
		return 0, errors.New("no model to check; name the files, as `sysml -convert sysml -check model.sysml`")
	}
	status := exitHolds
	for _, input := range files {
		from, err := resolveFormat(fromFormat, input)
		if err != nil {
			return 0, err
		}
		if from != convert.FormatSysML {
			return 0, fmt.Errorf("-check applies to a model in the notation; %s is %s", inputLabel(input), from)
		}
		name, data, err := project.ReadFile(input)
		if err != nil {
			return 0, err
		}
		opts, err := convertOptions(from, to)
		if err != nil {
			return 0, err
		}
		if err := applyEditorConfig(input, &opts); err != nil {
			return 0, err
		}
		want, err := convert.ConvertWith(name, data, from, to, opts)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", inputLabel(input), err)
		}
		if !bytes.Equal(want, data) {
			fmt.Fprintln(os.Stdout, filepath.ToSlash(inputLabel(input)))
			status = exitFailed
		}
	}
	return status, nil
}
