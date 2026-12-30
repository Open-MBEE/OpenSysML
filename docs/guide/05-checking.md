# 5. Expressions, calculations, constraints and requirements

This chapter describes what the runtime evaluates and how each kind of check reports its result.
A constraint declared on a definition is checked against the object that carries it, so
instantiate the definition first if you want a verdict about a concrete value rather than a
default. When several objects the session holds carry it — two `%instantiate`s of one name leave
the first object reachable as `#<id>`, and a multi-valued part holds one carrier per element — the
check names them (`car.wheels[1]`, `car.wheels[2]`, `#1.wheels[1]`, …) and asks you to pick one,
with `%eval in car.wheels[2] : ...` or `%eval in #1 : ...`.

## Expressions

**Literals:**
```sysml
attribute x = 42;              // Integer
attribute y = 3.14;            // Real
attribute flag = true;         // Boolean
attribute name = "System";     // String
```

**Operators:**
```sysml
attribute sum = 10 + 5;        // Arithmetic
attribute product = 3 * 7;
attribute comparison = x > 10; // Relational
attribute logic = flag and true; // Boolean
```

**Feature References:**
```sysml
part def Wheel {
    attribute diameter = 16.0;
}

part Vehicle {
    part wheel : Wheel;
    attribute wheelDiameter = wheel.diameter; // Feature chain
}
```

## Composite structures

```sysml
private import ScalarValues::*;

part def Engine {
    attribute power : Real default = 200.0;
}

part def Car {
    part engine : Engine {
        :>> power = 250.0;  // Redefine nested feature
    }
}
```

Instantiate and inspect:
```sysml
sysml> %instantiate Car
✓ Created instance of Car
  ID: 1
  Use %features Car to inspect

sysml> %features Car
Instance: Car (ID: 1)
Features:
  engine = Instance(ID: 2)
    power = 250.0
    ownedPorts = []
…
  ownedPorts = []
…
```

