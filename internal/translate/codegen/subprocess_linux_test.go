//go:build linux

package codegen

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/processtest"
)

func TestCompilerBoundsStderrAndStopsTree(t *testing.T) {
	for target, env := range map[Target]string{TargetC: CCompilerEnvVar, TargetGo: GoCommandEnvVar} {
		t.Run(string(target), func(t *testing.T) {
			entry := &Func{Name: "answer", Ident: "answer", Result: TypeInt, Body: []Stmt{Return{Value: IntLit{}}}}
			program := &Program{Target: target, Entry: entry, Funcs: []*Func{entry}}
			output := filepath.Join(t.TempDir(), "program")
			t.Setenv(env, processtest.Script(t, processtest.NoisyFailure))
			err := Build(program, target, output)
			if err == nil || len(err.Error()) > compilerStderrLimit+512 || !strings.HasSuffix(err.Error(), "final diagnostic") {
				t.Fatal("expected a bounded compiler failure containing the final diagnostic")
			}
			path := processtest.Script(t, processtest.Hanging)
			t.Setenv(env, path)
			processtest.CheckCancellation(t, path, func(ctx context.Context) error {
				return BuildContext(ctx, program, target, output)
			})
		})
	}
}
