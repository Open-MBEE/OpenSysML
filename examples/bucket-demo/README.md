# Bucket demo: a requirement checked along a continuous run

[`bucket.sysml`](bucket.sysml) is a 10-litre bucket under a running tap, written for one
question: **does a requirement a part satisfies hold at every instant of a continuous
behavior the part performs, not only where it starts?** Water runs in at a constant rate and leaks out in proportion
to how much the bucket holds, so the volume `V` follows one differential equation:

```text
dV/dt = inflow - leak * V        V(0) = 0
```

```sysml
requirement def NeverOverflows {
    subject bucket : Bucket;
    require constraint { bucket.fill.stateSpace.elements#(1) <= bucket.capacity }
}

part def Bucket {
    attribute capacity : Real = 10.0;
    attribute inflow : Real default = 3.0;
    attribute leak : Real = 0.25;

    satisfy requirement neverOverflows : NeverOverflows;

    perform action fill : ContinuousStateSpaceDynamics, FixedStepDynamics {
        in :>> input : TapFlow = 1 [L] * VectorOf((inflow));
        :>> stateSpace : WaterVolume = 1 [L] * VectorOf((0.0));
        :>> timeStep = 0.5 [s];
        :>> stopTime = 20 [s];

        calc :>> getDerivative {
            in input : TapFlow;
            in stateSpace : WaterVolume;
            return : StateDerivative = (input - leak * stateSpace) / 1 [s];
        }
        // getOutput reports the volume
    }
}
```

The requirement is the bucket's, not the action's: `satisfy requirement` with no `by`
asserts it of each `Bucket` as its subject (SysML v2 7.21.4), and it reads the volume
through the `fill` the bucket performs. The bucket starts empty, so it is true where the
run begins. The volume
climbs towards `inflow / leak`, which is 12 litres with the tap at 3 litres a second:
the closed form `V(t) = 12 (1 - e^(-t/4))` passes 10 litres at `t = 4 ln 6 ≈ 7.17 s`.
Nothing in the declared values says so; only integrating the equation does.

The model states the dynamics with the `StateSpaceRepresentation` library and steps
them with the bundled `StateSpaceIntegration` library; it binds no integrator, so each
0.5 s step is classical fourth-order Runge–Kutta
([Running a continuous model](../../docs/guide/06-behavior.md#running-a-continuous-model)).

Build the binary once from the repository root:

```bash
make build-sysml
```

## 1. The model as declared

```bash
./bin/sysml -validate examples/bucket-demo/bucket.sysml
```

```text
✓ package BucketDemo
✓ examples/bucket-demo/bucket.sysml: no errors
```

The exit status is `0`: the model is well formed, and no static check integrates it.

## 2. The bucket at every step of the fill

`-engine check` performs `fill` on the bucket and evaluates what the bucket asserts of
itself at every state the run reaches, the initial sample and each integration step:

```bash
./bin/sysml -engine check -action "BucketDemo::Bucket::fill BucketDemo::bucket" \
  examples/bucket-demo/bucket.sysml
```

```text
✗ Action BucketDemo::Bucket::fill: violation (41 states, 40 moves, depth 40)
  violation: satisfy neverOverflows is false after 15 moves (probability 1)
  outcome: input = ⟨3.0⟩ [L]; output = ⟨11.919143723063272⟩ [L]; stateSpace = ⟨11.919143723063272⟩ [L]; stopTime = 20 [s]; this.capacity = 10.0; this.inflow = 3.0; this.isSolid = true; this.leak = 0.25; time = 20.0 [s]; timeStep = 0.5 [s]
  standing: violated (witnessed: 41 states, 40 moves searched, checking satisfy neverOverflows)
```

The exit status is `1`. Fifteen steps of 0.5 s is `t = 7.5 s`, the first sample after
the true crossing at 7.17 s, and the volume the run ends on agrees with the closed form
`12 (1 - e^(-5)) = 11.9191…`. Add `-check-witness DIR` to write the run that breaks the
requirement.

Running the action with `-trace` instead records one `state:` line per sample, among
the evaluations behind it, up to the sample that breaks the requirement; the run stops
there with exit status `2`:

```bash
./bin/sysml -instantiate BucketDemo::bucket \
  -action "BucketDemo::Bucket::fill BucketDemo::bucket" -trace examples/bucket-demo/bucket.sysml \
  2>&1 | grep -E 'state:|execution failed'
```

```text
[trace] state: fill t=0.0 x=⟨0.0⟩ [L] y=[⟨0.0⟩ [L]]
[trace] state: fill t=0.5 x=⟨1.4100341796874998⟩ [L] y=[⟨1.4100341796874998⟩ [L]]
...
[trace] state: fill t=7.0 x=⟨9.91470443779384⟩ [L] y=[⟨9.91470443779384⟩ [L]]
[trace] state: fill t=7.5 x=⟨10.15973260591562⟩ [L] y=[⟨10.15973260591562⟩ [L]]
sysml: execution failed: satisfaction satisfy neverOverflows: require condition evaluated to false: bucket.fill.stateSpace.elements#(1) <= bucket.capacity
```

## 3. The control: the tap turned down

`gentleBucket` is the same bucket with `inflow` redefined to 2 litres a second, so the
volume settles at `2 / 0.25 = 8` litres. The same search finds no state where the
requirement is false:

```bash
./bin/sysml -engine check -action "BucketDemo::Bucket::fill BucketDemo::gentleBucket" \
  examples/bucket-demo/bucket.sysml
```

```text
✓ Action BucketDemo::Bucket::fill: no violation, exhaustive (41 states, 40 moves, depth 40)
  outcome: input = ⟨2.0⟩ [L]; output = ⟨7.946095815375514⟩ [L]; stateSpace = ⟨7.946095815375514⟩ [L]; stopTime = 20 [s]; this.capacity = 10.0; this.inflow = 2.0; this.isSolid = true; this.leak = 0.25; time = 20.0 [s]; timeStep = 0.5 [s]
  standing: outcomes (bounded over schedules: 41 states, 40 moves searched, checking satisfy neverOverflows)
```

The exit status is `0`, so the violation above is the tap's and not an artifact of
running the dynamics. The verdict covers the 20 s the model runs for, at the samples
the 0.5 s step takes.

The vectors carry `[L]` as the unit of volume; the model does not state the per-second
units of `inflow` and `leak`, which the comments in the source name.
