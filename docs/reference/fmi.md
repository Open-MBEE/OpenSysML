# FMI models (FMUs)

[Functional Mock-up Interface](https://fmi-standard.org/) — FMI — ships a model as a
**Functional Mock-up Unit**, a `.fmu` archive carrying a `modelDescription.xml` and the
binaries that run the model. OpenSysML reads a model description, imports the FMU as a SysML
`calc def`, and hands its evaluation to an external **FMI runner** you install: a co-simulation
or model-exchange execution is a process boundary away, never code loaded into this one.

## Importing an FMU

`-convert` accepts `fmu` as an input format — `.fmu` is recognized from the extension — and
`-convert sysml` writes the imported declaration:

```console
$ sysml -convert sysml -o bouncingball.sysml bouncingball.fmu
```

The archive's model description (FMI 1.0, 2.0 or 3.0) is read and each variable becomes a
parameter, in document order. A `modelDescription.xml` larger than 64 MiB uncompressed is
refused (`modelDescription.xml exceeds the 67108864-byte bound`, exit `2`) rather than read.
The FMU must be a file on disk, because the generated calc's `uri` names the archive: one
read from standard input (`sysml -from fmu -convert sysml -`) is refused with exit `2`.

```sysml
package BouncingBall {
	private import ScalarValues::*;
	private import AnalysisTooling::*;
	private import ISQ::*;
	private import SI::*;

	calc def BouncingBall {
		doc /* A bouncing ball. */
		metadata ToolExecution {
			toolName = "fmi";
			uri = "file:///opt/fmus/bouncingball.fmu";
		}
		// parameters and inputs of the model, in document order
		in g : AccelerationValue = -9.81 [m/s^2] { @ToolVariable { name = "g"; } }
		in e : Real = 0.7 { @ToolVariable { name = "e"; } }
		// the simulation experiment
		in startTime : Real = 0.0 { @ToolVariable { name = "fmi:startTime"; } }
		in stopTime : Real = 3.0 { @ToolVariable { name = "fmi:stopTime"; } }
		in stepSize : Real = 0.01 { @ToolVariable { name = "fmi:stepSize"; } }
		// outputs at stopTime
		return h : LengthValue { @ToolVariable { name = "h"; } }
		out v : SpeedValue { @ToolVariable { name = "v"; } }
	}
}
```

- **Parameters and inputs** — FMU variables of `parameter` or `input` causality — are `in`
  parameters, carrying the start values a `start` attribute declares. A `start` text that is not a
  value of its variable's type (an integer that is no integer, a real that is not finite) fails the
  import with an error naming the variable. An FMI 3.0 `String`
  variable's `<Start value="…"/>` child elements are not read, so it imports with no value.
- **The experiment** is four reserved parameters: `startTime` and `stopTime` always, `stepSize`
  and `tolerance` where the description's `DefaultExperiment` declares them. They take the
  reserved `fmi:` variable names below; a model variable named as one that is written, or
  `time`, is suffixed.
- **Outputs** — `output` and `calculatedParameter` causality — are `out` parameters; the first
  is the `return`. A description with no imported outputs — none declared, or only `Binary`
  and `Clock` ones — gets `return time : Real` bound to `fmi:time`.
- **Types** map `Real`→`Real`, `Integer` and `Enumeration`→`Integer`, `Boolean`→`Boolean`,
  `String`→`String` — but a `Real` variable whose unit resolves (below) types as an ISQ
  quantity type instead. Names that are not valid SysML identifiers, or collide with a
  keyword or another parameter, are sanitized and suffixed; every parameter's `@ToolVariable`
  records the FMU name it binds.
- **Skipped** variables — structural parameters, multi-dimensional and structurally
  dimensioned arrays, `Binary` and `Clock` values — leave a `//` comment where they would
  have stood rather than disappearing silently.

### Units

A `Real` variable's unit is resolved to base-dimension exponents — first through the
description's `UnitDefinitions`/`BaseUnit` (FMI 2 and 3), then a declared type's unit, then
by parsing the unit name itself as a product of the base symbols `kg m s A K mol cd rad`
(FMI 1.0 and unitless-defined names; `N` is not parsed — only base symbols are). A unit that
resolves is required to be **coherent**: a `BaseUnit` with `factor` ≠ 1 or `offset` ≠ 0
(`km`, `degC`) resolves no type and stays a number, its name kept as a comment.

A resolved unit spells a KerML unit expression in a fixed order — `kg m s A K mol cd rad`,
positives then `/` negatives (`m/s^2`, `kg*m/s^2`, `1/s` for `s^-1`) — and the parameter
types as the ISQ value type of that dimension when the table holds one (`LengthValue`,
`MassValue`, `DurationValue`, `ElectricCurrentValue`, `ThermodynamicTemperatureValue`,
`AmountOfSubstanceValue`, `LuminousIntensityValue`, `AreaValue`, `VolumeValue`,
`SpeedValue`, `AccelerationValue`, `FrequencyValue`, `ForceValue`, `PressureValue`,
`EnergyValue`, `PowerValue`, `ElectricChargeValue`, `ElectricPotentialValue`,
`ResistanceValue`, `CapacitanceValue`, `InductanceValue`, `MassDensityValue`,
`AngularVelocityValue`, `MassFlowRateValue`, `VolumeFlowRateValue`), else
`ScalarQuantityValue` — a quantity fixing no dimension. The generated package adds
`private import ISQ::*;` only when a unit typed a parameter, and `private import SI::*;`
only when a parameter so typed declares a start value, whose literal names the unit.
An `in` value sent in another unit of the same dimension is converted to the variable's
coherent unit before it is sent (`[km]` to metres); a quantity-typed parameter against a
variable that resolves no unit is refused.

### Arrays

FMI 3.0 one-dimensional arrays with a **fixed** `start` dimension import as ordered
collections — `in u : Real[3] nonunique = (1.0, 2.0, 3.0)` (`nonunique` because an FMU
array may hold repeated values); without a `start` attribute the `=` clause is left off, as
it is for a `String` array whose values are `<Start>` child elements. Elements
take the scalar type of the variable, so an `Int32` array imports as `Integer[2]`; a
real-valued array types as plain `Real` rather than an ISQ quantity: a sequence of measured
values has no SysML literal, so an array variable's unit stays a comment. Dimensions
declared by `valueReference` (structural) and multi-dimensional arrays are skipped with a
comment. In the protocol,
`start` sends the array as a JSON list and `outputs` answers one the same way; a reply of
the wrong length is a protocol break. An output bound by hand to a multi-dimensional variable
answers every element in one flat list in row-major order, as FMI 3.0 serializes an array
(§2.2.7.1, Serialization of Array Variables), so its length is the product of the dimensions,
or a multiple of the product of the fixed ones when a dimension is structural. A dimension of 0
anywhere leaves no element, so only an empty list answers it, and dimensions whose product
passes 64 bits refuse every reply but the empty list of a structural one. These hold whatever
the order of the dimensions. A `null` reply is no array and is a protocol break too.

`uri` is the path the FMU was read from (as a `file:` URL); edit it to where the FMU will sit
when the calc runs. A bare path works too: an absolute one, on Windows with its drive
(`C:/fmus/ball.fmu`), or one relative to the model file. `fmu` is input-only — it is read and
imported, never written — so `-convert fmu` names the same refusal every read-only format does.

## The stable import subset

Importing an FMU to notation (`-convert sysml`, `-convert kerml`, and the gRPC `Convert`
call with an `fmu` source) is a stable feature. What is stable is the projection this
section states; everything it leaves out is refused or skipped as written, not imported
approximately.

| Model description holds | Imported as |
|---|---|
| FMI 1.0, 2.0 or 3.0 `modelDescription.xml` of at most 64 MiB, in an archive on disk | one package holding one `calc def`, both named for `modelName` |
| `parameter`, `input` variable | `in` parameter, with the `start` attribute as its value |
| `output`, `calculatedParameter` variable | `out` parameter, the first one the `return`; no value |
| no imported output | `return time : Real` bound to `fmi:time` |
| `DefaultExperiment` | `startTime` (default `0.0`) and `stopTime` (default `1.0`) always; `stepSize` and `tolerance` only where declared |
| `Real` and the FMI 3.0 `Float32`/`Float64` types, no coherent unit | `Real`; a unit name that does not resolve stays a `//` comment |
| the same, with a coherent unit | the ISQ value type of the [Units](#units) list, else `ScalarQuantityValue`; a start value is written in the unit expression |
| `Integer` and the FMI 3.0 integer types, `Enumeration` | `Integer` |
| `Boolean` | `Boolean` |
| `String` | `String` |
| FMI 3.0 array of one fixed `start` dimension | `T[n] nonunique` of the scalar type above, a real one always plain `Real` |

Deliberately outside the subset:

- **Skipped with a `//` comment, the import still succeeding:** structural parameters,
  arrays of more than one dimension, arrays dimensioned by a `valueReference`, `Binary` and
  `Clock` variables.
- **Read but not bound:** `local` and `independent` variables.
- **Not read:** FMI 3.0 `String` start values written as `<Start>` child elements.
- **Refused, exit `2`:** an archive with no `modelDescription.xml` or one beyond the 64 MiB
  bound; an FMI version other than 1.0, 2.0 and 3.0; a description that is not well-formed,
  or that holds a variable with no name, a repeated name, no value reference, an unknown
  causality or type, or a dimension that declares neither a count nor a reference; an FMU
  read from standard input.

The other output forms are not part of it: an FMU converted to `ttl` or `api-json` goes
through the experimental RDF mapping and carries its notice.

### Compatibility

A model keeps an imported declaration, so what the importer writes for a description inside
the subset is held fixed between releases:

- **Names.** The package and calc take `modelName`, and each parameter its variable's name,
  with every character outside `A-Z a-z 0-9 _` replaced by `_`, a leading digit prefixed
  `_`, and a SysML reserved word suffixed `_`. A name already taken in the calc gets
  the first free suffix of `_2`, `_3`, …. Names are claimed in this order, not in the
  description's: the calc's own name; the reserved names — `startTime`, `stopTime` and
  `time` in every import, `stepSize` and `tolerance` only where `DefaultExperiment`
  declares them; parameters and inputs in document order; then outputs in document order.
  So an output `a.b` declared before an input `a_b` imports as `in a_b` and
  `return a_b_2`, and with no `DefaultExperiment` a variable named `stepSize` keeps its
  name while one named `time` becomes `time_2`.
- **Order.** Parameters and inputs in document order, then the experiment parameters, then
  outputs in document order.
- **Types.** The table above, and the dimension-to-type list under [Units](#units).
- **Units.** The unit expression spelling under [Units](#units), and which of
  `ISQ`, `SI` and `Quantities` the package imports.
- **Bindings.** Every parameter's `@ToolVariable` `name` is the variable's name exactly as
  the description spells it, whatever the parameter was renamed to; the experiment
  parameters bind `fmi:startTime`, `fmi:stopTime`, `fmi:stepSize` and `fmi:tolerance`, and
  the fallback return `fmi:time`.

A change to any of these for a description that imports today is a behavior change, not a
fix: it is listed under **Changed** in the changelog and makes the release that carries it a
MINOR one under the rule in `CONTRIBUTING.md`.

Importing something the subset skips or refuses today — a `<Start>` child, a
multi-dimensional array — falls on one side of that line or the other:

- **Purely additive** — a new parameter or value beside the ones an FMU imports as today,
  every existing name, position, type, unit and binding unchanged — is not a change under
  the promise. A declaration imported earlier keeps working against the same FMU, because
  the runner binds by `@ToolVariable` name.
- **Altering an existing projection** is one, with the same **Changed** entry and MINOR
  release: a newly imported output that replaces the `fmi:time` fallback or becomes the
  `return` in place of another, or a newly imported variable that renames (by taking a
  name first) or reorders anything the FMU imports as today.

The formatting of the generated text (indentation, comments, blank lines) is not part of
the promise.

The contract is pinned by `internal/translate/fmi/contract_test.go` and the goldens beside
it (projection), `internal/exec/fmi/units_test.go` (unit resolution) and
`internal/exec/fmi/read_test.go` (refusals).

## The `tool:fmi` engine

The imported `calc def` is a `ToolExecution` performance like any
[external tool's](../manual/running-external-programs.md): evaluating it routes a compute
question to the `tool:fmi` engine, which is always registered and listed by `-engines` and
`%engines`. It answers the question only when the FMU it names can be read, every parameter it
binds is a variable or a reserved name, and the runner is granted.

The URI resolves as a `file:` URL or a bare path; a relative path resolves against the
directory of the file the `calc def` stands in, and is refused where the declaration has no
file — as with a `calc def` written straight into the REPL.

## Granting the runner

Like `OPENSYSML_SMT`, executing another program is an explicit grant:
`OPENSYSML_FMI_RUNNER` names the runner executable. Unset, an `fmi` performance refuses — it is
never silently run — with a message naming the variable:

```console
$ OPENSYSML_FMI_RUNNER=/usr/local/bin/fmi-runner sysml -calc 'BouncingBall::BouncingBall()' model.sysml
```

The runner is a subprocess: one process per evaluation, the minimal tool environment (`PATH`,
`HOME`, `TMPDIR`, `LANG`, on Windows also `TEMP`, `TMP` and the others
[listed here](environment.md#external-tools), plus the names `OPENSYSML_TOOL_ENV_PASSTHROUGH`
lists), bounded by
`OPENSYSML_TOOL_TIMEOUT` and `OPENSYSML_TOOL_MAX_OUTPUT` like any external process.

An FMU is native code, so granting the runner means trusting every model that names an FMU
on the machine: the grant is for a workspace whose models and archives the operator controls.

### The runner protocol

The runner reads one JSON object on standard input and writes one JSON object on standard
output, nothing else on stdout:

```json
{"protocol":1,"fmu":"/abs/path/model.fmu","interface":"coSimulation",
 "experiment":{"startTime":0.0,"stopTime":3.0,"stepSize":0.01},
 "start":{"g":-9.81,"e":0.7,"u":[1.0,2.0,3.0]},"outputs":["h","v","y"],
 "series":{"samples":5,"outputs":["T"]}}
```

- `protocol` is `1`. `fmu` is the archive's absolute path. `interface` is `coSimulation`,
  `modelExchange` or `scheduledExecution`, whichever the description serves — the first, in
  that order.
- `experiment` carries `startTime` and `stopTime` always, `stepSize` and `tolerance` only when
  the declaration binds them.
- `start` maps every remaining `in` variable name to the value bound for it; `outputs` lists
  the `out` variable names in declaration order; `series`, when present, asks for a
  trajectory of `samples` points and names the variables to sample. With no `times`, the
  runner spaces them evenly over recorded *time* from `startTime` to `stopTime`, so extra
  solver-event rows do not move the instants; with `times`, those exact instants are
  requested and the runner must honour them. An instant outside the simulated run is an
  error reply, never the last recorded value relabelled. At a recorded instant the runner
  answers the last row recorded there, so an event at `stopTime` agrees with the scalar
  output; a rounding tolerance selects one timestamp, never nearby distinct steps. Between
  rows it blends only continuous Real/Float variables, holding discrete ones and parameters
  at a recorded value. A call with no series output omits the member entirely.

The reply is either the result or the error:

```json
{"protocol":1,"time":3.0,"outputs":{"h":0.0,"v":-29.43,"y":[2.7,5.4,8.1]},
 "series":{"times":[0.0,0.75,1.5,2.25,3.0],"outputs":{"T":[1.0,2.0,3.0,4.0,5.0]}}}
{"protocol":1,"error":"the FMU failed to initialize"}
```

`time` is the simulated time the outputs were read at — a successful reply must carry a
finite one; `outputs` maps each requested name to
its value — a JSON number for `Real`, `Integer` and `Enumeration`, `true`/`false` for
`Boolean`, a string for `String`. An `error` reply — including a sample instant beyond
the run the FMU actually simulated — fails the performance as a `*fmi.RunnerError`; any
other protocol violation — no reply, a wrong protocol version, a value
of the wrong shape — fails it as malformed output. A `Real` variable's value is never truncated
to fit an `Integer` one, and a declared unit on an input is checked: a value measured in
another unit of the same dimension is converted to the variable's unit, while one of another
dimension, or one sent to a variable that resolves no coherent unit, is refused.

### Reserved `fmi:` variables

The names below carry the experiment or a trajectory rather than a model
variable; `fmi:stepTime` asks for a session step:

| `ToolVariable` name | Direction | Carries |
|---|---|---|
| `fmi:startTime` | input | the experiment's start time, default `0.0` |
| `fmi:stopTime` | input | the experiment's stop time, default `1.0` |
| `fmi:stepSize` | input | the step size — only when `DefaultExperiment` declares one |
| `fmi:tolerance` | input | the solver tolerance — only when declared |
| `fmi:stepTime` | input | a session's next time — selects an evaluation session instead of a whole run |
| `fmi:samples` | input | the number of points in a trajectory — an integer from 2 to 10000, default 11 |
| `fmi:sampleInterval` | input | an alternative to `fmi:samples`: the spacing in seconds, converted from a measured value and sent as explicit request instants |
| `fmi:time` | output | the reply's `time` — bound when the FMU declares no output |
| `fmi:seriesTime` | output | the trajectory's sample times, bound as a sequence measured in seconds |
| `fmi:series:<name>` | output | the sampled trajectory of the FMU variable `<name>`, bound as a sequence |

These spellings are selectors, but an FMU variable whose archive name is exactly
one of them is still a model variable: the engine gives the FMU's own names first
claim, on every surface that routes a call. An input named `fmi:stepTime` on an FMU
declaring that variable is set on the FMU rather than opening an evaluation
session; an output named `fmi:series:y` reads its value at `stopTime` rather than
sampling `y`, as the importer's `ToolVariable` name preserves names verbatim.
When both `y` and `fmi:series:y` exist in one FMU, that spelling reads the literal,
so a trajectory of `y` cannot be requested — avoid such names when both are needed.
A genuine step input combined with a trajectory selector is refused as a typed
error: a session answers scalars per step, a trajectory answers once per run.

## Trajectory (series) outputs

A tool-computed calc normally binds each output once, at `stopTime`. To decide a
condition over a whole run — a maximum temperature, a minimum pressure, an area
under a curve — bind an output whose `ToolVariable` name begins `fmi:series:` to
a multi-valued parameter and ask for the sample count or spacing with the
reserved inputs:

```sysml
package BoilerDrive {
	private import AnalysisTooling::*;
	private import ScalarValues::*;
	private import ControlFunctions::*;

	calc def Trajectory {
		metadata ToolExecution { toolName = "fmi"; uri = "file:///opt/fmus/boiler.fmu"; }
		in samples : Integer = 5 { @ToolVariable { name = "fmi:samples"; } }
		in stopTime : Real = 3.0 { @ToolVariable { name = "fmi:stopTime"; } }
		return temps : Real[1..*] nonunique { @ToolVariable { name = "fmi:series:T"; } }
	}

	requirement def PeakTemperature {
		in temps : Real[1..*] nonunique;
		in limit : Real;
		require constraint { temps->maximize { in t; t } <= limit }
	}
}
```

The run answers five samples and binds them as a `Real[1..*]` value; the requirement
check decides `max(T) <= limit` from that one trajectory. With `fmi:sampleInterval`
instead of `fmi:samples`, the request carries the exact instants: a 2 s interval over a
0–3 s run samples 0 s and 2 s, not 0 s and 3 s, and a reply at other times is refused.
The scalar answer at `stopTime` is never substituted for a series: if the runner omits
`series`, answers the wrong number of samples or wrong instants, or a caller binds the
trajectory to a single-valued parameter, the performance fails with a malformed-output
error. A series variable must name a scalar output of the FMU; arrays cannot be sampled
into a trajectory.

## Reusable evaluation sessions

A whole-run `tool:fmi` performance starts one runner process, initializes the
FMU and reads every output at `stopTime`. A check that needs a value in the
middle of an experiment can ask for it without starting over: a session
initializes once and then answers "step to `t`" and "read these variables"
from the state it reached. N intermediate readings cost one runner invocation,
not N.

Sessions are an additive Go API in `internal/exec/fmi`, not a change to the
one-shot path. A call that does not bind `fmi:stepTime` still speaks `fmi/1` and
writes byte-identical requests and replies. A call that does bind it goes
through a `SessionManager`:

```go
manager := fmi.NewSessionManager(nil) // nil reads OPENSYSML_FMI_RUNNER
defer manager.Close()
session, err := manager.Open(ctx, "caller-A", call) // one init
session.Step(ctx, 0.5)                             // advance to t
values, err := session.Read(ctx, []string{"h", "v"}) // read from that state
```

`SessionManager.ToolRunner(caller, delegate)` wraps an existing
`runtime.ToolRunner` so a model's annotated `calc def` uses a session whenever
its tool call binds `fmi:stepTime`, and goes to the delegate unchanged for
every other tool or call. Several calc usages that bind different step times
therefore share one session for one caller. A session is keyed by the caller
and the init request, so two callers driving the same FMU keep separate state
and re-opening the same session returns the one already initialized. A stepped
call that reaches the one-shot engine without a session tool runner is refused
with a named error rather than silently answered at `stopTime`.

A stepped call that also names a series variable (`fmi:samples`,
`fmi:sampleInterval`, `fmi:seriesTime` or `fmi:series:<name>`) is refused with
`*fmi.SessionSeriesError`: a session answers scalar outputs at each step, while
a trajectory is the one-shot runner's answer. The combination is undefined by
either surface and is never silently accepted.

A runner that serves sessions reads newline-delimited JSON on standard input
and writes one line per command on standard output (`fmi/2`):

```json
{"protocol":2,"action":"init","fmu":"/abs/model.fmu","interface":"coSimulation",
 "experiment":{"startTime":0.0,"stopTime":3.0},"start":{"g":-9.81}}
{"protocol":2,"action":"step","time":0.5}
{"protocol":2,"action":"read","outputs":["h","v"]}
```

The `init` answer carries the start time; `step` answers the time reached;
`read` answers that time and the outputs:

```json
{"protocol":2,"action":"init","time":0.0}
{"protocol":2,"action":"step","time":0.5}
{"protocol":2,"action":"read","time":0.5,"outputs":{"h":0.95,"v":-4.9}}
```

A rejected command answers `{"protocol":2,"action":"…","error":"…"}`, which
fails the performance as a `*fmi.RunnerError`. A wrong protocol version, a
malformed line, a line over `OPENSYSML_TOOL_MAX_OUTPUT` and a runner that exits
are typed failures; no value is invented. A step backwards or past
`fmi:stopTime` is refused locally with a typed `*fmi.StepError`, without asking
the runner.

Sessions are bounded. A manager holds at most 16 by default
(`NewSessionManagerWith` overrides it), closes a session idle for 60 seconds or
open for 10 minutes, and refuses the 100,001st step. A background janitor
reclaims sessions that pass a bound even when no caller returns; the owner
calls `Close` to end them all and stop the janitor. Each command answers within
`OPENSYSML_TOOL_TIMEOUT` and is bounded by `OPENSYSML_TOOL_MAX_OUTPUT`, as a
one-shot tool is.

## Reference runner

A reference runner ships with the Python client; `pip install opensysml[fmi]` installs FMPy and
the `opensysml-fmi-runner` executable, which simulates co-simulation and model-exchange FMUs
(scheduled execution is refused with a named error):

```console
$ pip install opensysml[fmi]
$ export OPENSYSML_FMI_RUNNER=opensysml-fmi-runner
```

Try it over the Modelica Reference-FMUs, downloaded by a script beside the other corpus
downloaders (`examples/reference-fmus/` is gitignored; `OPENSYSML_REQUIRE_REFERENCE_FMUS=1`
turns its absence in the gate into a failure rather than a skip):

```console
$ ./scripts/download-reference-fmus.sh
$ sysml -convert sysml examples/reference-fmus/2.0/BouncingBall.fmu > bouncing.sysml
$ sysml -calc 'BouncingBall::BouncingBall' bouncing.sysml
```

## Limitations

- The runner is external and the FMU is never loaded in-process: no FMI calls cross into
  OpenSysML, so a co-simulation runs one `doStep`-style exchange per evaluation through the
  runner you provide.
- Sessions need a runner that speaks `fmi/2`; the reference runner shipped with the Python
  client speaks `fmi/1` only. The whole-run path works with every `fmi/1` runner.
- Structural parameters, multi-dimensional and structurally dimensioned array variables,
  `Binary` and `Clock` values are not imported; `local` and `independent` variables are
  read but not bound. FMI 3.0 `String` start values given as `<Start>` child elements are
  not read.
- A `Real` variable's unit projects as an ISQ quantity type only when it resolves to
  coherent base exponents; non-coherent units (`km`, `degC`) and array element units stay
  comments, and an input measured in such a unit is refused rather than converted.
- A trajectory samples scalar variables only; an array variable named by `fmi:series:` is
  refused, though scalar outputs at `stopTime` still answer arrays as before.
- `fmu` is an input format only.
