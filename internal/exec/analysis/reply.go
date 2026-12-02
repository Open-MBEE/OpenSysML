package analysis

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// ReplyFormat is how a tool's reply is read once the process has run.
type ReplyFormat string

const (
	// ReplyObject is the protocol's one JSON object, the default.
	ReplyObject ReplyFormat = "object"
	// ReplyJSON reads each output by an RFC 6901 pointer into one JSON value.
	ReplyJSON ReplyFormat = "json"
	// ReplyCSV reads each output as a cell of a CSV record.
	ReplyCSV ReplyFormat = "csv"
	// ReplyLines reads each output as the value of a `key = value` line or a regex group.
	ReplyLines ReplyFormat = "lines"
	// ReplyExitCode is the process's exit status as the one output.
	ReplyExitCode ReplyFormat = "exitcode"
)

// Reply is a tool entry's `reply` block: where the reply is read from and where each output
// is found in it. Absent, or `format: "object"`, the reply is the protocol's JSON object.
type Reply struct {
	// Format names how the reply is read; empty reads the `object` protocol.
	Format ReplyFormat `json:"format,omitempty"`
	// Source is `stdout` or `file:<template>`; the template may name {outputDir} alone.
	Source string `json:"source,omitempty"`
	// Outputs maps each tool variable to the selector finding its value; required for
	// every format but `object`.
	Outputs map[string]*ReplyOutput `json:"outputs,omitempty"`
	// Header is whether the first CSV record names the columns; default true.
	Header *bool `json:"header,omitempty"`
	// Delimiter is the CSV field separator, one rune; default a comma.
	Delimiter string `json:"delimiter,omitempty"`
	// Regex is an RE2 expression whose named groups are the `lines` outputs.
	Regex string `json:"regex,omitempty"`
	// Success are the `exitcode` statuses that render true; default [0].
	Success []int `json:"success,omitempty"`
	// ErrorPath is a `json` pointer to the tool's own refusal message.
	ErrorPath string `json:"errorPath,omitempty"`
	// ErrorColumn is the `csv` column holding the same.
	ErrorColumn *Column `json:"errorColumn,omitempty"`
	// ErrorKey is the `lines` key holding the same.
	ErrorKey string `json:"errorKey,omitempty"`

	// compiled holds what checkReply parsed once the block was accepted.
	compiled *compiledReply
}

// compiledReply is the block's selectors, parsed at manifest load.
type compiledReply struct {
	source       template
	header       bool
	delimiter    rune
	regex        *regexp.Regexp
	success      map[int]bool
	errorPath    pointer
	paths        map[string]pointer
	unitPaths    map[string]pointer
	exitVariable string
}

// ReplyOutput is one output's selector; which fields are read depends on the format.
type ReplyOutput struct {
	// Path is the `json` RFC 6901 pointer to the value; the empty pointer names the document.
	Path *string `json:"path,omitempty"`
	// Column is the `csv` column: a header name or a zero-based index.
	Column *Column `json:"column,omitempty"`
	// Row selects among the CSV data records: `first`, `last` or a zero-based index.
	Row *Row `json:"row,omitempty"`
	// Key is the `lines` key; default the variable's name.
	Key string `json:"key,omitempty"`
	// Type is what the text is read as; default `number` (`exitcode`: `boolean`).
	Type ValueType `json:"type,omitempty"`
	// Unit is the value's unit as a fixed expression.
	Unit string `json:"unit,omitempty"`
	// UnitPath is a `json` pointer to a string holding the unit.
	UnitPath string `json:"unitPath,omitempty"`
	// UnitColumn is the `csv` column holding the unit, read from the same row.
	UnitColumn *Column `json:"unitColumn,omitempty"`
}

// ValueType is what an output's text is read as.
type ValueType string

const (
	// TypeNumber is an Integer when the text is one, else a finite Real.
	TypeNumber ValueType = "number"
	// TypeInteger is an Integer alone.
	TypeInteger ValueType = "integer"
	// TypeReal is a finite Real, an integer literal included.
	TypeReal ValueType = "real"
	// TypeBoolean is `true`/`false`, case-insensitive.
	TypeBoolean ValueType = "boolean"
	// TypeString is the text as written.
	TypeString ValueType = "string"
)

// Column is a CSV column: a header name, or a zero-based index as a JSON integer.
type Column struct {
	Name    string
	Index   int
	ByIndex bool
}

// UnmarshalJSON reads a name or a zero-based index; a negative index, a fraction, a
// boolean or null is malformed.
func (c *Column) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		*c = Column{Name: name}
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("column %s is not a name or a zero-based index", strings.TrimSpace(string(data)))
	}
	i, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || i < 0 || i > math.MaxInt {
		return fmt.Errorf("column %s is not a name or a zero-based index", n.String())
	}
	*c = Column{Index: int(i), ByIndex: true}
	return nil
}

// MarshalJSON writes the column as it is read.
func (c Column) MarshalJSON() ([]byte, error) {
	if c.ByIndex {
		return json.Marshal(c.Index)
	}
	return json.Marshal(c.Name)
}

// String spells the column for an error: the name, or the index.
func (c Column) String() string {
	if c.ByIndex {
		return strconv.Itoa(c.Index)
	}
	return c.Name
}

// RowKind is which data records a row selector picks.
type RowKind int

const (
	// RowFirst is the first data record.
	RowFirst RowKind = iota
	// RowLast is the final one, the default.
	RowLast
	// RowIndex is the zero-based nth.
	RowIndex
	// RowAll is every data record in order; the output is a sequence of them.
	RowAll
)

