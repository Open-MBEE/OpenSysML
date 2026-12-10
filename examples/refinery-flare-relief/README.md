# Refinery flare and relief system

A SysML v2 example of the flare and relief system of an oil refinery. Relief valves on a crude unit, a catalytic cracker and a hydrocracker discharge to a common flare header. A knockout drum removes liquid, a flare gas recovery unit returns routine gas to fuel gas through a liquid seal, and emergency loads burn at an elevated, steam-assisted flare with monitored pilots.

Load the directory as one model: the eight `.sysml` files import each other. The model has 11 named views.

| File                 | Content                                                                                           |
| -------------------- | ------------------------------------------------------------------------------------------------- |
| `types.sysml`        | Relief, flare gas, slop, utility and signal items with their port definitions                     |
| `components.sysml`   | Relief devices and their specializations, header, drums, stack, tip, pilots, instruments, control |
| `system.sysml`       | Five assemblies, 34 connections, the capacity budget, behaviors allocated to equipment, context   |
| `requirements.sysml` | 12 requirement definitions, 18 applied requirements, satisfaction and verification declarations   |
| `behavior.sysml`     | Relief event and pilot relight actions; operating modes and transitions                           |
| `use-cases.sysml`    | Board operator, field operator and environmental engineer objectives                              |
| `sequence.sysml`     | Power failure relief and pilot flame-out interactions                                             |
| `views.sysml`        | Structure, definition, requirement, action, state, use case and sequence views                    |

## Views

- **context**: the flare system with fuel gas, steam, utility water, slop and the control room.
- **flareSystem**: collection, liquid handling, recovery, combustion and control with their connections.
- **reliefSource**: protected equipment, its relief valve and the tail pipe.
- **definitions**: component definitions and relief device specialization.
- **requirements**: the applied requirements and the parts that satisfy them.
- **reliefEvent**, **pilotRelight**: declared action order and item flows.
- **operatingModes**: in service or turnaround. In service there are two concurrent regions: the relief mode is standby, recovering, smokeless flaring or emergency flaring; the pilot status is out or proven, so a relight changes only the pilot status. A turnaround leaves both, so no pilot is proven on gas-freed equipment.
- **useCases**, **powerFailureSequence**, **pilotFlameOutSequence**.

## Checking the requirements

From the repository root:

```bash
./bin/sysml -strict -validate examples/refinery-flare-relief
printf '%%instantiate FlareSystem::refinery\n%%validate refinery\n' | ./bin/sysml examples/refinery-flare-relief
```

The second command evaluates the 18 satisfaction assertions and the flare capacity budget against the declared values and reports each verdict. Change a value, for example the crude unit valve's `builtUpBackPressurePercent` from 8 to 14, to see the back pressure requirement fail.

## Running the operating modes

```bash
printf '%%state FlareBehavior::FlareOperatingMode\n%%current\n%%send FlareBehavior::PilotFlameProven\n%%step\n%%send FlareBehavior::ShutdownRequested\n%%step\n%%current\n%%send FlareBehavior::TurnaroundComplete\n%%step\n%%current\n' | ./bin/sysml examples/refinery-flare-relief
```

The three `%current` lines read `standby | pilotOut`, `turnaround` and `standby | pilotOut`: the system starts, and restarts after a turnaround, with the header purged and the pilots still to be lit and proven. `ShutdownRequested` is accepted only in standby.

## Scope

Limits follow common refinery practice for pressure-relieving and flare systems (for example API Standards 520, 521 and 537). All numbers are illustrative and are not a design basis. Attributes are scalar values with the unit in the name; this is not a dimensional-analysis, hydraulic or radiation model. Verification cases are declarations, not test evidence.