(The `…` stand for the library features every part carries, listed after the model's own;
see [your first model](02-first-model.md#at-the-prompt).) The nested engine is an object of its
own. Reach it by a path from the object that holds it, or by the id it was given, and read a
value from it the same way:
```sysml
sysml> %features Car.engine
Instance: Car.engine (ID: 2)
Features:
  power = 250.0
…

sysml> %eval in #2 : power * 2
✓ power * 2 (on #2 ID: 2)
  = 500.0
```

An element of a multi-valued part is picked by index counted from 1, `System.wheels[3]`; see
[addressing an object](04-repl.md#addressing-an-object).

## Multiplicity

```sysml
part System {
    part sensors : Sensor[0..10];  // 0 to 10 sensors
    part wheels : Wheel[4];         // Exactly 4 wheels
}
```

A multi-valued feature is **unique** unless it says `nonunique`: no two of its values may be
equal, whatever its order. Repeats need the keyword.
```sysml
package Readings {
    private import ScalarValues::*;
    attribute channels : Integer[*] ordered = (3, 1, 2);            // fine, order kept
    attribute levels : Integer[*] = (1, 1, 2);                      // error
    attribute samples : Real[*] nonunique = (0.5, 0.5, 0.7);        // fine, three values
}
```
```
readings.sysml:4:41: error[unique-feature-values]: 1 (an Integer) is written at positions 1 and 2 of a unique feature
```
The check reports a repeat it can decide from the text; one that only appears when the model runs
— a value reaching a feature through another feature, an `assign`, a calc's argument or result —
is refused at that write with the same wording (`uniqueness violation`), and the feature keeps the
value it had. Nothing is dropped silently: a `(1, 1, 2)` is not quietly read as `(1, 2)`. A
`Collections::Set` or `Map` is the exception, since throwing away repeats is what a set does.

## Casts, the unbounded value and metadata

**Casts:** `x as T` selects rather than converts. It yields `x` where `T` classifies the value `x`
is, and the empty sequence where it does not; a sequence is cast element by element, keeping the
elements `T` classifies in their order. An object is kept by every classifier it is an instance of,
its type's generalizations included.

A scalar is of the type it is written or computed in and of that type's supertypes, never of a
narrower one by the number it happens to hold: `4` is an `Integer`, so also a `Rational`, a `Real`
and a `Number`; `4.0` is a `Rational` and not an `Integer`, and so is `6 / 3`, since dividing two
integers yields a `Rational`. `x istype T`, `x hastype T`, `x @ T`, `x as T` and a feature's type
all judge a value by that one rule, so `4.0 istype Integer` is `false`, `4.0 as Integer` is empty,
and `attribute whole : Integer = 4 / 2` is refused (by the checker, where the value is a quotient;
at evaluation, where a whole `Real` reaches an `Integer` feature). `hastype` names the value's own
type alone: `4 hastype Rational` is `false` while `4 istype Rational` is `true`.

```sysml
sysml> package Payload {
  ...>     private import ScalarValues::*;
  ...>     part def Instrument;
  ...>     part def Camera :> Instrument;
  ...>     part navCam : Camera;
  ...>     part probe : Instrument;
  ...>     ref part cameras : Camera[0..*] = (navCam, probe) as Camera;
  ...>     attribute whole : Integer[0..*] = (1.0, 2, 3.0) as Integer;
  ...>     attribute reals : Real[0..*] = (1.0, 2, 3.0) as Real;
  ...> }
✓ package Payload

sysml> %eval Payload::whole
✓ Payload::whole
  = [2]

sysml> %eval Payload::reals
✓ Payload::reals
  = [1.0, 2, 3.0]

sysml> %eval Payload::cameras
✓ Payload::cameras
  = [Instance(ID: 1)]

sysml> %eval 2.5 as ScalarValues::Integer
✓ 2.5 as ScalarValues::Integer
  = []
```

Declare a feature that holds a cast result `[0..1]` or `[0..*]`: a cast that selects nothing is
empty, which a feature of multiplicity `[1]` cannot hold. The checker warns where a cast can only
be empty because the operand's type and the target are unrelated.

**Converting a number:** the conversions are library functions, not casts. `RationalFunctions::ToInteger`
and `RealFunctions::ToInteger` truncate toward zero, so pair them with `RealFunctions::round`, `floor`
or `ceiling` where rounding is meant; `IntegerFunctions::ToNatural` refuses a negative integer.
Declare the feature `Rational` or `Real` instead where the quotient itself is the value wanted.

```sysml
sysml> package Counts {
  ...>     private import ScalarValues::*;
  ...>     attribute quotient : Rational = 6 / 3;
  ...>     attribute converted : Integer = RationalFunctions::ToInteger(6 / 3);
  ...>     attribute rounded : Integer = RealFunctions::ToInteger(RealFunctions::round(7 / 2));
  ...>     attribute count : Natural = IntegerFunctions::ToNatural(RationalFunctions::ToInteger(6 / 3));
  ...> }
✓ package Counts

sysml> %eval Counts::quotient
✓ Counts::quotient
  = 2.0

sysml> %eval Counts::converted
✓ Counts::converted
  = 2

sysml> %eval Counts::rounded
✓ Counts::rounded
  = 4
```

A user-declared scalar type (`attribute def Even :> Integer;`) marks no evaluated value, so a bare
`5 as Even` cannot be decided by the value and is reported rather than answered empty; a value read
from a feature declared `Even` is kept, the declaration being what states it is one. `Natural` and
`Positive` are read the same way: their bounds refuse `-1` and `0`, and `7 as Natural` on a bare
integer is reported, while `n as Natural` on `attribute n : Natural = 7` keeps `7`.

**The unbounded value:** `*` is a value of its own, not a large number (KerML types it as a
`Positive` greater than all the integers). It exceeds every finite number, equals itself and prints
as `*`, and whatever that ordering decides is answered, in the operator notation and the function
notation alike: `* > 1`, `'>'(*, 1)`, `* == *`, `max(*, 1)` (`*`), `min(*, 1)` (`1`), `abs(*)`,
`ToString(*)` (`"*"`) and unary `+`. Beside a feature the model leaves open, `max(*, u)` is still `*`
and the ordering stays open. `*` is the positive infinity of KerML's extended numbers and `-*` the
negative one, below every number: an `Integer`, a `Rational` and a `Real`, but no `Natural`.
Arithmetic over them answers what the extended reals determine — `* + 1` is `*`, `1 - *` is `-*`,
`2 / *` is the Rational `0.0`, `(-*) ** 3` is `-*` — and an indeterminate form (`* - *`, `0 * *`, `* / *`,
`* ** 0`, any `%`) is an error naming it, as a division by zero is.

```sysml
sysml> package Budget {
  ...>     private import ScalarValues::*;
  ...>     attribute passLimit : Natural = *;
  ...>     attribute withinLimit : Boolean = 40 < passLimit;
  ...> }
✓ package Budget

sysml> %eval Budget::withinLimit
✓ Budget::withinLimit
  = true

sysml> %eval 1 - *
✓ 1 - *
  = -*

sysml> %eval * - *
error: evaluation failed: arithmetic domain error: * - * is undefined in the extended reals
```

**Metadata:** `elem.metadata` is the sequence of metadata `elem` owns, one object per
annotation in the order written — a prefix or inline `@` annotation, and not an `about elem`
usage declared in another element (`metadata m : M about elem;` or `@M about elem;`), which is owned
where it is written — each carrying the values its body binds over the defaults its
`metadata def` declares — followed by one *reflective metaobject* of the element's own
metaclass (KerML §8.3.4.8.15), so the metadata of an element nothing annotates is that one
metaobject, not the empty sequence. The library types the sequence as `Metaobject`, so cast an
annotation to its `metadata def` before reading the values it binds; `x meta T` is the shorthand
for `x.metadata as T`, and the metaclass's own features (`name`, `qualifiedName`, `owner`,
`isAbstract`, …) read off the metaobject through ordinary member access.

```sysml
sysml> package Provenance {
  ...>     private import ScalarValues::*;
  ...>     metadata def Heritage { attribute mission : String; attribute flown : Boolean default true; }
  ...>     part def Camera;
  ...>     part navCam : Camera { @Heritage { mission = "Cassini"; } }
  ...>     part sciCam : Camera;
  ...> }
✓ package Provenance

sysml> %eval (Provenance::navCam.metadata#(1) as Provenance::Heritage).mission
✓ (Provenance::navCam.metadata#(1) as Provenance::Heritage).mission
  = "Cassini"

sysml> %eval (Provenance::navCam.metadata#(1) as Provenance::Heritage).flown
✓ (Provenance::navCam.metadata#(1) as Provenance::Heritage).flown
  = true

sysml> %eval Provenance::sciCam.metadata
✓ Provenance::sciCam.metadata
  = [meta(Provenance::sciCam : SysML::Systems::PartUsage)]

sysml> %eval Provenance::sciCam.metadata#(1).name
✓ Provenance::sciCam.metadata#(1).name
  = "sciCam"
```

**Extents:** `all T` (KerML's extent operator) is the ordered sequence of the instances of `T`
the run has — every object the definition classifies, nested usages included, in declaration
order; for an enumeration, its literals; for a variation, the variants it declares. It is the
run's extent, so a scalar or structured data type (`all Integer`, `all Point`) is refused, since
a run creates no data values to enumerate, and a `filter` or metadata value built on `all T` is
diagnosed rather than evaluated.

```sysml
sysml> package Fleet {
  ...>     private import ScalarValues::*;
  ...>     part def Car { attribute seats : Integer; }
  ...>     part sedan : Car { :>> seats = 5; }
  ...>     part coupe : Car { :>> seats = 2; }
  ...>     enum def Color { red; green; blue; }
  ...> }
✓ package Fleet

sysml> %eval (all Fleet::Car).seats
✓ (all Fleet::Car).seats
  = [5, 2]

sysml> %eval all Fleet::Color
✓ all Fleet::Color
  = [Color::red, Color::green, Color::blue]

sysml> %eval all Integer
error: evaluation failed: unbounded extent: Integer is a data type, whose values are not enumerated (only an enumeration's literals are)
```

## Quantities and units

A quantity is a magnitude with a unit, `3 [SI::km]`, and arithmetic over quantities composes
units: a product multiplies them, a quotient divides them, a power raises them. The result is
reported in the coherent unit the library declares for its dimension rather than the expression
it was composed by, and a prefix on an input folds into the magnitude — `3 [km] / 2 [s]` is
`1500.0 [SI::'m/s']`, not `1.5 [km/s]`. The reduction reads the library's `MeasurementReferences`
data and nothing else: a unit's `unitPowerFactors`, its `unitConversion`, and the prefixes of
`SIPrefixes`, so a `DerivedUnit` a model declares reduces the same way as one of `SI`'s.

```sysml
sysml> package Orbit {
  ...>     private import SI::*;
  ...>     private import ISQ::*;
  ...>     private import MeasurementReferences::*;
  ...>     attribute def GravParam :> Quantities::ScalarQuantityValue;
  ...>     attribute 'm³⋅s⁻²' : DerivedUnit {
  ...>         private attribute m3 : UnitPowerFactor[1] { :>> unit = SI::m; :>> exponent = 3; }
  ...>         private attribute s_2 : UnitPowerFactor[1] { :>> unit = SI::s; :>> exponent = -2; }
  ...>         attribute :>> unitPowerFactors = (m3, s_2);
  ...>     }
  ...>     calc def velocity { in a :> ISQ::acceleration; in t :> ISQ::time; return v :> ISQ::speed = a * t; }
  ...>     calc def orbital { in mu : GravParam; in r :> ISQ::length; return v :> ISQ::speed = (mu / r)^(1/2); }
  ...>     calc def perMass { in f :> ISQ::force; in m :> ISQ::mass; return a :> ISQ::acceleration = f / m; }
  ...> }
✓ package Orbit

sysml> %calc Orbit::velocity(9.80665 [SI::'m⋅s⁻²'], 311 [SI::s])
✓ Orbit::velocity(9.80665 [SI::'m⋅s⁻²'], 311 [SI::s])
  = [3049.86815 [SI::'m/s']]
  standing: value (observed: 1 run under reverse)

sysml> %calc Orbit::orbital(3.986E14 [Orbit::'m³⋅s⁻²'], 6563 [SI::km])
✓ Orbit::orbital(3.986E14 [Orbit::'m³⋅s⁻²'], 6563 [SI::km])
  = [7793.229127559948 [SI::'m/s']]
  standing: value (observed: 1 run under reverse)

sysml> %calc Orbit::perMass(10 [SI::N], 2 [SI::kg])
✓ Orbit::perMass(10 [SI::N], 2 [SI::kg])
  = [5.0 [SI::'m⋅s⁻²']]
  standing: value (observed: 1 run under reverse)
```

Every verdict a check produces — a `%calc` value, a `%constraint` or `%requirement` pass — ends
with a `standing:` line naming the engine that answered and how strong the evidence is: here one
execution under the default `reverse` scheduling policy ([Analysis
engines](../reference/cli.md#analysis-engines)).

The unit chosen is the one the library declares for the dimension, `SI::'m/s'` over a synonym a
model declares. Where the library declares several units of one dimension that measure
different kinds of quantity — `J` for energy and `N⋅m` for torque — the type of the feature
the value is bound to decides: `attribute work : EnergyValue = 3 [N] * 2 [m]` reads
`6 [SI::J]`, `attribute torque : TorqueValue = 3 [N] * 2 [m]` reads `6 [SI::'N⋅m']`, and the
same product bound to no quantity kind reads over the base units, `6 [SI::'kg⋅m²⋅s⁻²']`. A
value that reduces to dimension one is a plain number (`6 [km] / 3 [km]` is `2.0`); a product
the library declares no unit for stays over its base units (`2 [kg] * 3 [K]` is `6 [K*kg]`); one
over a dimension-one unit such as `rad` keeps that unit, since the reduction would lose it; and a
unit written as one name (`3 [km]`, `400 [cm]`) is kept as written. The magnitude changes only
by the exact scale factor of the reduction — never by the choice of spelling.

`MeasurementReferences::one`, the library's dimensionless unit, is the identity of the unit
product: a factor written in it leaves the product (`0.7 [one] * 800 [W]` is `560.0 [W]`,
`800 [W] / 0.5 [one]` is `1600.0 [W]`), a product of nothing but `one` is `one`
(`2 [one] * 3 [one]` is `6 [one]`), and the rest folds as if the factor were not there — an
efficiency declared `attribute :>> efficiency = 0.7 [one];` reads `67200.0 [SI::J]` in
`power * duration * efficiency` bound to an `EnergyValue`, the same as `0.7` with no unit. The
identity a product absorbed is the unit again once every other unit cancels, however the
operations are grouped: `(2 [one] * 3 [m]) / 3 [m]` and `2 [one] * (3 [m] / 3 [m])` are both
`2.0 [one]`, where `3 [m] / 3 [m]` alone is the plain number `1.0`. When only the length units cancel,
`(3 [rad] * 1 [km]) / 1 [m]` keeps the radian and reads `3000.0 [rad]`, just like
`3 [rad] * (1 [km] / 1 [m])`. The identity is recognised
by the unit's structure — a plain `DimensionOneUnit` at scale one — not by its name, so a
dimension-one unit of another kind (`rad`, `sr`) or one that scales `one` by a `unitConversion`
(a percent) is kept in the product like `rad` is, while a unit a model declares as
`attribute unity : DimensionOneUnit = one;` is the same identity as `one`.

Writing a quantity to a feature typed by a quantity kind checks its reduced dimension, not its
spelling: `10 [N] / 2 [kg]` is admitted to an `AccelerationValue`, and an `L·T^-1` value written
to one is refused as a `type mismatch` naming both dimensions. See
[Behavior](06-behavior.md) for the same rule over `assign`. An argument is bound to the
parameter it fills, and that binding is judged like an explicit `bind`: `sum(robots.mass)`
handing `MassValue`s to `RealFunctions::sum`, declared over `Real`, draws the validation warning
`Bound features should have conforming types` at the argument, as the SysML v2 pilot reports it;
`QuantityCalculations::sum` is the sum declared over quantities, and takes them silently.

### Choosing a unit system

A sum or difference is in its left operand's unit, so `1 ['in'] + 25.4 [mm]` is `2.0 ['in']`
and `25.4 [mm] + 1 ['in']` is `50.8 [mm]`, while a product, quotient or power is in the coherent
SI unit. `sysml -unit-system si` or `-unit-system us-customary` reports every computed quantity
in one system instead, whatever the expression's shape; it is off unless asked for, and the
output without it is unchanged. It is a reporting setting: the model evaluates exactly as it does
without it, and the conversion is made when a result is shown, so no value and no verdict
depends on the system. `QuantityCalculations::ToInteger(1 [ft] + 1 [ft])` and
`(1 [ft] + 1 [ft]).num` are `2` under either system, as they are without the flag, and a
constraint that reads them holds or fails the same way.

| Expression | No flag | `-unit-system si` | `-unit-system us-customary` |
|---|---|---|---|
| `1 ['in'] + 25.4 [mm]` | `2.0 ['in']` | `0.0508 [SI::m]` | `1/6 [USCustomaryUnits::ft]` |
| `25.4 [mm] + 1 ['in']` | `50.8 [mm]` | `0.0508 [SI::m]` | `1/6 [USCustomaryUnits::ft]` |
| `(3 [ft]) ** 2` | `0.83612736 [SI::'m²']` | `0.83612736 [SI::'m²']` | `9.0 [USCustomaryUnits::'ft²']` |
| `20 ['°C'] + 5 [K]` | `25 ['°C']` | `25 ['°C']` | `45.0 [USCustomaryUnits::'°R']` |
| `1 [ft] + 1 [ft]` | `2 [ft]` | `0.6096 [SI::m]` | `2 [ft]` |
| `2 [A] * 3 [s]` | `6 [SI::C]` | `6 [SI::C]` | `6 [SI::C]` |

A result already in a unit of the system's scale keeps the unit it has: a temperature difference
in `°C` is a kelvin by another name, and a sum of feet is already in feet. Under `us-customary` a
result is reported in the unit of `USCustomaryUnits` preferred for its quantity
kind: `ft`, `lb`, `lbf`, `°R`, `ft²`, `ft³`, `ft/s`, `ft/s²`, `ft⋅lbf`, `lbf⋅ft`, `ft⋅lbf/s`,
`lbf/in²`, `lb/ft³`, `ft³/s`, `lb/s` and `lbf⋅s/ft²`. The conversion factors are the library's
own. A dimension the system has no preferred unit for, electric charge above, stays in the
coherent SI unit. Where two units share a dimension the declared type of the feature holding the
result decides: `attribute e : EnergyValue = 10 [lbf] * 2 [ft]` is `20.0 [USCustomaryUnits::'ft⋅lbf']`
and the same product held as a `MomentOfForceValue` is `20.0 [USCustomaryUnits::'lbf⋅ft']`. A
bare `10 [lbf] * 2 [ft]` states no kind, so the system does not guess one: it stays
`27.116361312 [SI::'kg⋅m²⋅s⁻²']`, as without the flag. A result in one named unit states its kind
by that unit: `1 ['ft⋅lbf'] + 1 ['ft⋅lbf']` is an energy, reported as `2 ['ft⋅lbf']` under
`us-customary` and `2.7116361312 [SI::J]` under `si`, and `1 [J] + 1 [J]` is `2 [J]` under `si`.

The system reports computed magnitudes only. A literal keeps the unit it is written in, so
`attribute len : LengthValue = 1 [SI::m]` reads `1 [SI::m]` under either system.
`QuantityCalculations::ConvertQuantity(x, mm)` answers in `mm`: it is the local override when
the system's unit is not the one wanted. A point on a scale (`20 ['°C_abs']`), a cyclic value, a
vector measured in a coordinate frame, a tensor built over a measurement reference and a number
of dimension one keep their own references; a computed vector or tensor that states none is
reported component by component. A magnitude the system's unit cannot hold within the run's
integer bound is reported as evaluated. The service takes the same setting as `unit_system` on
`Evaluate`, `EvaluateCalc`, `ExecuteAction` and `RunAnalysis`, and the MCP `evaluate`,
`evaluate_calc`, `execute_action` and `run_analysis` tools as `unitSystem`; each names the system
in its answer.

## Arrays, sets and tensors

**Arrays:** a `Collections::Array` is one value of a fixed shape — `dimensions` gives the length
of each axis and `elements` the flattened elements in row-major order, the last index varying
fastest — and `rank` and `flattenedSize` are read from that shape. The library declares only
`Array`; a matrix, a tensor of plain numbers or a grid of some element type is a specialization
the model declares itself, and a usage of it is shaped by redefining `dimensions` and `elements`.
`CollectionFunctions::'array#'` takes one index per dimension, counted from 1.

```sysml
sysml> package Grid {
  ...>     private import ScalarValues::*;
  ...>     private import Collections::*;
  ...>     private import CollectionFunctions::*;
  ...>     attribute def Matrix :> Array {
  ...>         attribute :>> elements : Real;
  ...>     }
  ...>     attribute m : Matrix {
  ...>         :>> dimensions = (2, 2);
  ...>         :>> elements = (1.0, 2.0, 3.0, 4.0);
  ...>     }
  ...>     attribute corner = 'array#'(m, (2, 1));
  ...>     attribute n = m.flattenedSize;
  ...> }
✓ package Grid

sysml> %eval Grid::m
✓ Grid::m
  = Array(2, 2)[1.0, 2.0, 3.0, 4.0]

sysml> %eval Grid::m.rank
✓ Grid::m.rank
  = 2

sysml> %eval Grid::corner
✓ Grid::corner
  = 3.0

sysml> %eval Grid::n
✓ Grid::n
  = 4
```

Typing `m : Matrix` without declaring `Matrix` is an unresolved reference, in this
implementation and in the SysML v2 pilot alike. A `TensorQuantityValue` — a tensor of quantities
with a unit per component — is a different library type, built as shown under *Tensors* below.

**Sets:** the library declares the elements of a `Collections::Set` unique and unordered, so a
`Set` holds a set: the elements it was given with every repeat dropped and no order of its own.
Two sets holding the same elements are equal however they were written, and a set prints as
`Set{…}` in a canonical order. `Bag` and `OrderedSet` keep their repeats or their order, and are
sequences.

```sysml
sysml> package Bands {
  ...>     private import ScalarValues::*;
  ...>     private import Collections::*;
  ...>     private import CollectionFunctions::*;
  ...>     attribute requested : Set { :>> elements = ("X", "Ka", "X", "S"); }
  ...>     attribute licensed : Set { :>> elements = ("S", "X", "Ka"); }
  ...>     attribute same : Boolean = requested == licensed;
  ...> }
✓ package Bands

sysml> %instantiate Bands::requested
✓ Created instance of Bands::requested
  ID: 1
  Use %features Bands::requested to inspect

sysml> %features Bands::requested
Instance: Bands::requested (ID: 1)
Features:
  elements = Set{"Ka", "S", "X"}

sysml> %eval Bands::same
✓ Bands::same
  = true

sysml> %eval CollectionFunctions::size(Bands::requested)
✓ CollectionFunctions::size(Bands::requested)
  = 3
```

**Tensors:** a `TensorQuantityValue` of any rank is built by `TensorCalculations::'['` from a flat
sequence of numbers and a `TensorMeasurementReference` whose `dimensions` give the shape, in
row-major order with the last index varying fastest. `#` takes one index per dimension, counted
from 1, and refuses an index outside the shape or the wrong number of them; `+`, `-` and the
scalar multiplications keep the shape component by component.

```sysml
sysml> package Stress {
  ...>     private import ScalarValues::*;
  ...>     private import ISQ::*;
  ...>     private import SI::*;
  ...>     private import Quantities::*;
  ...>     private import MeasurementReferences::*;
  ...>     private import TensorCalculations::*;
  ...>     attribute ref3 : TensorMeasurementReference {
  ...>         :>> dimensions = (2, 2, 2);
  ...>         :>> mRefs = (Pa, Pa, Pa, Pa, Pa, Pa, Pa, Pa);
  ...>     }
  ...>     attribute field : TensorQuantityValue = '['((1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0), ref3);
  ...>     attribute cell = field#(2, 1, 1);
  ...>     attribute rank = field.order;
  ...> }
✓ package Stress

sysml> %eval Stress::field
✓ Stress::field
  = Tensor(2, 2, 2)[1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0] [Pa]

sysml> %eval Stress::cell
✓ Stress::cell
  = 5.0 [Pa]

sysml> %eval Stress::rank
✓ Stress::rank
  = 3
```

## Calculations, constraints and requirements

**Calculations:**
```sysml
sysml> calc distance {
  ...>     in x;
  ...>     in y;
  ...>     x * x + y * y
  ...> }
✓ calc distance

sysml> %calc distance 3 4
✓ distance(3, 4)
  = [25]
  standing: value (observed: 1 run under reverse)
```

**Library functions:**

The KerML function libraries (`RealFunctions::sqrt`, `SequenceFunctions::size`,
`NumericalFunctions::sum`, …) are ordinary library packages, and an expression reaches one of
their functions by the same rule the checker applies to every name: the qualified name resolves
anywhere, and the bare name resolves only where the model imports the package that declares it.
Evaluation follows the checker, so a call the checker reports as an unresolved reference does not
evaluate either; the error names the qualified spellings the call may have meant, and importing
one of those packages makes it resolve.

```sysml
sysml> package Demo {
  ...>     attribute wheels : ScalarValues::Integer[*] = (1, 2, 3, 4);
  ...>     attribute wheelCount = wheels->size();
  ...> }
3:36: error[unresolved]: unresolved reference: size — did you mean SequenceFunctions::size or CollectionFunctions::size?
    attribute wheelCount = wheels->size();
                                   ^~~~

sysml> %eval Demo::wheelCount
error: evaluation failed: unresolved reference: size — did you mean SequenceFunctions::size or CollectionFunctions::size?

sysml> %eval SequenceFunctions::size(Demo::wheels)
✓ SequenceFunctions::size(Demo::wheels)
  = 4

sysml> package Demo {
  ...>     private import SequenceFunctions::*;
  ...>     attribute wheels : ScalarValues::Integer[*] = (1, 2, 3, 4);
  ...>     attribute wheelCount = wheels->size();
  ...> }
✓ package Demo
note: added to the existing package Demo, replacing attribute wheels, attribute wheelCount

sysml> %eval Demo::wheelCount
✓ Demo::wheelCount
  = 4
```

A `calc` the model declares under a library function's name is what a call resolves to, even where
the library is also imported. `%builtins` lists every function the build evaluates, each with the
package an `import` must name for its bare name to resolve.

A `calc def` may also delegate its evaluation to an external tool rather than a body: imported
from an FMI model (`-convert sysml model.fmu`), its evaluation runs the FMU through the
`tool:fmi` engine and the runner `OPENSYSML_FMI_RUNNER` names — see
[FMI models (FMUs)](../reference/fmi.md).

**Calculations as values:**

A `calc` usage or an `in calc` parameter named where a value is expected is a *function value*:
the calculation, together with whatever it closes over. It is passed as an argument, held in a
feature, compared with `==`, and invoked by the parameter that receives it; reading it on its own
answers the function, named by its declaration.

```sysml
sysml> package Gains {
  ...>     private import ScalarValues::*;
  ...>     calc def Square { in v : Real; return : Real = v * v; }
  ...>     calc square : Square;
  ...>     calc def Apply { in calc f { in v : Real; return : Real; } in a : Real; return : Real = f(a); }
  ...> }
✓ package Gains

sysml> %calc Gains::Apply(Gains::square, 3.0)
✓ Gains::Apply(Gains::square, 3.0)
  = [9.0]
  standing: value (observed: 1 run under reverse)

sysml> %eval Gains::square
✓ Gains::square
  = Gains::square
```

A `calc def` is a definition, not a feature, so a function is passed through a `calc` usage of it
rather than by naming the definition: `Apply(Square, 3.0)` is accepted here but refused by the
reference implementation as `Must be a valid feature`. A nested `calc` closes over the
features around it, and `SampledFunctions::Sample` from the analysis library takes a function value
and tabulates it over a domain.

**Collection bodies:**

`collect`, `select` and `reduce` (`ControlFunctions`) take a body whose parameter is bound to each
element in turn. A `collect` is typed by what its body returns, not by the element type of the
collection it ran over, so its result can be declared with the body's type and a mismatch is
reported before anything runs. A body parameter that declares no type (`{ in i; i.mass }`) takes
the type of the collection's elements, so a member it does not have is reported as an
`unresolved member` at validation, not left for the run to discover.

Typing a `collect` or a `reduce` by its body, and an untyped body parameter by the elements, is an
OpenSysML extension: the specification types each `Anything`. A mismatch found only through such an
inferred type is therefore a warning, and a model that is accepted only because of one — a member
read through an untyped parameter, a `when` condition that is a `collect` — draws a warning with a
quick fix that writes the type (`in i : Instrument`), which is an error under
[`-strict`](03-command-line.md#strict-conformance). A mismatch the specification's typing confirms
stays an error, and so does one it cannot judge yet because an untyped parameter in the same
document leaves a member unresolved under it; typing that parameter makes it a warning. A selection
(`xs.?{…}`) and an indexed element (`xs#(1)`) keep the collection's type by the specification itself
and are checked as before.

```sysml
sysml> package Rollup {
  ...>     private import ScalarValues::*;
  ...>     private import ISQ::*;
  ...>     private import SI::*;
  ...>     private import ControlFunctions::*;
  ...>     part def Instrument { attribute mass : MassValue; }
  ...>     part navCam : Instrument { :>> mass = 4.0 [kg]; }
  ...>     part spectrometer : Instrument { :>> mass = 12.0 [kg]; }
  ...>     attribute masses : MassValue[0..*] = (navCam, spectrometer)->collect { in i : Instrument; i.mass };
  ...>     attribute total : MassValue = masses->reduce { in a : MassValue; in b : MassValue; a + b };
  ...> }
✓ package Rollup

sysml> %eval Rollup::total
✓ Rollup::total
  = 16.0 [kg]

sysml> package Rollup {
  ...>     attribute names : String[0..*] = (navCam, spectrometer)->collect { in i : Instrument; i.mass };
  ...> }
1:35: error[binding-connector-type-conformance]: cannot bind a value of type MassValue to a feature typed by String
	attribute names : String[0..*] = (navCam, spectrometer)->collect { in i : Instrument; i.mass };
                                  ^~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~
note: added to the existing package Rollup (its other members are kept)
```

**Constraints:**
```sysml
sysml> constraint ValidSpeed {
  ...>     65 > 0 and 65 <= 120
  ...> }
✓ constraint ValidSpeed

sysml> %constraint ValidSpeed
✓ Constraint ValidSpeed passed
  standing: holds (observed: 1 run under reverse)
```

**Requirements:**
```sysml
sysml> requirement SafetyReq {
  ...>     assume constraint { 65 > 0 }
  ...>     require constraint { 100 > 50 }
  ...> }
✓ requirement SafetyReq

sysml> %requirement SafetyReq
✓ Requirement SafetyReq satisfied
  standing: holds (observed: 1 run under reverse)
```

A requirement's assumptions are the antecedent of its claim: its result is
`allTrue(assumptions()) implies allTrue(constraints())` (SysML v2 §7.21.2), so a subject that fails
an `assume constraint` satisfies the requirement whatever its `require constraint`s read, and the
verdict says why it held — `vacuous: assumption t.enabled of requirement levelOk did not hold, so
it holds vacuously`. Denying such a requirement (`assert not requirement`, `assert not satisfy`) is
a violation naming the assumption, since the result it denies is true. A plain constraint's
`assume constraint` decides nothing: the constraint holds or fails on its required conditions alone.

**An object as a whole:**

`%constraint` and `%requirement` answer one named condition. `%validate <object>` answers every
assertion about an object and the objects it holds in turn, the structured
values of their attributes included, one given explicitly (`attribute limit : Limit = new Limit(5);`) as much as one the attribute holds of itself — each `assert
constraint` the carrier's type declares or inherits, each requirement usage it carries, and each
`satisfy` assertion whose subject is in the tree — one verdict per assertion per object, then
one about the object itself. The object is an [object reference](04-repl.md#addressing-an-object):
the name it was instantiated under, an id, or a path into what it holds. A usage no object is held
under yet is the object another one already reached by reference, or else is instantiated first, as
`%satisfy` finds the subjects of its assertions, so `%validate car` needs no `%instantiate` before
it and the order usages are validated in changes no verdict; a definition names no one object and
still needs one. A usage that denotes several objects, or none, is checked on an object made for the
check and goes on denoting what it did, also to a startup action of that object naming the usage.

The sweep also follows references. An object a `ref` usage is bound to is validated though the
object does not hold it, and so is what that object holds and references in turn. Each object is
checked once, under the first path that reaches it, so two references to one object, or references
that form a cycle, add no second verdict. A reference that is unbound, or bound to a value rather
than an object, adds nothing. A subject or a parameter is not followed: it is bound when its
requirement or behavior is evaluated, not by the object.

```sysml
sysml> package Fleet {
  ...>     part def Wheel {
  ...>         attribute pressure default = 32.0;
  ...>         assert constraint pressureOk { pressure >= 30.0 }
  ...>     }
  ...>     part def Car {
  ...>         attribute mass = 1500.0;
  ...>         part wheels : Wheel[2] {
  ...>             attribute :>> pressure = 20.0;
  ...>         }
  ...>         assert constraint massOk { mass < 2000.0 }
  ...>         requirement light { require constraint { mass < 1000.0 } }
  ...>     }
  ...>     part car : Car;
  ...> }
✓ package Fleet

sysml> %validate car
✓ assert constraint massOk holds (on Fleet::car ID: 1)
✗ requirement light fails (on Fleet::car ID: 1)
  Required condition evaluated to false: mass < 1000.0
✗ assert constraint pressureOk fails (on Fleet::car.wheels[1] ID: 2)
  Assertion evaluated to false: pressure >= 30.0
✗ assert constraint pressureOk fails (on Fleet::car.wheels[2] ID: 3)
  Assertion evaluated to false: pressure >= 30.0
✗ Fleet::car is not valid: 3 of 4 assertions fail
  standing: violated (witnessed: 1 run under reverse)

sysml> %validate car.wheels[1]
✗ assert constraint pressureOk fails (on Fleet::car.wheels[1] ID: 2)
  Assertion evaluated to false: pressure >= 30.0
✗ Fleet::car.wheels[1] is not valid: 1 of 1 assertion fails
  standing: violated (witnessed: 1 run under reverse)
```

The verdicts come root first, then each held object as the walk reaches it, and each names the
object it is about by the path from the one validated, a collection element by its position
(`wheels[2]`, counted from 1). A failed condition is printed as the tree that was evaluated, an
operand parenthesised only where its operator binds looser than the enclosing one — `a and (b or c)`
keeps its parentheses, `(a and b) or c` prints without them — so the text reads back as the
condition that was checked. The object is valid only when every assertion holds *and* every
object it holds was reached: an assertion that could not be evaluated — a feature no value
reaches — is reported as undecided with the reason, not as false, and leaves the object undecided
rather than valid; so does a walk cut short by an object graph that goes on without end. An
object no assertion is about decides nothing — `? Demo::crate states no assertion to validate` —
and is not shown valid either. A constraint declared without `assert` is a definition to check by
name, not an assertion about the object, and is not swept. The command line makes the same check with
[`-validate=<object>`](../reference/cli.md#command-reference), and a script with the
`ValidateInstance` RPC ([Python client example](../clients/python/verification.md#validating-an-object-as-a-whole)).

**Every usage of the model:**

`%validate-all` makes that check for every usage a package declares, so the assertions a usage
inherits from its definition are evaluated without naming the usage:

```
sysml> %validate-all
✓ assert constraint maxVelocity holds (on Plant::feedwaterPipe ID: 1)
✗ assert constraint maxPressureDrop fails (on Plant::feedwaterPipe ID: 1)
  Assertion evaluated to false: pressureDrop <= 0.005
✗ Plant::feedwaterPipe is not valid: 1 of 2 assertions fails
✓ assert constraint maxVelocity holds (on Plant::steamPipe ID: 2)
✓ assert constraint maxPressureDrop holds (on Plant::steamPipe ID: 2)
✓ Plant::steamPipe is valid: all 2 assertions hold
```

Each part, item, occurrence, port, connection, interface or allocation usage a package declares is
instantiated, unless an object is already held under it, and validated as `%validate` validates
it; a usage nested in a definition or another usage is reached as an object the declared usage
holds. A usage nothing is asserted about is passed over, and a definition is not swept on its own:
its assertions are checked on each usage typed by it. A usage bound to a value or holding several
objects (`part both : Pipe[2] = (good, bad);`) is validated as each object it denotes. A part declared without a name inside the
object is held under no feature, so `%validate` and `%validate-all` report the object as not wholly
validated (`Not validated: an unnamed part: no feature of the object holds it`) rather than valid. `%validate-all <name>` sweeps one usage or
the usages a named package declares. On the command line the sweep is
[`-validate-all`](../reference/cli.md#validating-every-usage), which exits 1 on a false assertion
and 2 on an undecided one; bare `-validate` stays a report of diagnostics and evaluates no
assertion.

**Derived values under the solver:**

`%check`, `%solve`, `%explain` and `%configure` ask an external SMT solver what the conditions
*permit* (see [installing a solver](01-install.md#installing-a-solver-optional)), so a `default`
value is not asserted there: it is what the feature holds unless something overrides it, and the
question is what the conditions allow. A value written with `=` is different — the feature is
bound to it at all times (KerML 1.1 §7.3.4.5) — so it is fixed as declared; and a *derived* one,
written as an expression over other features of the same element, is asserted as the defining
equation of its variable: the model states not a value but how the value follows from the
others. Both hold whether the element checked is a part, a constraint or a requirement, and an
equation a redefinition supplies for an inherited feature counts too. A value written through a
chain rooted in one of the element's own features is derived too when no object is held for the
root — `attribute :>> ok = s.amount > 2.0 and s.amount < 1.0;` over the requirement's subject
`s`, a parameter of the requirement (SysML v2 §7.21.2), binds `ok` to the expression's result
(KerML 1.1 §7.3.4.5), so the requirement answers as one stating the condition directly does.

When the solver finds a satisfying assignment, `%explain` checks it against the evaluator's
arithmetic just as `%check` does. If the evaluator rejects the assignment, `%explain` reports
the result as undecided. For example, adding two Real values bound to `0.1` and `0.2` can
exceed a cap of `0.3` even though the exact decimal sum equals the cap.

```sysml
sysml> package Box {
  ...>   private import ScalarValues::*;
  ...>   private import ISQ::*;
  ...>   private import SI::*;
  ...>   part def Crate {
  ...>     attribute height : LengthValue;
  ...>     attribute width : LengthValue;
  ...>     attribute length : LengthValue;
  ...>     attribute volume : VolumeValue = height * width * length;
  ...>     assert constraint bounds {
  ...>       height >= 0.1 [m] and height <= 1.0 [m] and
  ...>       width >= 1.0 [m] and width <= 1.1 [m] and
  ...>       length >= 1.0 [m] and length <= 1.1 [m]
  ...>     }
  ...>     assert constraint fits { volume >= 1.0 [m**3] and volume <= 2.0 [m**3] }
  ...>   }
  ...>   part crateUnset : Crate;
  ...>   part crateBad : Crate {
  ...>     attribute :>> height = 0.1 [m];
  ...>     attribute :>> width = 1.0 [m];
  ...>     attribute :>> length = 1.0 [m];
  ...>   }
  ...> }
✓ package Box

sysml> %instantiate Box::crateUnset
sysml> %check Box::crateUnset
✓ Part crateUnset is satisfiable (z3, 24ms)
  Box::Crate::height = 0.875 [metre]
  Box::Crate::length = 1.09375 [metre]
  Box::Crate::volume = 1.016845703125 [metre^3]
  Box::Crate::width = 1.0625 [metre]
  Defined by the model:
    Box::Crate::volume = height * width * length
  standing: satisfiable (witnessed: 1 query by solve)
```

Nothing gives `height`, `width` or `length` a value, so `volume` cannot be evaluated; the solver
chooses the three within `bounds` and `volume` as their product, which is what makes `fits`
answerable at all (the product ranges over 0.1–1.21 m³, so `fits` needs a height of at least
about 0.83 m). Over an object that holds the dimensions, they are fixed as held and the equation
says what volume they give:

```sysml
sysml> %instantiate Box::crateBad
sysml> %solve Box::Crate::fits
✗ Constraint fits has no values consistent with the values already fixed (z3, 12ms)
  Already fixed:
    Box::Crate::height = 0.1 [m]  (held by object 1)
    Box::Crate::length = 1.0 [m]  (held by object 1)
    Box::Crate::width = 1.0 [m]  (held by object 1)
  Defined by the model:
    Box::Crate::volume = height * width * length
  In the conflict: Box::Crate::height = 0.1 [m], Box::Crate::length = 1.0 [m], Box::Crate::width = 1.0 [m]
  Against: defining equation Box::Crate::volume == height * width * length, declared by the model of volume at box.sysml:9:38
  Against: required condition volume >= 1.0 [m**3] and volume <= 2.0 [m**3] of fits at box.sysml:15:30
  standing: unsatisfiable (proved over inputs: 1 query by solve)
```

A literal bound with `=` (`attribute height = 0.1 [m]`) stays a fixed value, so `%check`'s
answers over one do not move; a derived value the object has already materialized is fixed as
held; and one read through another object (`crate.volume` from a part that holds a `Crate`, or
`s.amount` once an object is held for the subject `s`) is the value that object derives, since
the equation is over the held object's features. A qualified or imported name (`test::scale * r`)
stays a value the evaluator derives, as does a chain whose leaf the solver cannot carry. Where
nothing can state the equation — the expression is outside the solver's subset and a feature it
reads holds nothing — the value is left free and listed under `Left free, since their declared
value could not be read:` with the reason.

For more examples, see
[examples/repl-behavioral-demo.sysml](../../examples/repl-behavioral-demo.sysml), and the
[expressions demo](../../examples/EXPRESSIONS-DEMO.md) for casts, `*`, `.metadata`, function
values, sets, tensors and collection bodies worked through one model.

---

Next: [6. Behavior: actions and state machines](06-behavior.md).