// Row selects among the CSV data records.
type Row struct {
	Kind  RowKind
	Index int
}

// UnmarshalJSON reads `first`, `last`, `all` or a zero-based index.
func (r *Row) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		switch name {
		case "first":
			*r = Row{Kind: RowFirst}
		case "last":
			*r = Row{Kind: RowLast}
		case "all":
			*r = Row{Kind: RowAll}
		default:
			return fmt.Errorf("row %q is not one of first, last and all, or a zero-based index", name)
		}
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("row %s is not one of first, last and all, or a zero-based index", strings.TrimSpace(string(data)))
	}
	i, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || i < 0 || i > math.MaxInt {
		return fmt.Errorf("row %s is not one of first, last and all, or a zero-based index", n.String())
	}
	*r = Row{Kind: RowIndex, Index: int(i)}
	return nil
}

// MarshalJSON writes the row as it is read: a name, or the index as a JSON integer.
func (r Row) MarshalJSON() ([]byte, error) {
	if r.Kind == RowIndex {
		return json.Marshal(r.Index)
	}
	return json.Marshal(r.String())
}

// String spells the row for an error.
func (r Row) String() string {
	switch r.Kind {
	case RowFirst:
		return "first"
	case RowLast:
		return "last"
	case RowAll:
		return "all"
	}
	return strconv.Itoa(r.Index)
}

// pointer is a parsed RFC 6901 JSON pointer: the tokens between the slashes, unescaped.
type pointer []string

// parsePointer reads an RFC 6901 pointer: the empty string is the whole document, else a
// `/`-separated list of tokens where `~1` spells `/` and `~0` spells `~`.
func parsePointer(text string) (pointer, error) {
	if text == "" {
		return pointer{}, nil
	}
	if !strings.HasPrefix(text, "/") {
		return nil, fmt.Errorf("pointer %q does not start with /", text)
	}
	var p pointer
	for _, token := range strings.Split(text[1:], "/") {
		var unescaped strings.Builder
		for i := 0; i < len(token); i++ {
			if token[i] == '~' {
				if i+1 >= len(token) || (token[i+1] != '0' && token[i+1] != '1') {
					return nil, fmt.Errorf("pointer %q: ~ is escaped only as ~0 and ~1", text)
				}
				unescaped.WriteByte(map[byte]byte{'0': '~', '1': '/'}[token[i+1]])
				i++
				continue
			}
			unescaped.WriteByte(token[i])
		}
		p = append(p, unescaped.String())
	}
	return p, nil
}

