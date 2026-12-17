package codegen_test

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

// hostileNamesModel declares calcs whose unrestricted names hold a quote, a
// backslash, line breaks, a comment end, format directives and control characters.
const hostileNamesModel = `package Compiled {
	private import ScalarValues::*;
	calc def 'a"b\\c\n*/ int main(void) { puts("INJECTED"); return 0; } /* %s%n ??/' {
		in 'p"q\\\t*/%d' : Real;
		in 'k\b\r\n"); panic("INJECTED"); //' : Integer;
		return : Real = 'p"q\\\t*/%d' / 'k\b\r\n"); panic("INJECTED"); //';
	}
	calc def '"; os.Exit(7) }; func init() { println("INJECTED") //' {
		in '\n#error INJECTED\n' : Integer [2];
		return : Integer [*] = '\n#error INJECTED\n';
	}
}`

// Names a model may legally spell reach the generated source only as data: the
// program builds, runs, and reports them verbatim in its usage and failures.
func TestCompiledNamesAreEscaped(t *testing.T) {
	const (
		div      = "a\"b\\c\n*/ int main(void) { puts(\"INJECTED\"); return 0; } /* %s%n ??/"
		divReal  = "p\"q\\\t*/%d"
		divInt   = "k\b\r\n\"); panic(\"INJECTED\"); //"
		many     = "\"; os.Exit(7) }; func init() { println(\"INJECTED\") //"
		manyList = "\n#error INJECTED\n"
	)
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			t.Parallel()
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			s := repl.NewSession()
			if errs := errorDiagnostics(s.Submit(hostileNamesModel).Diagnostics); len(errs) > 0 {
				t.Fatalf("model has errors: %v", errs)
			}
			dir := t.TempDir()
			run := func(exe string, args ...string) (string, string, int) {
				t.Helper()
				var stdout, stderr bytes.Buffer
				cmd := exec.Command(exe, args...)
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				code := 0
				if err := cmd.Run(); err != nil {
					var exit *exec.ExitError
					if !errors.As(err, &exit) {
						t.Fatal(err)
					}
					code = exit.ExitCode()
				}
				return stdout.String(), stderr.String(), code
			}

			divExe := filepath.Join(dir, "div")
			buildCalc(t, s, "'"+strings.NewReplacer("\\", "\\\\", "\n", "\\n").Replace(div)+"'", target, divExe)
			if out, _, code := run(divExe, "3.0", "2"); code != 0 || out != "[1.5]\n" {
				t.Errorf("run = (%q, exit %d), want [1.5]", out, code)
			}
			wantUsage := " [--repeat N] <" + divReal + ":Real> <" + divInt + ":Integer>\n"
			if out, stderr, code := run(divExe); code != 2 || out != "" || !strings.HasSuffix(stderr, wantUsage) {
				t.Errorf("usage = (%q, %q, exit %d), want stderr ending %q", out, stderr, code, wantUsage)
			}
			if out, stderr, code := run(divExe, "3.0", "0"); code != 1 || out != "" || !strings.HasPrefix(stderr, "Compiled::"+div+": ") {
				t.Errorf("failure = (%q, %q, exit %d), want stderr naming the calc", out, stderr, code)
			}
			if out, stderr, code := run(divExe, "x", "2"); code != 2 || out != "" || !strings.Contains(stderr, divReal) {
				t.Errorf("bad argument = (%q, %q, exit %d), want stderr naming the parameter", out, stderr, code)
			}

			manyExe := filepath.Join(dir, "many")
			buildCalc(t, s, "'"+many+"'", target, manyExe)
			if out, _, code := run(manyExe, "(4, 5)"); code != 0 || out != "[4, 5]\n" {
				t.Errorf("run = (%q, exit %d), want [4, 5]", out, code)
			}
			if out, stderr, code := run(manyExe, "(4)"); code != 1 || out != "" || !strings.HasPrefix(stderr, "Compiled::"+many+": ") || !strings.Contains(stderr, strconv.Quote(manyList)) {
				t.Errorf("failure = (%q, %q, exit %d), want stderr naming the calc and the parameter", out, stderr, code)
			}
		})
	}
}
