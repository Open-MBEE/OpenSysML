# Execution-support reproducers

Run from the repository root. Every command exits non-zero / prints the wrong
behaviour while the corresponding finding is present (except the static-evidence
script for the timing-dependent `smt` timeout observation, which prints the
evidence and exits 0).

```sh
# 1. External engine round-trip timeout / plan deadline ignored (Covers and Run)
go test -count=1 -run TestEngineCoversIgnoredPlanDeadline -v ./review/repros/exec-support
go test -count=1 -run TestEngineRunIgnoresToolTimeout      -v ./review/repros/exec-support

# 2. Blocking stdin write ignores caller cancellation
go test -count=1 -run TestEngineBlockedWriteIgnoresCancellation -v ./review/repros/exec-support

# 3. Tool/FMI timeout leaves background descendants alive
go test -count=1 -run TestToolTimeoutLeavesBackgroundChildAlive -v ./review/repros/exec-support

# 4. Optimize reports a witness the evaluator rejects (no replay / rounding check)
go test -count=1 -run TestOptimizeSkipsEvaluatorReplay -v ./review/repros/exec-support

# 5. FMI URI resolution: nil Action panic and bare Windows drive path rejection
go test -count=1 -run TestFMIRelativeURINilActionPanics        -v ./review/repros/exec-support
go test -count=1 -run TestFMIWindowsDrivePathRefusedAsScheme   -v ./review/repros/exec-support

# 6. FMI 3.0 multi-dimensional output shape misread
./review/repros/exec-support/fmi_multidim_repro.sh

# 7. Registry.Register vs concurrent readers data race (fatal concurrent map error)
go test -count=1 -run TestRegistryConcurrentRegisterRace -v ./review/repros/exec-support
# Where the Go race runtime links in this environment (-race fails here with
# undefined __tsan_* symbols because of the local Go 1.27 toolchain):
#   go test -race -count=1 -run TestRegistryConcurrentRegisterRace -v ./review/repros/exec-support

# 8. Manifest invalid env-name diagnostic nondeterministic
go test -count=1 -run TestManifestInvalidEnvNameDiagnosticIsNondeterministic -v ./review/repros/exec-support

# 9. Record inout shape-conflict diagnostic nondeterministic
go test -count=1 -run TestRecordInoutErrorDiagnosticIsNondeterministic -v ./review/repros/exec-support

# 10. smt TestRefereeCorpus timeout observation (static evidence; timing-dependent)
./review/repros/exec-support/smt_referee_timeout_evidence.sh
```

Expected outputs while defects are present:
- `HUNG: external engine ... still blocked after ...`
- `tool timeout killed only the shell: background child pid ... is still alive`
- `Optimize reported sat/attained for a witness the evaluator rejects ...`
- `panic: runtime error: invalid memory address or nil pointer dereference` at
  `internal/exec/fmi.resolveURI ... engine.go:202`
- `bare Windows drive path refused as a URL scheme: ... names scheme c`
- `BUG: 2x2 matrix accepts a flat length-2 array and rejects length 4`
- `fatal error: concurrent map iteration and map write` (or a `-race` data race report)
- `nondeterministic manifest diagnostic (2 distinct errors): ...`
- `nondeterministic record diagnostic (2 distinct errors): ...`
- Static evidence: `refereeTimeout = 5 * time.Minute` inside parallel subtests
  and the observed `FAIL .../internal/exec/smt 600.104s`.