// String spells the pointer as it was written, for an error.
func (p pointer) String() string {
	var b strings.Builder
	for _, token := range p {
		b.WriteByte('/')
		b.WriteString(strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1"))
	}
	return b.String()
}

// resolve walks doc — the output of a decoder with UseNumber — by the tokens: a map member
// by key, an array by a decimal index; false where the walk cannot continue.
func (p pointer) resolve(doc any) (any, bool) {
	held := doc
	for _, token := range p {
		switch node := held.(type) {
		case map[string]any:
			v, ok := node[token]
			if !ok {
				return nil, false
			}
			held = v
		case []any:
			i, ok := arrayIndex(token, len(node))
			if !ok {
				return nil, false
			}
			held = node[i]
		default:
			return nil, false
		}
	}
	return held, true
}

// arrayIndex is the token as an index into an array of size n: a decimal integer without
// sign or leading zeros, in range.
func arrayIndex(token string, n int) (int, bool) {
	if token == "" || (len(token) > 1 && token[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return 0, false
		}
	}
	i, err := strconv.Atoi(token)
	if err != nil || i >= n {
		return 0, false
	}
	return i, true
}

// checkReply validates an entry's reply block once its invocation's templates are parsed:
// defaults are filled, every member is checked against its format's admission, and the
// selectors that can be parsed at load — pointers, the regex, the source template — are.
func checkReply(entry *ToolEntry) error {
	r := entry.Reply
	if r == nil {
		return nil
	}
	compiled := &compiledReply{header: true, delimiter: ',', success: map[int]bool{0: true},
		paths: make(map[string]pointer), unitPaths: make(map[string]pointer)}
	format := r.Format
	if format == "" {
		format = ReplyObject
	}
	switch format {
	case ReplyObject, ReplyJSON, ReplyCSV, ReplyLines, ReplyExitCode:
	default:
		return fmt.Errorf("reply.format %q is not one of object, json, csv, lines and exitcode", r.Format)
	}
	if format == ReplyExitCode && r.Source != "" {
		return fmt.Errorf("reply.source %q is not read under exitcode", r.Source)
	}
	if err := checkReplySource(entry, compiled); err != nil {
		return err
	}
	if format == ReplyObject {
		if err := checkReplyObject(r); err != nil {
			return err
		}
		r.Format = format
		r.compiled = compiled
		return nil
	}
	if len(r.Outputs) == 0 {
		return fmt.Errorf("reply.outputs is required under format %s", format)
	}
	var unknown []string
	for variable := range r.Outputs {
		if !entry.Accepts(variable) {
			unknown = append(unknown, variable)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("reply.outputs names %q, which variables does not list", unknown[0])
	}
	for _, field := range []struct {
		name  string
		set   bool
		admit ReplyFormat
	}{
		{"header", r.Header != nil, ReplyCSV},
		{"delimiter", r.Delimiter != "", ReplyCSV},
		{"regex", r.Regex != "", ReplyLines},
		{"success", r.Success != nil, ReplyExitCode},
		{"errorPath", r.ErrorPath != "", ReplyJSON},
		{"errorColumn", r.ErrorColumn != nil, ReplyCSV},
		{"errorKey", r.ErrorKey != "", ReplyLines},
	} {
		if field.set && field.admit != format {
			return fmt.Errorf("reply.%s is not a %s member", field.name, format)
		}
	}
	for _, name := range entry.Variables {
		o, ok := r.Outputs[name]
		if !ok {
			continue
		}
		if o == nil {
			return fmt.Errorf("reply.outputs.%s is null", name)
		}
		if err := checkReplyOutput(format, name, o); err != nil {
			return err
		}
	}
	var err error
	switch format {
	case ReplyJSON:
		err = checkReplyJSON(r, entry.Variables, compiled)
	case ReplyCSV:
		err = checkReplyCSV(r, entry.Variables, compiled)
	case ReplyLines:
		err = checkReplyLines(r, entry.Variables, compiled)
	case ReplyExitCode:
		err = checkReplyExitCode(r, entry.Variables, compiled)
	}
	if err != nil {
		return err
	}
	r.Format = format
	r.compiled = compiled
	return nil
}

// checkReplySource parses a `file:` source's template: {outputDir} is the one placeholder
// admitted, and the entry's invocation must hand the directory to the tool.
func checkReplySource(entry *ToolEntry, compiled *compiledReply) error {
	r := entry.Reply
	if r.Source == "" || r.Source == "stdout" {
		return nil
	}
	text, isFile := strings.CutPrefix(r.Source, "file:")
	if !isFile {
		return fmt.Errorf("reply.source %q is not stdout or file:<template>", r.Source)
	}
	if text == "" {
		return errors.New("reply.source names no file after the file: prefix")
	}
	t, err := parseTemplate(text)
	if err != nil {
		return fmt.Errorf("reply.source: %v", err)
	}
	for _, s := range t {
		if s.hole != nil && s.hole.name != holeOutputDir {
			return fmt.Errorf("reply.source admits {outputDir} and no other placeholder, got {%s}", s.hole.name)
		}
	}
	if !t.uses(holeOutputDir) {
		return fmt.Errorf("reply.source %q does not use {outputDir}, which alone says where the tool wrote", r.Source)
	}
	if entry.Invocation == nil || entry.Invocation.compiled == nil || !entry.Invocation.compiled.outputDir {
		return errors.New("reply.source names {outputDir} but no invocation template hands it to the tool")
	}
	if f := entry.Invocation.InputFile; f != nil {
		rendered, err := t.render(scope{outputDir: "D"})
		if err == nil && filepath.Clean(rendered) == filepath.Clean(filepath.Join("D", f.Name)) {
			return fmt.Errorf("reply.source %q is the invocation's inputFile, which the tool did not write", r.Source)
		}
	}
	compiled.source = t
	return nil
}

// checkReplyObject refuses every member but source under the object protocol.
func checkReplyObject(r *Reply) error {
	for _, field := range []struct {
		name string
		set  bool
	}{
		{"outputs", r.Outputs != nil},
		{"header", r.Header != nil},
		{"delimiter", r.Delimiter != ""},
		{"regex", r.Regex != ""},
		{"success", r.Success != nil},
		{"errorPath", r.ErrorPath != ""},
		{"errorColumn", r.ErrorColumn != nil},
		{"errorKey", r.ErrorKey != ""},
	} {
		if field.set {
			return fmt.Errorf("reply.%s is not an object member", field.name)
		}
	}
	return nil
}

// checkReplyOutput checks one output's members against the format's admission and fills
// its defaults.
func checkReplyOutput(format ReplyFormat, variable string, o *ReplyOutput) error {
	if o.Type == "" {
		o.Type = TypeNumber
		if format == ReplyExitCode {
			o.Type = TypeBoolean
		}
	}
	switch o.Type {
	case TypeNumber, TypeInteger, TypeReal, TypeBoolean, TypeString:
	default:
		return fmt.Errorf("reply.outputs.%s.type %q is not one of number, integer, real, boolean and string", variable, o.Type)
	}
	for _, field := range []struct {
		name  string
		set   bool
		admit ReplyFormat
	}{
		{"path", o.Path != nil, ReplyJSON},
		{"column", o.Column != nil, ReplyCSV},
		{"row", o.Row != nil, ReplyCSV},
		{"key", o.Key != "", ReplyLines},
		{"unitPath", o.UnitPath != "", ReplyJSON},
		{"unitColumn", o.UnitColumn != nil, ReplyCSV},
	} {
		if field.set && field.admit != format {
			return fmt.Errorf("reply.outputs.%s.%s is not a %s member", variable, field.name, format)
		}
	}
	if format == ReplyExitCode {
		if o.Unit != "" {
			return fmt.Errorf("reply.outputs.%s.unit is not a %s member", variable, format)
		}
		if o.Type != TypeBoolean && o.Type != TypeInteger {
			return fmt.Errorf("reply.outputs.%s.type %q is not one of boolean and integer under exitcode", variable, o.Type)
		}
		return nil
	}
	if o.Unit != "" && (o.UnitPath != "" || o.UnitColumn != nil) {
		return fmt.Errorf("reply.outputs.%s names both unit and a unit selector", variable)
	}
	if o.Type == TypeBoolean || o.Type == TypeString {
		if o.Unit != "" || o.UnitPath != "" || o.UnitColumn != nil {
			return fmt.Errorf("reply.outputs.%s: a %s has no unit", variable, o.Type)
		}
	}
	switch format {
	case ReplyJSON:
		if o.Path == nil {
			return fmt.Errorf("reply.outputs.%s needs a path", variable)
		}
	case ReplyCSV:
		if o.Column == nil {
			return fmt.Errorf("reply.outputs.%s needs a column", variable)
		}
		if o.Row == nil {
			o.Row = &Row{Kind: RowLast}
		}
	}
	return nil
}

// checkReplyJSON parses the pointers: each output's path and unitPath, and errorPath.
func checkReplyJSON(r *Reply, variables []string, compiled *compiledReply) error {
	for _, variable := range r.outputsOrdered(variables) {
		o := r.Outputs[variable]
		p, err := parsePointer(*o.Path)
		if err != nil {
			return fmt.Errorf("reply.outputs.%s.path: %v", variable, err)
		}
		compiled.paths[variable] = p
		if o.UnitPath != "" {
			p, err := parsePointer(o.UnitPath)
			if err != nil {
				return fmt.Errorf("reply.outputs.%s.unitPath: %v", variable, err)
			}
			compiled.unitPaths[variable] = p
		}
	}
	if r.ErrorPath != "" {
		p, err := parsePointer(r.ErrorPath)
		if err != nil {
			return fmt.Errorf("reply.errorPath: %v", err)
		}
		compiled.errorPath = p
		for _, variable := range r.outputsOrdered(variables) {
			if slices.Equal(p, compiled.paths[variable]) {
				return fmt.Errorf("reply.errorPath %s is also reply.outputs.%s's path", r.ErrorPath, variable)
			}
			if slices.Equal(p, compiled.unitPaths[variable]) {
				return fmt.Errorf("reply.errorPath %s is also reply.outputs.%s's unitPath", r.ErrorPath, variable)
			}
		}
	}
	return nil
}

// checkReplyCSV checks the delimiter and that a name column is used only with a header.
func checkReplyCSV(r *Reply, variables []string, compiled *compiledReply) error {
	if r.Header != nil {
		compiled.header = *r.Header
	}
	if r.Delimiter != "" {
		d, size := utf8.DecodeRuneInString(r.Delimiter)
		if size != len(r.Delimiter) || !validDelimiter(d) {
			return fmt.Errorf("reply.delimiter %q is not a single valid delimiter", r.Delimiter)
		}
		compiled.delimiter = d
	}
	if !compiled.header {
		for _, variable := range r.outputsOrdered(variables) {
			o := r.Outputs[variable]
			if o.Column != nil && !o.Column.ByIndex {
				return fmt.Errorf("reply.outputs.%s.column %q names a column but header is false", variable, o.Column.Name)
			}
			if o.UnitColumn != nil && !o.UnitColumn.ByIndex {
				return fmt.Errorf("reply.outputs.%s.unitColumn %q names a column but header is false", variable, o.UnitColumn.Name)
			}
		}
		if r.ErrorColumn != nil && !r.ErrorColumn.ByIndex {
			return fmt.Errorf("reply.errorColumn %q names a column but header is false", r.ErrorColumn.Name)
		}
	}
	if r.ErrorColumn != nil {
		for _, variable := range r.outputsOrdered(variables) {
			o := r.Outputs[variable]
			if o.Column != nil && *r.ErrorColumn == *o.Column {
				return fmt.Errorf("reply.errorColumn %s is also reply.outputs.%s's column", r.ErrorColumn, variable)
			}
			if o.UnitColumn != nil && *r.ErrorColumn == *o.UnitColumn {
				return fmt.Errorf("reply.errorColumn %s is also reply.outputs.%s's unitColumn", r.ErrorColumn, variable)
			}
		}
	}
	return nil
}

// validDelimiter is what encoding/csv accepts as a field separator.
func validDelimiter(d rune) bool {
	return d != 0 && d != '"' && d != '\r' && d != '\n' && utf8.ValidRune(d) && d != utf8.RuneError
}

// checkReplyLines compiles the regex and checks the key forms against it: with a regex
// every named group is an output and every output a group, and no key or errorKey is read;
// without one no two outputs may share a key nor errorKey an output's.
func checkReplyLines(r *Reply, variables []string, compiled *compiledReply) error {
	if r.Regex == "" {
		byKey := make(map[string]string, len(r.Outputs))
		for _, variable := range r.outputsOrdered(variables) {
			o := r.Outputs[variable]
			if o.Key == "" {
				o.Key = variable
			}
			if other, taken := byKey[o.Key]; taken {
				return fmt.Errorf("reply.outputs.%s and reply.outputs.%s share the key %q", other, variable, o.Key)
			}
			if r.ErrorKey == o.Key {
				return fmt.Errorf("reply.errorKey %q is also reply.outputs.%s's key", r.ErrorKey, variable)
			}
			byKey[o.Key] = variable
		}
		return nil
	}
	for _, variable := range r.outputsOrdered(variables) {
		if o := r.Outputs[variable]; o.Key != "" {
			return fmt.Errorf("reply.outputs.%s.key is not read beside regex", variable)
		}
	}
	if r.ErrorKey != "" {
		return errors.New("reply.errorKey is not read under regex")
	}
	re, err := regexp.Compile(r.Regex)
	if err != nil {
		return fmt.Errorf("reply.regex: %v", err)
	}
	named := make(map[string]bool)
	for _, name := range re.SubexpNames()[1:] {
		if name == "" {
			continue
		}
		if _, ok := r.Outputs[name]; !ok {
			return fmt.Errorf("reply.regex names group %q, which outputs does not list", name)
		}
		if named[name] {
			return fmt.Errorf("reply.regex names group %q twice", name)
		}
		named[name] = true
	}
	for _, variable := range r.outputsOrdered(variables) {
		if !named[variable] {
			return fmt.Errorf("reply.outputs.%s is named by no group of reply.regex", variable)
		}
	}
	compiled.regex = re
	return nil
}

// checkReplyExitCode checks the one output and the success list.
func checkReplyExitCode(r *Reply, variables []string, compiled *compiledReply) error {
	if len(r.Outputs) != 1 {
		return fmt.Errorf("reply.outputs names %d variables; exitcode reads exactly one", len(r.Outputs))
	}
	compiled.exitVariable = r.outputsOrdered(variables)[0]
	compiled.success = make(map[int]bool, len(r.Success))
	if r.Success == nil {
		compiled.success[0] = true
	}
	for i, code := range r.Success {
		if code < 0 {
			return fmt.Errorf("reply.success[%d] is negative", i)
		}
		if compiled.success[code] {
			return fmt.Errorf("reply.success names %d twice", code)
		}
		compiled.success[code] = true
	}
	return nil
}

// toolFault is one failure of a reply read.
func toolFault(tool string, kind runtime.ToolErrorKind, format string, args ...any) error {
	return &runtime.ToolError{Tool: tool, Kind: kind, Detail: fmt.Sprintf(format, args...)}
}

// readExitCode is the process's exit status as the one output: true when it is among
// success, or the status itself as an Integer.
func (r *Reply) readExitCode(ex *execution) map[string]runtime.ToolValue {
	variable := r.compiled.exitVariable
	o := r.Outputs[variable]
	if o.Type == TypeInteger {
		return map[string]runtime.ToolValue{variable: {Value: semantics.Value{Kind: semantics.ValInt, Int: int64(ex.exit)}}}
	}
	return map[string]runtime.ToolValue{variable: {Value: semantics.Value{Kind: semantics.ValBool, Bool: r.compiled.success[ex.exit]}}}
}

// typeText reads one cell or line value as the declared type.
func typeText(text string, t ValueType) (runtime.ToolValue, error) {
	switch t {
	case TypeInteger:
		i, ok := semantics.ParseInteger(text)
		if !ok {
			return runtime.ToolValue{}, fmt.Errorf("%s is not an integer", text)
		}
		return runtime.ToolValue{Value: i}, nil
	case TypeReal:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return runtime.ToolValue{}, fmt.Errorf("%s is not a number", text)
		}
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return runtime.ToolValue{}, fmt.Errorf("%s is not a finite number", text)
		}
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValReal, Real: f}}, nil
	case TypeBoolean:
		if strings.EqualFold(text, "true") {
			return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValBool, Bool: true}}, nil
		}
		if strings.EqualFold(text, "false") {
			return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValBool, Bool: false}}, nil
		}
		return runtime.ToolValue{}, fmt.Errorf("%s is not a boolean", text)
	case TypeString:
		return runtime.ToolValue{Text: text}, nil
	}
	if i, ok := semantics.ParseInteger(text); ok {
		return runtime.ToolValue{Value: i}, nil
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return runtime.ToolValue{}, fmt.Errorf("%s is not a number", text)
	}
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return runtime.ToolValue{}, fmt.Errorf("%s is not a finite number", text)
	}
	return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValReal, Real: f}}, nil
}

// outputsOrdered is each output's variable in the entry's variables order, so the first
// failure of a read or a load check is deterministic.
func (r *Reply) outputsOrdered(variables []string) []string {
	names := make([]string, 0, len(r.Outputs))
	for _, name := range variables {
		if _, ok := r.Outputs[name]; ok {
			names = append(names, name)
		}
	}
	return names
}

// readJSON parses the one JSON value and resolves every mapped output's pointer into it,
// the refusal at errorPath first. A fault one output earns goes to faults, keyed by its
// variable, and the output is omitted; a document-level fault aborts the read.
func (r *Reply) readJSON(entry ToolEntry, source []byte) (map[string]runtime.ToolValue, map[string]error, error) {
	tool := entry.ToolName
	if len(bytes.TrimSpace(source)) == 0 {
		return nil, nil, toolFault(tool, runtime.ToolMalformed, "wrote nothing")
	}
	dec := json.NewDecoder(bytes.NewReader(source))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, toolFault(tool, runtime.ToolMalformed, "the reply is not one JSON value: %v", err)
	}
	var trailing json.RawMessage
	if dec.Decode(&trailing) != io.EOF {
		return nil, nil, toolFault(tool, runtime.ToolMalformed, "the reply is more than one JSON value")
	}
	if path, twice := repeatedKey(source); twice {
		return nil, nil, toolFault(tool, runtime.ToolMalformed, "the reply names %s twice", path)
	}
	if r.ErrorPath != "" {
		if v, found := r.compiled.errorPath.resolve(doc); found {
			message, isText := v.(string)
			if !isText {
				return nil, nil, toolFault(tool, runtime.ToolMalformed, "errorPath %s holds %s, not a message",
					r.ErrorPath, jsonKindOf(v))
			}
			if message != "" {
				return nil, nil, toolFault(tool, runtime.ToolRefused, "%s", message)
			}
		}
	}
	outputs := make(map[string]runtime.ToolValue, len(r.Outputs))
	faults := make(map[string]error, len(r.Outputs))
	for _, variable := range r.outputsOrdered(entry.Variables) {
		o := r.Outputs[variable]
		p := r.compiled.paths[variable]
		v, found := p.resolve(doc)
		if !found {
			faults[variable] = toolFault(tool, runtime.ToolMissingOutput, "%s at %s: nothing there", variable, p)
			continue
		}
		value, err := jsonOutputValue(o, v)
		if err != nil {
			faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s at %s: %v", variable, p, err)
			continue
		}
		if up, ok := r.compiled.unitPaths[variable]; ok {
			u, found := up.resolve(doc)
			if !found {
				faults[variable] = toolFault(tool, runtime.ToolMissingOutput, "%s at %s: nothing there", variable, up)
				continue
			}
			unit, isText := u.(string)
			if !isText {
				faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s at %s: %s is not a unit", variable, up, jsonKindOf(u))
				continue
			}
			if unit == "" {
				faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s at %s: an empty unit", variable, up)
				continue
			}
			value.Unit = unit
		}
		outputs[variable] = value
	}
	return outputs, faults, nil
}

// jsonKindOf names a decoded JSON value as an error does.
func jsonKindOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	case json.Number:
		return "a number"
	case bool:
		return "a boolean"
	case string:
		return "a string"
	}
	return "a value"
}

// jsonWireKind names the wire kind of a JSON scalar: "number" for any number, "boolean"
// or "string"; "" for a non-scalar, which its caller reports itself.
func jsonWireKind(v any) string {
	switch v.(type) {
	case json.Number:
		return "number"
	case bool:
		return "boolean"
	case string:
		return "string"
	case map[string]any:
		return literalWireKind
	}
	return ""
}

// literalWireKind is the wire kind of an enumeration literal object.
const literalWireKind = "literal"

// jsonOutputValue reads one resolved value against the declared type: a number, boolean or
// string scalar, or an array of them as a sequence whose elements share one kind; an object
// or null is malformed.
func jsonOutputValue(o *ReplyOutput, v any) (runtime.ToolValue, error) {
	out := runtime.ToolValue{Unit: o.Unit}
	switch value := v.(type) {
	case []any:
		items := make([]runtime.ToolValue, 0, len(value))
		var want string
		for i, elem := range value {
			switch elem.(type) {
			case []any, nil:
				return runtime.ToolValue{}, fmt.Errorf("element %d is %s, not a number, boolean or string", i, jsonKindOf(elem))
			case map[string]any:
				if o.Type != TypeString {
					return runtime.ToolValue{}, fmt.Errorf("element %d is an object, not a number, boolean or string", i)
				}
			}
			if kind := jsonWireKind(elem); i == 0 {
				want = kind
			} else if kind != want {
				return runtime.ToolValue{}, fmt.Errorf("element %d is a %s after element 0 is a %s", i, kind, want)
			}
			item, _, err := jsonScalar(o, elem)
			if err != nil {
				return runtime.ToolValue{}, fmt.Errorf("element %d: %v", i, err)
			}
			items = append(items, item)
		}
		out.Items = items
		return out, nil
	case nil:
		return runtime.ToolValue{}, errors.New("null is not a number, boolean or string")
	}
	item, _, err := jsonScalar(o, v)
	if err != nil {
		return runtime.ToolValue{}, err
	}
	out.Value = item.Value
	out.Text = item.Text
	out.Enum = item.Enum
	return out, nil
}

// jsonScalar reads one JSON scalar against the declared type, reporting its wire kind —
// "number" for an Integer or Real, "boolean" or "string" — so a caller can tell the kinds
// of a sequence's elements apart.
func jsonScalar(o *ReplyOutput, v any) (runtime.ToolValue, string, error) {
	switch value := v.(type) {
	case json.Number:
		switch o.Type {
		case TypeBoolean:
			return runtime.ToolValue{}, "", errors.New("number where boolean expected")
		case TypeString:
			return runtime.ToolValue{}, "", errors.New("number where string expected")
		}
		var held semantics.Value
		if i, ok := semantics.ParseInteger(value.String()); ok {
			held = i
		} else {
			f, err := strconv.ParseFloat(value.String(), 64)
			if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
				return runtime.ToolValue{}, "", fmt.Errorf("%s is not a finite number", value.String())
			}
			held = semantics.Value{Kind: semantics.ValReal, Real: f}
		}
		switch o.Type {
		case TypeInteger:
			if held.Kind != semantics.ValInt {
				return runtime.ToolValue{}, "", fmt.Errorf("%s is not an integer", value.String())
			}
		case TypeReal:
			if held.Kind == semantics.ValInt {
				held = semantics.Value{Kind: semantics.ValReal, Real: held.AsReal()}
			}
		}
		return runtime.ToolValue{Value: held}, "number", nil
	case bool:
		if o.Type != TypeBoolean {
			return runtime.ToolValue{}, "", fmt.Errorf("boolean where %s expected", o.Type)
		}
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValBool, Bool: value}}, "boolean", nil
	case string:
		if o.Type != TypeString {
			return runtime.ToolValue{}, "", fmt.Errorf("string where %s expected", o.Type)
		}
		return runtime.ToolValue{Text: value}, "string", nil
	case map[string]any:
		// An enumeration literal is answered where its bare name would be: a string output.
		if o.Type != TypeString {
			return runtime.ToolValue{}, "", errors.New("an object is not a number, boolean or string")
		}
		lit, err := decodeLiteral(value)
		if err != nil {
			return runtime.ToolValue{}, "", err
		}
		return runtime.ToolValue{Enum: lit}, literalWireKind, nil
	}
	return runtime.ToolValue{}, "", fmt.Errorf("%s is not a number, boolean or string", jsonKindOf(v))
}

// readCSV parses the records and reads every mapped output's cell: the refusal at
// errorColumn first. A fault one output earns goes to faults, keyed by its variable, and
// the output is omitted; a record-level fault aborts the read.
func (r *Reply) readCSV(entry ToolEntry, source []byte) (map[string]runtime.ToolValue, map[string]error, error) {
	tool := entry.ToolName
	t, err := r.parseCSV(tool, source)
	if err != nil {
		return nil, nil, err
	}
	if r.ErrorColumn != nil && len(t.data) > 0 {
		col, err := t.indexOf(r.ErrorColumn)
		if err != nil {
			return nil, nil, toolFault(tool, runtime.ToolMalformed, "%v", err)
		}
		for _, record := range t.data {
			if message := strings.TrimSpace(record[col]); message != "" {
				return nil, nil, toolFault(tool, runtime.ToolRefused, "%s", message)
			}
		}
	}
	outputs := make(map[string]runtime.ToolValue, len(r.Outputs))
	faults := make(map[string]error, len(r.Outputs))
	for _, variable := range r.outputsOrdered(entry.Variables) {
		o := r.Outputs[variable]
		col, err := t.indexOf(o.Column)
		if err != nil {
			faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s in column %s: %v", variable, o.Column, err)
			continue
		}
		ucol := -1
		if o.UnitColumn != nil {
			if ucol, err = t.indexOf(o.UnitColumn); err != nil {
				faults[variable] = toolFault(tool, runtime.ToolMalformed, "unit %v", err)
				continue
			}
		}
		var value runtime.ToolValue
		if o.Row.Kind == RowAll {
			value, err = t.readColumn(tool, variable, o, col, ucol)
		} else {
			value, err = t.readCell(tool, variable, o, col, ucol)
		}
		if err != nil {
			faults[variable] = err
			continue
		}
		outputs[variable] = value
	}
	return outputs, faults, nil
}

// csvTable is a parsed CSV reply: its data records, and the header's columns by name.
type csvTable struct {
	records      [][]string
	data         [][]string
	headerByName map[string]int
}

// parseCSV parses the reply, requiring every record the width of the first and,
// under a header, distinct column names.
func (r *Reply) parseCSV(tool string, source []byte) (*csvTable, error) {
	source = bytes.TrimPrefix(source, []byte("\xef\xbb\xbf"))
	reader := csv.NewReader(bytes.NewReader(source))
	reader.Comma = r.compiled.delimiter
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, toolFault(tool, runtime.ToolMalformed, "the reply is not CSV: %v", err)
	}
	if len(records) > 0 {
		width := len(records[0])
		for i, record := range records[1:] {
			if len(record) != width {
				return nil, toolFault(tool, runtime.ToolMalformed, "record %d has %d fields, not %d", i+2, len(record), width)
			}
		}
	}
	t := &csvTable{records: records, data: records, headerByName: make(map[string]int)}
	if r.compiled.header {
		if len(records) == 0 {
			return nil, toolFault(tool, runtime.ToolMalformed, "wrote no header record")
		}
		for i, name := range records[0] {
			if _, dup := t.headerByName[name]; dup {
				return nil, toolFault(tool, runtime.ToolMalformed, "the header names %s twice", name)
			}
			t.headerByName[name] = i
		}
		t.data = records[1:]
	}
	return t, nil
}

// indexOf is the field index a column selector names.
func (t *csvTable) indexOf(c *Column) (int, error) {
	width := 0
	if len(t.records) > 0 {
		width = len(t.records[0])
	}
	if c.ByIndex {
		// With no records there are no fields to be past.
		if c.Index < 0 || (len(t.records) > 0 && c.Index >= width) {
			return 0, fmt.Errorf("column %d is past the %d fields of a record", c.Index, width)
		}
		return c.Index, nil
	}
	i, ok := t.headerByName[c.Name]
	if !ok {
		return 0, fmt.Errorf("column %s is not in the header", c.Name)
	}
	return i, nil
}

// readColumn reads every data record in order as one item; its unit column
// reads per row and all rows must agree on it.
func (t *csvTable) readColumn(tool, variable string, o *ReplyOutput, col, ucol int) (runtime.ToolValue, error) {
	items := make([]runtime.ToolValue, 0, len(t.data))
	unit := o.Unit
	for i := range t.data {
		value, missing, err := csvCell(o, t.data[i][col])
		if err != nil {
			return runtime.ToolValue{}, toolFault(tool, runtime.ToolMalformed, "%s in column %s, row %d: %v", variable, o.Column, i, err)
		}
		if missing {
			return runtime.ToolValue{}, toolFault(tool, runtime.ToolMissingOutput, "%s in column %s, row %d: an empty cell", variable, o.Column, i)
		}
		if ucol >= 0 {
			u := strings.TrimSpace(t.data[i][ucol])
			if u == "" {
				return runtime.ToolValue{}, toolFault(tool, runtime.ToolMalformed, "unit cell in column %s, row %d is empty", o.UnitColumn, i)
			}
			if i == 0 {
				unit = u
			} else if u != unit {
				return runtime.ToolValue{}, toolFault(tool, runtime.ToolMalformed, "%s: unit column %s is %s in row %d but %s in row %d", variable, o.UnitColumn, unit, 0, u, i)
			}
		}
		items = append(items, value)
	}
	return runtime.ToolValue{Unit: unit, Items: items}, nil
}

// readCell reads the cell the output's row selector picks, and its unit cell.
func (t *csvTable) readCell(tool, variable string, o *ReplyOutput, col, ucol int) (runtime.ToolValue, error) {
	row, err := csvRow(o.Row, len(t.data))
	if err != nil {
		return runtime.ToolValue{}, toolFault(tool, runtime.ToolMissingOutput, "%s in column %s, row %s: %v", variable, o.Column, o.Row, err)
	}
	if row < 0 || row >= len(t.data) {
		return runtime.ToolValue{}, toolFault(tool, runtime.ToolMalformed, "%s in column %s, row %s: only %d rows", variable, o.Column, o.Row, len(t.data))
	}
	value, missing, err := csvCell(o, t.data[row][col])
	if err != nil {
		return runtime.ToolValue{}, toolFault(tool, runtime.ToolMalformed, "%s in column %s, row %s: %v", variable, o.Column, o.Row, err)
	}
	if missing {
		return runtime.ToolValue{}, toolFault(tool, runtime.ToolMissingOutput, "%s in column %s, row %s: an empty cell", variable, o.Column, o.Row)
	}
	value.Unit = o.Unit
	if ucol >= 0 {
		unit := strings.TrimSpace(t.data[row][ucol])
		if unit == "" {
			return runtime.ToolValue{}, toolFault(tool, runtime.ToolMalformed, "unit cell in column %s, row %s is empty", o.UnitColumn, o.Row)
		}
		value.Unit = unit
	}
	return value, nil
}

// csvCell reads one data cell as the output's declared type; missing marks an empty cell,
// which reads as nothing under every type but string.
func csvCell(o *ReplyOutput, cell string) (value runtime.ToolValue, missing bool, err error) {
	if o.Type != TypeString {
		cell = strings.TrimSpace(cell)
	}
	if cell == "" && o.Type != TypeString {
		return runtime.ToolValue{}, true, nil
	}
	value, err = typeText(cell, o.Type)
	return value, false, err
}

// csvRow is the data record a selector picks; false when there are none.
func csvRow(row *Row, n int) (int, error) {
	if n == 0 {
		return 0, errors.New("no data record")
	}
	switch row.Kind {
	case RowFirst:
		return 0, nil
	case RowLast:
		return n - 1, nil
	}
	return row.Index, nil
}

// readLines parses `key = value` lines or matches the regex's named groups per line, the
// refusal at errorKey first. Line numbers are 1-based.
func (r *Reply) readLines(entry ToolEntry, source []byte) (map[string]runtime.ToolValue, map[string]error, error) {
	tool := entry.ToolName
	raw := strings.Split(string(source), "\n")
	lines := make([]string, len(raw))
	for i, line := range raw {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	if r.compiled.regex != nil {
		return r.readLinesRegex(entry, lines)
	}
	type hit struct {
		value string
		line  int
	}
	found := make(map[string][]hit)
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		at := strings.IndexAny(line, "=:")
		if at < 0 {
			continue
		}
		key := strings.TrimSpace(line[:at])
		found[key] = append(found[key], hit{value: strings.TrimSpace(line[at+1:]), line: i + 1})
	}
	if r.ErrorKey != "" {
		for _, h := range found[r.ErrorKey] {
			if h.value != "" {
				return nil, nil, toolFault(tool, runtime.ToolRefused, "%s", h.value)
			}
		}
	}
	outputs := make(map[string]runtime.ToolValue, len(r.Outputs))
	faults := make(map[string]error, len(r.Outputs))
	for _, variable := range r.outputsOrdered(entry.Variables) {
		o := r.Outputs[variable]
		hits := found[o.Key]
		if len(hits) == 0 {
			faults[variable] = toolFault(tool, runtime.ToolMissingOutput, "%s under key %s: no line", variable, o.Key)
			continue
		}
		if len(hits) > 1 {
			faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s under key %s, lines %d and %d", variable, o.Key, hits[0].line, hits[1].line)
			continue
		}
		value, err := typeText(hits[0].value, o.Type)
		if err != nil {
			faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s under key %s, line %d: %v", variable, o.Key, hits[0].line, err)
			continue
		}
		value.Unit = o.Unit
		outputs[variable] = value
	}
	return outputs, faults, nil
}

// readLinesRegex reads each output from the named group matching it exactly once, every
// match on every line counted, paged in growing batches so a dense line stays bounded.
func (r *Reply) readLinesRegex(entry ToolEntry, lines []string) (map[string]runtime.ToolValue, map[string]error, error) {
	tool := entry.ToolName
	re := r.compiled.regex
	outputs := make(map[string]runtime.ToolValue, len(r.Outputs))
	faults := make(map[string]error, len(r.Outputs))
	for _, variable := range r.outputsOrdered(entry.Variables) {
		o := r.Outputs[variable]
		text, at, second := groupMatch(re, re.SubexpIndex(variable), lines)
		switch {
		case second > 0:
			faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s from group %s, lines %d and %d", variable, variable, at, second)
			continue
		case at == 0:
			faults[variable] = toolFault(tool, runtime.ToolMissingOutput, "%s from group %s: no line", variable, variable)
			continue
		}
		value, err := typeText(text, o.Type)
		if err != nil {
			faults[variable] = toolFault(tool, runtime.ToolMalformed, "%s from group %s, line %d: %v", variable, variable, at, err)
			continue
		}
		value.Unit = o.Unit
		outputs[variable] = value
	}
	return outputs, faults, nil
}

// groupMatch finds the group's first match over the lines: its text and
// 1-based line, and the line of a second match, or 0 when it matched once.
// Matches are paged in growing batches so a dense line stays bounded.
func groupMatch(re *regexp.Regexp, group int, lines []string) (text string, at, second int) {
	for i, line := range lines {
		seen := 0
		for n := 2; ; n *= 2 {
			ms := re.FindAllStringSubmatchIndex(line, n)
			for ; seen < len(ms); seen++ {
				m := ms[seen]
				if m[2*group] < 0 {
					continue
				}
				if at > 0 {
					return text, at, i + 1
				}
				text, at = line[m[2*group]:m[2*group+1]], i+1
			}
			if len(ms) < n {
				break
			}
		}
	}
	return text, at, 0
}
