"""Conversion between protobuf Value/FeatureValue messages and Python values."""

import math
from dataclasses import dataclass, field
from fractions import Fraction
from typing import Any, Callable, Dict, Iterable, Iterator, List, Optional, Sequence, Tuple, Union

from opensysml.enumeration import EnumLiteral
from opensysml.errors import FeatureValueError, OpenSysMLError, UnsupportedValueError
from opensysml.proto import sysml_pb2

#: What a quantity's magnitude can be: the service keeps Integer, Rational and Real apart.
Magnitude = Union[int, Fraction, float]

_INT64_MIN = -(1 << 63)
_INT64_MAX = (1 << 63) - 1
# Decimal digits converted per step, below the interpreter's default
# int/str conversion limit, so an Integer of any length crosses the wire.
_DECIMAL_CHUNK = 1000
_DECIMAL_CHUNK_SCALE = 10 ** _DECIMAL_CHUNK


def fits_int64(value: int) -> bool:
    """Whether an Integer travels as ``int_value``; a larger one travels as ``big_int_value``."""
    return _INT64_MIN <= value <= _INT64_MAX


def pb_holds_big_int(value: "sysml_pb2.Value") -> bool:
    """Whether a wire value is an Integer beyond int64 or carries one as a quantity magnitude.

    A collection's elements are values of their own, which it leaves to the caller.
    """
    kind = value.WhichOneof("kind")
    if kind == "big_int_value":
        return True
    if kind == "quantity":
        return _quantity_holds_big_int(value.quantity)
    if kind == "vector":
        return any(component.WhichOneof("kind") == "big_int_value" for component in value.vector.components)
    if kind == "vector_quantity":
        return any(_quantity_holds_big_int(q) for q in value.vector_quantity.components)
    if kind == "tensor_quantity":
        return any(_quantity_holds_big_int(q) for q in value.tensor_quantity.components)
    return False


def _quantity_holds_big_int(quantity: "sysml_pb2.Quantity") -> bool:
    return quantity.WhichOneof("magnitude") == "big_int_magnitude"


def integer_to_decimal(value: int) -> str:
    """The full decimal of an Integer, however many digits it has."""
    if value < 0:
        return "-" + integer_to_decimal(-value)
    if value < _DECIMAL_CHUNK_SCALE:
        return str(value)
    chunks: List[str] = []
    while value >= _DECIMAL_CHUNK_SCALE:
        value, chunk = divmod(value, _DECIMAL_CHUNK_SCALE)
        chunks.append(str(chunk).zfill(_DECIMAL_CHUNK))
    chunks.append(str(value))
    return "".join(reversed(chunks))


def integer_from_decimal(text: str) -> int:
    """The Integer a ``big_int_value`` decimal spells.

    Raises:
        UnsupportedValueError: If the text is not an optionally signed run of digits.
    """
    digits = text[1:] if text.startswith("-") else text
    if not digits or not digits.isascii() or not digits.isdigit():
        raise UnsupportedValueError(f"big Integer {text!r} is not decimal")
    value = 0
    for start in range(0, len(digits), _DECIMAL_CHUNK):
        chunk = digits[start:start + _DECIMAL_CHUNK]
        value = value * 10 ** len(chunk) + int(chunk)
    return -value if text.startswith("-") else value


def pb_holds_rational(value: "sysml_pb2.Value") -> bool:
    """Whether a wire value is an exact Rational no double holds, or carries one as a magnitude.

    A collection's elements are values of their own, which it leaves to the caller.
    """
    kind = value.WhichOneof("kind")
    if kind == "rational_value":
        return True
    if kind == "quantity":
        return _quantity_holds_rational(value.quantity)
    if kind == "vector":
        return any(component.WhichOneof("kind") == "rational_value" for component in value.vector.components)
    if kind == "vector_quantity":
        return any(_quantity_holds_rational(q) for q in value.vector_quantity.components)
    if kind == "tensor_quantity":
        return any(_quantity_holds_rational(q) for q in value.tensor_quantity.components)
    return False


def _quantity_holds_rational(quantity: "sysml_pb2.Quantity") -> bool:
    return quantity.WhichOneof("magnitude") == "rational_magnitude"


def rationals_as_reals(value: "sysml_pb2.Value") -> None:
    """Rewrite in place each Rational arm :func:`pb_holds_rational` reads that a double holds exactly as that double.

    That is the form a service without ``rational_values`` reads; a Rational no
    double holds is left as it is.
    """
    kind = value.WhichOneof("kind")
    if kind == "rational_value":
        exact = _double_of(value.rational_value)
        if exact is not None:
            value.real_value = exact
    elif kind == "quantity":
        quantity_rational_as_real(value.quantity)
    elif kind == "vector":
        for component in value.vector.components:
            rationals_as_reals(component)
    elif kind == "vector_quantity":
        for quantity in value.vector_quantity.components:
            quantity_rational_as_real(quantity)
    elif kind == "tensor_quantity":
        for quantity in value.tensor_quantity.components:
            quantity_rational_as_real(quantity)


def quantity_rational_as_real(quantity: "sysml_pb2.Quantity") -> None:
    """Rewrite a quantity's Rational magnitude a double holds exactly as ``real_magnitude``."""
    if quantity.WhichOneof("magnitude") == "rational_magnitude":
        exact = _double_of(quantity.rational_magnitude)
        if exact is not None:
            quantity.real_magnitude = exact


def _double_of(pb_rational: "sysml_pb2.Rational") -> Optional[float]:
    value = Fraction(integer_from_decimal(pb_rational.numerator), integer_from_decimal(pb_rational.denominator))
    return float(value) if holds_exactly_as_double(value) else None


def format_rational(value: Fraction) -> str:
    """Spell a Rational exactly, as the service prints it: a terminating decimal as ``5.4``, any other as ``1/3``."""
    if value.denominator == 1:
        return str(value.numerator)
    den, twos, fives = value.denominator, 0, 0
    while den % 2 == 0:
        den, twos = den // 2, twos + 1
    while den % 5 == 0:
        den, fives = den // 5, fives + 1
    if den != 1:
        return f"{value.numerator}/{value.denominator}"
    places = max(twos, fives)
    digits = str(abs(value.numerator) * 10 ** places // value.denominator).rjust(places + 1, "0")
    sign = "-" if value < 0 else ""
    return f"{sign}{digits[:-places]}.{digits[-places:]}".rstrip("0")


def holds_exactly_as_double(value: Fraction) -> bool:
    """Whether a double holds the Rational exactly, as the service sends it in ``real_value``."""
    try:
        f = float(value)
    except OverflowError:
        return False
    return math.isfinite(f) and Fraction(f) == value


def rational_to_pb(value: Fraction) -> "sysml_pb2.Rational":
    """The ``Rational`` message of an exact Rational, numerator and denominator in full."""
    return sysml_pb2.Rational(
        numerator=integer_to_decimal(value.numerator),
        denominator=integer_to_decimal(value.denominator),
    )


def rational_from_pb(pb_rational: "sysml_pb2.Rational") -> Fraction:
    """The exact Rational a ``Rational`` message spells.

    A service sends a Rational a double holds exactly as ``real_value``, so one
    spelled here is refused, as any other noncanonical spelling is.

    Raises:
        UnsupportedValueError: If it is not in lowest terms over a positive
            denominator, or a double holds it, which travels as ``real_value``.
    """
    numerator = integer_from_decimal(pb_rational.numerator)
    denominator = integer_from_decimal(pb_rational.denominator)
    text = f"{pb_rational.numerator}/{pb_rational.denominator}"
    if denominator <= 0 or math.gcd(numerator, denominator) != 1:
        raise UnsupportedValueError(f"Rational {text} is not in lowest terms over a positive denominator")
    value = Fraction(numerator, denominator)
    if holds_exactly_as_double(value):
        raise UnsupportedValueError(f"Rational {text} is a double, which travels as real_value")
    return value


def rational_value_to_pb(value: Fraction) -> "sysml_pb2.Value":
    """Encode a Rational as ``rational_value``, one a double holds exactly included.

    A service reads an inbound ``real_value`` as a Real; :func:`rationals_as_reals`
    rewrites the message for a service without ``rational_values``.
    """
    return sysml_pb2.Value(rational_value=rational_to_pb(value))


def integer_to_pb(value: int) -> "sysml_pb2.Value":
    """Encode an Integer as ``int_value`` within int64, ``big_int_value`` beyond it."""
    if fits_int64(value):
        return sysml_pb2.Value(int_value=value)
    return sysml_pb2.Value(big_int_value=integer_to_decimal(value))


class IncommensurableUnitsError(OpenSysMLError):
    """Raised when quantities measuring different things are compared or combined.

    ``5.0 [kg] < 2.0 [m]`` relates no two magnitudes, so it is an error rather
    than an answer — the same answer the runtime gives the model.

    Attributes:
        left (Unit): Unit of the left operand
        right (Unit): Unit of the right operand
    """

    def __init__(self, operation, left, right):
        super().__init__(
            f"cannot {operation} a quantity in [{left}] and one in [{right}]: "
            f"{left} reduces to {left.reduction()} and {right} to {right.reduction()}, "
            f"which measure different things"
        )
        self.left = left
        self.right = right


@dataclass(frozen=True)
class UnitFactor:
    """One base unit of a unit's reduction, raised to an exponent.

    Attributes:
        unit_id (str): Identity of the base unit: its FQN (``SI::metre``), or a library
            unit's element id where the model declares a unit under that FQN
        exponent (float): Power it is raised to
    """

    unit_id: str
    exponent: float


@dataclass(frozen=True)
class Unit:
    """A measurement reference as a quantity carries it.

    ``text`` is the unit as the model wrote it, for reading; the reduction —
    ``scale_num``/``scale_den`` over ``factors`` — is what decides whether two
    quantities are commensurable and by what factor one converts into the other.
    ``km/h`` is the text ``"km/h"`` reduced to 1000/3600 over ``SI::m`` and
    ``SI::s^-1``.

    Attributes:
        text (str): Unit as written; empty for one never written down
        scale_num (float): Numerator of the scale factor over the base units
        scale_den (float): Denominator of that scale factor
        factors (tuple[UnitFactor, ...]): The base units it reduces to
        reduction_given (bool): Whether that reduction was given rather than
            defaulted, which is what a unit read off the wire carries
    """

    text: str = ""
    scale_num: float = 1.0
    scale_den: float = 1.0
    factors: Tuple[UnitFactor, ...] = ()
    # Not part of the value: a reduction to dimension one at scale 1 is
    # otherwise indistinguishable from no reduction at all.
    reduction_given: bool = field(default=False, compare=False, repr=False)

    @classmethod
    def from_pb(cls, text, pb_unit_term=None) -> "Unit":
        """Build from the ``unit``/``unit_term`` fields of a ``Quantity`` message."""
        if pb_unit_term is None:
            return cls(text=text)
        return cls(
            text=text,
            scale_num=pb_unit_term.scale_num,
            scale_den=pb_unit_term.scale_den,
            factors=tuple(
                UnitFactor(factor.unit_id, factor.exponent)
                for factor in pb_unit_term.factors
            ),
            reduction_given=True,
        )

    def to_pb(self) -> "sysml_pb2.UnitTerm":
        """The reduction as a ``UnitTerm`` message, for a quantity being sent."""
        return sysml_pb2.UnitTerm(
            scale_num=self.scale_num,
            scale_den=self.scale_den,
            factors=[
                sysml_pb2.UnitFactor(unit_id=factor.unit_id, exponent=factor.exponent)
                for factor in self.factors
            ],
        )

    @property
    def reduced(self) -> bool:
        """Whether the unit carries the reduction commensurability is decided over.

        A unit named with no reduction at all is unreduced; an unnamed one means
        dimension one, which is a reduction, as does a named unit whose
        reduction the service gave — ``SI::rad`` is ``m/m``, so dimension one.
        """
        return bool(
            not self.text
            or self.reduction_given
            or self.factors
            or (self.scale_num, self.scale_den) != (1.0, 1.0)
        )

    @property
    def zero_scale(self) -> bool:
        """Whether the scale factor is zero or undefined, so no magnitude converts through it."""
        return self.scale_num == 0 or self.scale_den == 0

    @property
    def dimensionless(self) -> bool:
        """Whether the unit reduces to no base unit, as a count or a ratio does."""
        return not self.exponents()

    def exponents(self) -> Dict[str, float]:
        """The reduction as base unit → exponent, order-independent: repeated
        base units summed and cancelled ones dropped, as the service reduces."""
        totals: Dict[str, float] = {}
        for factor in self.factors:
            totals[factor.unit_id] = totals.get(factor.unit_id, 0.0) + factor.exponent
        return {unit_id: exp for unit_id, exp in totals.items() if exp != 0}

    def commensurable(self, other: "Unit") -> bool:
        """Whether a magnitude in this unit converts into ``other``."""
        return self.exponents() == other.exponents()

    def same_reduction(self, other: "Unit") -> bool:
        """Whether both reduce to one thing at one scale, however the ratio is written."""
        return (
            self.commensurable(other)
            and not self.zero_scale
            and not other.zero_scale
            and self.scale_num * other.scale_den == other.scale_num * self.scale_den
        )

    def reduction(self) -> str:
        """The reduction as text ("1000/3600·SI::m·SI::s^-1"), for a diagnostic."""
        parts = []
        if (self.scale_num, self.scale_den) != (1.0, 1.0):
            scale = (
                f"{self.scale_num:g}"
                if self.scale_den == 1.0
                else f"{self.scale_num:g}/{self.scale_den:g}"
            )
            parts.append(scale)
        for factor in self.factors:
            rendered = factor.unit_id
            if factor.exponent != 1.0:
                rendered += f"^{factor.exponent:g}"
            parts.append(rendered)
        return "·".join(parts) if parts else "1"

    def __str__(self) -> str:
        return self.text or self.reduction()


class Quantity:
    """A magnitude and the measurement reference it is expressed in.

    This is what a quantity-valued feature holds: ``inst.mass`` of
    ``attribute mass : ISQ::MassValue = 5.0 [SI::kg]`` is ``Quantity(5.0,
    Unit("kg"))``. The magnitude is the one the model wrote, in the unit it wrote
    it in — nothing is reduced to base units behind the caller's back — while
    comparisons and arithmetic go through the reduction, so ``1 [km]`` equals
    ``1000 [m]``.

    Equality holds between commensurable quantities of equal magnitude, and is
    false between quantities measuring different things: two such values are
    simply not the same value. Ordering and addition, which have no answer at
    all across incommensurable units, raise
    :class:`IncommensurableUnitsError` rather than compare bare magnitudes.

    Attributes:
        magnitude (int | float): The magnitude, in :attr:`unit`
        unit (Unit): The unit it is expressed in
        value_type (str): Qualified name of the quantity value type the service
            holds it as (``ISQThermodynamics::EnergyValue``); empty for none. A
            quantity sent back keeps it, so a sibling type (a torque) still
            refuses it; one computed here carries none, as one the model
            computes does. Equality does not read it.
    """

    __slots__ = ("magnitude", "unit", "value_type")

    def __init__(self, magnitude: Magnitude, unit: Unit, value_type: str = "") -> None:
        self.magnitude = magnitude
        self.unit = unit
        self.value_type = value_type

    @classmethod
    def from_pb(cls, pb_quantity) -> "Quantity":
        """Build from a ``Quantity`` protobuf message.

        Raises:
            UnsupportedValueError: If the message carries no magnitude, or names a
                unit without the reduction commensurability is decided over.
        """
        which = pb_quantity.WhichOneof('magnitude')
        if which == 'int_magnitude':
            magnitude: Magnitude = pb_quantity.int_magnitude
        elif which == 'big_int_magnitude':
            magnitude = integer_from_decimal(pb_quantity.big_int_magnitude)
        elif which == 'real_magnitude':
            magnitude = pb_quantity.real_magnitude
        elif which == 'rational_magnitude':
            magnitude = rational_from_pb(pb_quantity.rational_magnitude)
        else:
            raise UnsupportedValueError(
                f"quantity in [{pb_quantity.unit}] carries no magnitude"
            )
        if not pb_quantity.HasField('unit_term'):
            # Dimension one is what an unnamed unit means, not what an unreduced
            # one means; the service rejects the latter and so does the client.
            if pb_quantity.unit:
                raise UnsupportedValueError(
                    f"quantity in [{pb_quantity.unit}] carries no reduction to base units"
                )
            return cls(magnitude, Unit(), pb_quantity.value_type)
        return cls(magnitude, Unit.from_pb(pb_quantity.unit, pb_quantity.unit_term), pb_quantity.value_type)

    def to_pb(self) -> "sysml_pb2.Quantity":
        """Encode as a ``Quantity`` message, magnitude and unit as written.

        Raises:
            UnsupportedValueError: If the magnitude is neither an Integer nor a
                Real, or the unit is named without its reduction — the service
                decides commensurability over the reduction and rejects a unit
                sent without one.
        """
        if isinstance(self.magnitude, bool) or not isinstance(self.magnitude, (int, Fraction, float)):
            raise UnsupportedValueError(
                f"quantity magnitude {self.magnitude!r} is neither an Integer nor a Real nor a Rational"
            )
        if not self.unit.reduced:
            raise UnsupportedValueError(
                f"quantity in [{self.unit.text}] carries no reduction to base units, "
                f"so the service cannot tell what it measures: build it from a unit "
                f"the service sent, or from one the model declares"
            )
        pb_quantity = sysml_pb2.Quantity(
            unit=self.unit.text, unit_term=self.unit.to_pb(), value_type=self.value_type
        )
        if isinstance(self.magnitude, int) and not fits_int64(self.magnitude):
            pb_quantity.big_int_magnitude = integer_to_decimal(self.magnitude)
        elif isinstance(self.magnitude, int):
            pb_quantity.int_magnitude = self.magnitude
        elif isinstance(self.magnitude, Fraction):
            pb_quantity.rational_magnitude.CopyFrom(rational_to_pb(self.magnitude))
        else:
            pb_quantity.real_magnitude = float(self.magnitude)
        return pb_quantity

    def base_magnitude(self) -> float:
        """The magnitude over the base units the unit reduces to."""
        return self.magnitude * self.unit.scale_num / self.unit.scale_den

    def in_unit(self, unit: Unit) -> float:
        """The magnitude expressed in ``unit``.

        The conversion is applied as one ratio, so an exact factor stays exact:
        ``5.4 [km/h]`` in ``m/s`` is 1.5, not 1.4999999999999998.

        Raises:
            IncommensurableUnitsError: If ``unit`` measures something else.
            ZeroDivisionError: If ``unit`` reduces to a zero scale factor.
        """
        if not self.unit.commensurable(unit):
            raise IncommensurableUnitsError("express", self.unit, unit)
        return (
            self.magnitude
            * (self.unit.scale_num * unit.scale_den)
            / (self.unit.scale_den * unit.scale_num)
        )

    def to(self, unit: Unit) -> "Quantity":
        """This quantity expressed in ``unit``, magnitude converted."""
        return Quantity(self.in_unit(unit), unit)

    def __eq__(self, other: object) -> bool:
        if not isinstance(other, Quantity):
            return NotImplemented
        if not (self.unit.reduced and other.unit.reduced):
            # Nothing to convert over: the same quantity is one in the same unit as written.
            return self.unit == other.unit and self.magnitude == other.magnitude
        if not self.unit.commensurable(other.unit) or self.unit.zero_scale or other.unit.zero_scale:
            return False
        mine, theirs = self._exact_base_magnitude(), other._exact_base_magnitude()
        if mine is not None and theirs is not None:
            return mine == theirs
        return self.base_magnitude() == other.base_magnitude()

    def _exact_base_magnitude(self) -> Optional[Fraction]:
        """The base magnitude as a Fraction while it can be exact: an Integer or Rational over a whole scale."""
        if isinstance(self.magnitude, bool) or not isinstance(self.magnitude, (int, Fraction)):
            return None
        num, den = self.unit.scale_num, self.unit.scale_den
        if not (float(num).is_integer() and float(den).is_integer()):
            return None
        return Fraction(self.magnitude) * Fraction(int(num), int(den))

    def __hash__(self) -> int:
        # Keyed on the base-unit form, so commensurable equal quantities — `1
        # [km]` and `1000 [m]` — hash alike, as equality requires.
        if not self.unit.reduced or self.unit.zero_scale:
            return hash((self.magnitude, self.unit))
        exact = self._exact_base_magnitude()
        base = self.base_magnitude() if exact is None else exact
        return hash((base, tuple(sorted(self.unit.exponents().items()))))

    def __lt__(self, other: "Quantity") -> bool:
        return self._compare(other, "order") < 0

    def __le__(self, other: "Quantity") -> bool:
        return self._compare(other, "order") <= 0

    def __gt__(self, other: "Quantity") -> bool:
        return self._compare(other, "order") > 0

    def __ge__(self, other: "Quantity") -> bool:
        return self._compare(other, "order") >= 0

    def _compare(self, other: "Quantity", operation: str) -> float:
        """Order two quantities over their base units, as the runtime does."""
        if not isinstance(other, Quantity):
            raise TypeError(
                f"cannot {operation} a quantity and {type(other).__name__}: "
                f"a bare number carries no unit"
            )
        if not self.unit.commensurable(other.unit):
            raise IncommensurableUnitsError(operation, self.unit, other.unit)
        return self.base_magnitude() - other.base_magnitude()

    def __add__(self, other: "Quantity") -> "Quantity":
        return self._sum(other, 1)

    def __sub__(self, other: "Quantity") -> "Quantity":
        return self._sum(other, -1)

    def _sum(self, other: "Quantity", sign: float) -> "Quantity":
        """Add or subtract, in this quantity's unit, as the runtime does."""
        if not isinstance(other, Quantity):
            return NotImplemented
        if not self.unit.commensurable(other.unit):
            operation = "add" if sign > 0 else "subtract"
            raise IncommensurableUnitsError(operation, self.unit, other.unit)
        return Quantity(self.magnitude + sign * other.in_unit(self.unit), self.unit)

    def __neg__(self) -> "Quantity":
        return Quantity(-self.magnitude, self.unit)

    def __abs__(self) -> "Quantity":
        return Quantity(abs(self.magnitude), self.unit)

    def __mul__(self, other: Magnitude) -> "Quantity":
        """Scale the magnitude by a number, keeping the unit.

        A product of two quantities has a unit composed from theirs, which this
        client does not compose: the runtime does, so `x * y` over quantities
        belongs in the model.
        """
        if isinstance(other, bool) or not isinstance(other, (int, Fraction, float)):
            return NotImplemented
        return Quantity(self.magnitude * other, self.unit)

    __rmul__ = __mul__

    def __truediv__(self, other: Magnitude) -> "Quantity":
        """Divide the magnitude by a number, keeping the unit."""
        if isinstance(other, bool) or not isinstance(other, (int, Fraction, float)):
            return NotImplemented
        return Quantity(self.magnitude / other, self.unit)

    def __str__(self) -> str:
        return f"{_format_number(self.magnitude)} [{self.unit}]"

    def __repr__(self) -> str:
        if self.value_type:
            return f"Quantity({self.magnitude!r}, {self.unit!r}, {self.value_type!r})"
        return f"Quantity({self.magnitude!r}, {self.unit!r})"


@dataclass(frozen=True, eq=False)
class MeasurementRef:
    """A measurement unit held as a value by itself, with no magnitude.

    ``SI::m``, ``km``, or ``m / s`` as an operation composed it: what a
    ``MeasurementUnit``-typed attribute or a quantity's ``mRef`` evaluates to,
    and what ``ConvertQuantity`` takes as its target. It carries the unit as a
    :class:`Quantity` does — text and reduction — plus the declaration it names.

    Two references are equal when they are one reduction at one scale, however
    spelt: ``SI::'m/s'`` is ``m / s`` and ``km / m`` is ``m / mm``. A named unit
    of dimension one reduces to nothing, so it is only its own declaration:
    ``rad`` is not ``sr``.

    Attributes:
        unit (Unit): The unit as written and its reduction to base units
        unit_id (str): FQN of the one unit declaration the reference names
            (``SI::kilometre``); empty for a unit an operation composed, which
            names none
    """

    unit: Unit
    unit_id: str = ""

    @classmethod
    def from_pb(cls, pb_ref) -> "MeasurementRef":
        """Build from a ``MeasurementRef`` protobuf message.

        Raises:
            UnsupportedValueError: If the message names no unit at all, or names
                one without the reduction commensurability is decided over.
        """
        if not pb_ref.unit and not pb_ref.unit_id and not pb_ref.HasField('unit_term'):
            raise UnsupportedValueError("measurement reference naming no unit")
        if not pb_ref.HasField('unit_term'):
            raise UnsupportedValueError(
                f"measurement reference {pb_ref.unit or pb_ref.unit_id} "
                f"carries no reduction to base units"
            )
        return cls(Unit.from_pb(pb_ref.unit, pb_ref.unit_term), pb_ref.unit_id)

    def to_pb(self) -> "sysml_pb2.MeasurementRef":
        """Encode as a ``MeasurementRef`` message, unit as written.

        Raises:
            UnsupportedValueError: If the unit is named without its reduction —
                the service decides commensurability over the reduction and
                rejects a unit sent without one.
        """
        if not self.unit.reduced:
            raise UnsupportedValueError(
                f"measurement reference {self.unit.text} carries no reduction to "
                f"base units, so the service cannot tell what it measures: build it "
                f"from a unit the service sent, or from one the model declares"
            )
        return sysml_pb2.MeasurementRef(
            unit=self.unit.text, unit_term=self.unit.to_pb(), unit_id=self.unit_id
        )

    def __eq__(self, other: object) -> bool:
        if not isinstance(other, MeasurementRef):
            return NotImplemented
        if not (self.unit.reduced and other.unit.reduced):
            return self.unit == other.unit and self.unit_id == other.unit_id
        if not self.unit.same_reduction(other.unit):
            return False
        if self.unit.dimensionless and (self.unit_id or other.unit_id):
            return self.unit_id == other.unit_id
        return True

    def __hash__(self) -> int:
        if not self.unit.reduced:
            return hash((self.unit, self.unit_id))
        exponents = tuple(sorted(self.unit.exponents().items()))
        return hash((exponents, self.unit_id if not exponents else ""))

    def __str__(self) -> str:
        return str(self.unit)


@dataclass(frozen=True)
class Function:
    """A calc held as a value: a calc definition, or a calc usage with an input
    no read could supply, as ``Sq`` in ``Fn(Sq, 3.0)`` or the ``f`` of
    ``in calc f {...}``.

    It is the declaration it is a value of, which is its identity: two functions
    are equal exactly when ``calc_id`` and ``self_id`` are. A function closing
    over the bindings of the behavior body it is declared in has no wire form;
    the service sends it as an unsupported null.

    Attributes:
        calc_id (str): FQN of the calc declaration (``Analysis::Sq``)
        self_id (int): ID of the object the calc's feature names resolve
            against, for a calc usage read off a part (``holder.scale``); 0 for
            a function closing over no object. An instance ID, valid only within
            the response that sent it: the service rejects a function argument
            whose ``self_id`` is not 0, since no later call holds that object.
    """

    calc_id: str
    self_id: int = 0

    @classmethod
    def from_pb(cls, pb_fn) -> "Function":
        """Build from a ``Function`` protobuf message.

        Raises:
            UnsupportedValueError: If the message names no calc.
        """
        if not pb_fn.calc_id:
            raise UnsupportedValueError("function naming no calc")
        return cls(pb_fn.calc_id, pb_fn.self_id)

    def to_pb(self) -> "sysml_pb2.Function":
        """Encode as a ``Function`` message.

        Raises:
            UnsupportedValueError: If the function names no calc.
        """
        if not self.calc_id:
            raise UnsupportedValueError("function naming no calc")
        return sysml_pb2.Function(calc_id=self.calc_id, self_id=self.self_id)

    def __str__(self) -> str:
        return self.calc_id


@dataclass(frozen=True, eq=False)
class Metaobject:
    """An element of the model held as an instance of its reflective metaclass:
    what ``x meta KerML::Feature``, or the last element of ``x.metadata``,
    evaluates to.

    It is the element it reflects on, which is its identity: two metaobjects are
    equal exactly when ``element_id`` is, whatever type each was cast to. Its
    features (``declaredName``, ``ownedFeature``, ...) are read in the model,
    not carried.

    Attributes:
        element_id (str): The id a client keeps for the element reflected on:
            its qualified name (``Vehicle::seatBelt``), the positional id of an
            unnamed member (``Vehicle::@2``), or the element form's ``@id`` of
            an element the model synthesizes, such as a send's or accept's
            argument (``Vehicle__send___400_pvalue``). Whichever it is,
            :meth:`Connection.get_element_properties` reads it and sending it
            back binds the same element.
        metaclass_id (str): FQN of the element's own reflective metaclass
            (``SysML::Systems::PartUsage``), not the type it was cast to. The
            service always sends it; one sent to the service may be left empty
            to have the model's used, but one naming a metaclass that is not
            the element's is rejected.
    """

    element_id: str
    metaclass_id: str = ""

    def __eq__(self, other) -> bool:
        if not isinstance(other, Metaobject):
            return NotImplemented
        return self.element_id == other.element_id

    def __hash__(self) -> int:
        return hash(self.element_id)

    @classmethod
    def from_pb(cls, pb_meta) -> "Metaobject":
        """Build from a ``Metaobject`` protobuf message.

        Raises:
            UnsupportedValueError: If the message names no element.
        """
        if not pb_meta.element_id:
            raise UnsupportedValueError("metaobject naming no element")
        return cls(pb_meta.element_id, pb_meta.metaclass_id)

    def to_pb(self) -> "sysml_pb2.Metaobject":
        """Encode as a ``Metaobject`` message.

        Raises:
            UnsupportedValueError: If the metaobject names no element.
        """
        if not self.element_id:
            raise UnsupportedValueError("metaobject naming no element")
        return sysml_pb2.Metaobject(element_id=self.element_id, metaclass_id=self.metaclass_id)

    def __str__(self) -> str:
        return f"meta({self.element_id} : {self.metaclass_id})"


def _is_number(value: object) -> bool:
    """Whether a value is an Integer, a Rational or a Real as the wire keeps them apart: a bool is none."""
    return isinstance(value, (int, Fraction, float)) and not isinstance(value, bool)


def _number_to_pb(value: Magnitude) -> "sysml_pb2.Value":
    if isinstance(value, int):
        return integer_to_pb(value)
    if isinstance(value, Fraction):
        return rational_value_to_pb(value)
    return sysml_pb2.Value(real_value=value)


def _format_number(value: Magnitude) -> str:
    if isinstance(value, float):
        return f"{value:g}"
    if isinstance(value, Fraction):
        return format_rational(value)
    return str(value)


@dataclass(frozen=True, eq=False)
class Array:
    """A multidimensional array: its shape and its elements in row-major order.

    ``attribute grid : Array { :>> dimensions = (2, 3); :>> elements = (1, 2, 3,
    4, 5, 6); }`` is ``Array((2, 3), (1, 2, 3, 4, 5, 6))``. An element is any
    value a feature can hold, an :class:`Array` or a :class:`Quantity` included;
    ``elements`` holds them flattened as the model states them, with the last
    dimension varying fastest, and :meth:`nested` unfolds them. A rank-0 array
    holds exactly one element. Two arrays are equal when their shapes agree and
    each element is the :func:`same_value` as its counterpart.

    Attributes:
        dimensions (tuple[int, ...]): Extent of each dimension, all positive
        elements (tuple): The elements, row-major

    Raises:
        ValueError: If a dimension is not positive, or the elements do not fill
            the dimensions exactly.
    """

    dimensions: Tuple[int, ...]
    elements: Tuple[Any, ...]

    def __init__(self, dimensions: Sequence[int], elements: Sequence[Any]) -> None:
        dims = tuple(dimensions)
        elems = tuple(elements)
        for extent in dims:
            if isinstance(extent, bool) or not isinstance(extent, int) or extent <= 0:
                raise ValueError(f"array dimension {extent!r} is not a positive integer")
        if len(elems) != math.prod(dims):
            raise ValueError(
                f"array of dimensions {dims} holds {len(elems)} element(s), "
                f"want {math.prod(dims)}"
            )
        object.__setattr__(self, "dimensions", dims)
        object.__setattr__(self, "elements", elems)

    @property
    def rank(self) -> int:
        """Number of dimensions."""
        return len(self.dimensions)

    def __len__(self) -> int:
        return len(self.elements)

    def __iter__(self) -> Iterator[Any]:
        return iter(self.elements)

    def __eq__(self, other: object) -> bool:
        if not isinstance(other, Array):
            return NotImplemented
        return self.dimensions == other.dimensions and all(
            same_value(x, y) for x, y in zip(self.elements, other.elements)
        )

    def __hash__(self) -> int:
        return hash(self.dimensions)

    def __getitem__(self, index: int | Tuple[int, ...]) -> Any:
        """The element at a row-major position, or at a full multi-index."""
        if isinstance(index, tuple):
            if len(index) != self.rank:
                raise IndexError(
                    f"index {index} has {len(index)} coordinate(s), array has rank {self.rank}"
                )
            flat = 0
            for extent, coordinate in zip(self.dimensions, index):
                if not 0 <= coordinate < extent:
                    raise IndexError(f"index {index} is outside dimensions {self.dimensions}")
                flat = flat * extent + coordinate
            return self.elements[flat]
        return self.elements[index]

    def nested(self) -> Any:
        """The elements as nested lists, one level per dimension; a rank-0 array is its element."""
        def unfold(dims: Tuple[int, ...], flat: Sequence[Any]) -> Any:
            if not dims:
                return flat[0]
            stride = len(flat) // dims[0]
            return [unfold(dims[1:], flat[i * stride:(i + 1) * stride]) for i in range(dims[0])]

        return unfold(self.dimensions, self.elements)

    @classmethod
    def from_pb(cls, pb_array, resolve_instance=None) -> "Array":
        """Build from an ``Array`` protobuf message.

        Raises:
            UnsupportedValueError: If the message's shape and elements disagree,
                or an element is one the service reported as unsupported.
        """
        try:
            return cls(
                tuple(pb_array.dimensions),
                tuple(value_to_python(v, resolve_instance) for v in pb_array.elements),
            )
        except ValueError as exc:
            raise UnsupportedValueError(f"malformed array: {exc}") from exc

    def to_pb(self, encode: Callable[[Any], "sysml_pb2.Value"]) -> "sysml_pb2.Array":
        """Encode as an ``Array`` message, each element through ``encode``."""
        return sysml_pb2.Array(
            dimensions=list(self.dimensions),
            elements=[encode(element) for element in self.elements],
        )

    def __str__(self) -> str:
        dims = ", ".join(str(d) for d in self.dimensions)
        return f"Array({dims})[{', '.join(str(e) for e in self.elements)}]"


@dataclass(frozen=True)
class Vector:
    """A vector of numbers, each an Integer or a Real as the model computed it.

    ``VectorOf((3.0, 4.0))`` is ``Vector((3.0, 4.0))``. A component that is a
    bool or not a number is refused, as the service refuses it.

    Attributes:
        components (tuple[int | float, ...]): The components, in order
    """

    components: Tuple[Magnitude, ...]

    def __init__(self, components: Sequence[Magnitude]) -> None:
        comps = tuple(components)
        for component in comps:
            if not _is_number(component):
                raise ValueError(f"vector component {component!r} is not a number")
        object.__setattr__(self, "components", comps)

    def __len__(self) -> int:
        return len(self.components)

    def __iter__(self) -> Iterator[Magnitude]:
        return iter(self.components)

    def __getitem__(self, index: int) -> Magnitude:
        return self.components[index]

    @classmethod
    def from_pb(cls, pb_vector) -> "Vector":
        """Build from a ``Vector`` protobuf message.

        Raises:
            UnsupportedValueError: If a component is not an Integer or a Real.
        """
        components: List[Magnitude] = []
        for pb_component in pb_vector.components:
            kind = pb_component.WhichOneof("kind")
            if kind == "int_value":
                components.append(pb_component.int_value)
            elif kind == "big_int_value":
                components.append(integer_from_decimal(pb_component.big_int_value))
            elif kind == "real_value":
                components.append(pb_component.real_value)
            elif kind == "rational_value":
                components.append(rational_from_pb(pb_component.rational_value))
            else:
                raise UnsupportedValueError(
                    f"malformed vector: component is {kind or 'empty'}, not a number"
                )
        return cls(components)

    def to_pb(self) -> "sysml_pb2.Vector":
        """Encode as a ``Vector`` message, Integer and Real components kept apart."""
        return sysml_pb2.Vector(components=[_number_to_pb(c) for c in self.components])

    def __str__(self) -> str:
        return "⟨" + ", ".join(_format_number(c) for c in self.components) + "⟩"


@dataclass(frozen=True)
class VectorQuantity:
    """A vector whose components are quantities, each with its own unit.

    ``VectorOf((3.0, 4.0)) [SI::m]`` is ``VectorQuantity((Quantity(3.0, m),
    Quantity(4.0, m)))``; the units usually agree but need not — a position in
    polar coordinates holds a metre and a radian. Each component carries the unit
    as written and its reduction, as a :class:`Quantity` does.

    Attributes:
        components (tuple[Quantity, ...]): The components, at least one
    """

    components: Tuple[Quantity, ...]

    def __init__(self, components: Sequence[Quantity]) -> None:
        comps = tuple(components)
        if not comps:
            raise ValueError("vector quantity has no components")
        for component in comps:
            if not isinstance(component, Quantity):
                raise ValueError(f"vector quantity component {component!r} is not a Quantity")
        object.__setattr__(self, "components", comps)

    def __len__(self) -> int:
        return len(self.components)

    def __iter__(self) -> Iterator[Quantity]:
        return iter(self.components)

    def __getitem__(self, index: int) -> Quantity:
        return self.components[index]

    @property
    def unit(self) -> Optional[Unit]:
        """The one unit every component shares, or ``None`` when they differ."""
        units = {component.unit for component in self.components}
        return next(iter(units)) if len(units) == 1 else None

    def magnitudes(self) -> Vector:
        """The magnitudes as a :class:`Vector`, each in its component's unit."""
        return Vector([component.magnitude for component in self.components])

    @classmethod
    def from_pb(cls, pb_vector_quantity) -> "VectorQuantity":
        """Build from a ``VectorQuantity`` protobuf message.

        Raises:
            UnsupportedValueError: If it has no components, or a component is a
                quantity the client cannot read.
        """
        if not pb_vector_quantity.components:
            raise UnsupportedValueError("malformed vector quantity: no components")
        return cls([Quantity.from_pb(c) for c in pb_vector_quantity.components])

    def to_pb(self) -> "sysml_pb2.VectorQuantity":
        """Encode as a ``VectorQuantity`` message, one ``Quantity`` per component."""
        return sysml_pb2.VectorQuantity(components=[c.to_pb() for c in self.components])

    def __str__(self) -> str:
        unit = self.unit
        if unit is not None:
            return f"{self.magnitudes()} [{unit}]"
        return "⟨" + ", ".join(str(c) for c in self.components) + "⟩"


@dataclass(frozen=True)
class SetValue:
    """A unique, unordered collection: a ``Collections::Set``'s elements.

    Distinct from a ``list``, whose order is part of its value. The service
    sends the elements in its canonical order, so equal sets arrive alike, and
    ``elements`` keeps that order for reading; equality ignores it. A set to
    send may hold its elements in any order — a Python ``set`` or ``frozenset``
    is accepted too — but one listing an element twice, by :func:`same_value`,
    is refused rather than read as one element. Elements need not be hashable:
    a nested list is one.

    Attributes:
        elements (tuple): The elements, each once, in the order held

    Raises:
        ValueError: If an element is listed twice.
    """

    elements: Tuple[Any, ...]

    def __init__(self, elements: Iterable[Any] = ()) -> None:
        held: List[Any] = []
        for element in elements:
            if any(same_value(element, other) for other in held):
                raise ValueError(f"set lists a member twice: {element!r}")
            held.append(element)
        object.__setattr__(self, "elements", tuple(held))

    def __len__(self) -> int:
        return len(self.elements)

    def __iter__(self) -> Iterator[Any]:
        return iter(self.elements)

    def __contains__(self, item: Any) -> bool:
        return any(same_value(element, item) for element in self.elements)

    def __eq__(self, other: object) -> bool:
        if isinstance(other, (set, frozenset)):
            other = SetValue(other)
        if not isinstance(other, SetValue):
            return NotImplemented
        return len(self) == len(other) and all(e in other for e in self) and all(e in self for e in other)

    def __hash__(self) -> int:
        return hash(len(self.elements))

    @classmethod
    def from_pb(cls, pb_set, resolve_instance=None) -> "SetValue":
        """Build from a ``ValueSet`` protobuf message, elements in the order sent.

        Raises:
            UnsupportedValueError: If the message lists a member twice.
        """
        elements = [value_to_python(pb_value, resolve_instance) for pb_value in pb_set.elements]
        try:
            return cls(elements)
        except ValueError as exc:
            raise UnsupportedValueError(f"malformed set: {exc}") from exc

    def to_pb(self, encode: Callable[[Any], "sysml_pb2.Value"]) -> "sysml_pb2.ValueSet":
        """Encode as a ``ValueSet`` message, each element through ``encode``."""
        return sysml_pb2.ValueSet(elements=[encode(element) for element in self.elements])

    def __str__(self) -> str:
        return "{" + ", ".join(str(e) for e in self.elements) + "}"


def same_value(a: Any, b: Any) -> bool:
    """Whether two decoded values are the same value, as :class:`SetValue` membership judges it.

    ``==`` decides, except that a ``bool`` is never a number — ``True`` and ``1``
    are distinct values in a model — in a nested ``list`` or :class:`Array` too,
    and that ``None``, an empty ``list`` and an empty set are one value, the
    model's absent value however spelt.
    """
    if _is_empty(a) or _is_empty(b):
        return _is_empty(a) and _is_empty(b)
    if isinstance(a, bool) or isinstance(b, bool):
        return isinstance(a, bool) and isinstance(b, bool) and a == b
    if isinstance(a, list) and isinstance(b, list):
        return len(a) == len(b) and all(same_value(x, y) for x, y in zip(a, b))
    return a == b


def _is_empty(value: Any) -> bool:
    """The model's absent value: ``None`` or a collection with no members."""
    return value is None or (isinstance(value, (list, set, frozenset, SetValue)) and len(value) == 0)


@dataclass(frozen=True)
class InstanceRef:
    """A reference to an instance the client has no instance graph to resolve.

    It holds the instance's id and is nothing else: not the Integer of that
    value, so it is never equal to one nor accepted where a number is, and sent
    back it is again an instance reference.

    Attributes:
        id (int): The instance's id

    Raises:
        ValueError: If the id is not an integer.
    """

    id: int

    def __post_init__(self) -> None:
        if isinstance(self.id, bool) or not isinstance(self.id, int):
            raise ValueError(f"instance id {self.id!r} is not an integer")

    def __str__(self) -> str:
        return f"instance({self.id})"


@dataclass(frozen=True)
class TensorQuantity:
    """A tensor quantity of any rank: its shape and one quantity per component.

    ``TensorCalculations::'['((1.0, ..., 8.0), cubeRef)`` over a
    ``(2, 2, 2)`` reference is ``TensorQuantity((2, 2, 2), (Quantity(1.0, Pa),
    ...))``, the components flattened row-major as an :class:`Array`'s are. A
    tensor of rank one is not a :class:`VectorQuantity`, here as in the model.

    Attributes:
        dimensions (tuple[int, ...]): Extent of each dimension, all positive
        components (tuple[Quantity, ...]): The components, row-major

    Raises:
        ValueError: If a dimension is not positive, a component is not a
            :class:`Quantity`, or the components do not fill the dimensions.
    """

    dimensions: Tuple[int, ...]
    components: Tuple[Quantity, ...]

    def __init__(self, dimensions: Sequence[int], components: Sequence[Quantity]) -> None:
        dims = tuple(dimensions)
        comps = tuple(components)
        for extent in dims:
            if isinstance(extent, bool) or not isinstance(extent, int) or extent <= 0:
                raise ValueError(f"tensor dimension {extent!r} is not a positive integer")
        if len(comps) != math.prod(dims):
            raise ValueError(
                f"tensor of dimensions {dims} holds {len(comps)} component(s), "
                f"want {math.prod(dims)}"
            )
        for component in comps:
            if not isinstance(component, Quantity):
                raise ValueError(f"tensor component {component!r} is not a Quantity")
        object.__setattr__(self, "dimensions", dims)
        object.__setattr__(self, "components", comps)

    @property
    def rank(self) -> int:
        """Number of dimensions."""
        return len(self.dimensions)

    @property
    def unit(self) -> Optional[Unit]:
        """The one unit every component shares, or ``None`` when they differ."""
        units = {component.unit for component in self.components}
        return next(iter(units)) if len(units) == 1 else None

    def __len__(self) -> int:
        return len(self.components)

    def __iter__(self) -> Iterator[Quantity]:
        return iter(self.components)

    def __getitem__(self, index: int | Tuple[int, ...]) -> Quantity:
        """The component at a row-major position, or at a full multi-index."""
        if isinstance(index, tuple):
            if len(index) != self.rank:
                raise IndexError(
                    f"index {index} has {len(index)} coordinate(s), tensor has rank {self.rank}"
                )
            flat = 0
            for extent, coordinate in zip(self.dimensions, index):
                if not 0 <= coordinate < extent:
                    raise IndexError(f"index {index} is outside dimensions {self.dimensions}")
                flat = flat * extent + coordinate
            return self.components[flat]
        return self.components[index]

    @classmethod
    def from_pb(cls, pb_tensor) -> "TensorQuantity":
        """Build from a ``TensorQuantity`` protobuf message.

        Raises:
            UnsupportedValueError: If the message's shape and components
                disagree, or a component is a quantity the client cannot read.
        """
        try:
            return cls(tuple(pb_tensor.dimensions), [Quantity.from_pb(c) for c in pb_tensor.components])
        except ValueError as exc:
            raise UnsupportedValueError(f"malformed tensor quantity: {exc}") from exc

    def to_pb(self) -> "sysml_pb2.TensorQuantity":
        """Encode as a ``TensorQuantity`` message, one ``Quantity`` per component."""
        return sysml_pb2.TensorQuantity(
            dimensions=list(self.dimensions),
            components=[c.to_pb() for c in self.components],
        )

    def __str__(self) -> str:
        dims = ", ".join(str(d) for d in self.dimensions)
        unit = self.unit
        if unit is not None:
            body = ", ".join(_format_number(c.magnitude) for c in self.components)
            return f"Tensor({dims})[{body}] [{unit}]"
        return f"Tensor({dims})[{', '.join(str(c) for c in self.components)}]"


class UnsetType:
    """A feature holding no value: a valueless feature of a value type.

    Distinct from ``None``, the model's ``null``. Falsy, reads as ``<unset>``
    as every other surface spells it, and is a singleton, so ``is UNSET`` tests it.
    """

    _instance = None

    def __new__(cls):
        if cls._instance is None:
            cls._instance = super().__new__(cls)
        return cls._instance

    def __bool__(self) -> bool:
        return False

    def __repr__(self) -> str:
        return "<unset>"

    __str__ = __repr__


#: The value of a feature that holds none. See :class:`UnsetType`.
UNSET = UnsetType()


@dataclass(frozen=True)
class Undetermined:
    """A model-level result the model leaves open (an unbound feature, an unfixed count).

    Distinct from :data:`UNSET` and ``None``; spelled ``<undetermined>``, and ``bool()`` raises.
    ``count_lower``/``count_upper`` bound its count as ``MultiplicityInfo`` spells them.
    """

    reason: str = ""
    count_lower: str = ""
    count_upper: str = ""

    @classmethod
    def from_pb(cls, pb_undetermined) -> "Undetermined":
        """Build from an ``Undetermined`` protobuf message."""
        count = pb_undetermined.count
        return cls(reason=pb_undetermined.reason, count_lower=count.lower, count_upper=count.upper)

    def __bool__(self) -> bool:
        raise TypeError(
            f"an undetermined result is neither true nor false: {self.reason or 'the model fixes no answer'}")

    def __str__(self) -> str:
        return "<undetermined>"


class _Infinity:
    """The unbounded value ``*``: no number, ordered above every finite one.

    A singleton, so ``is INFINITY`` tests it; also the unbounded multiplicity a
    document query may answer with.
    """

    _instance = None

    def __new__(cls):
        if cls._instance is None:
            cls._instance = super().__new__(cls)
        return cls._instance

    def __repr__(self) -> str:
        return "INFINITY"

    __str__ = __repr__


#: The unbounded value ``*``. See :class:`_Infinity`.
INFINITY = _Infinity()



@dataclass(frozen=True)
class MeasurementScale:
    """The unit a measurement scale is measured in, and the point defining it.

    Attributes:
        unit (MeasurementRef): The unit the scale is measured in
        mapped (Optional[Quantity]): A point on the scale, when the model
            defines the scale against another reference
        reference (Optional[Quantity]): The same point on that reference
    """

    unit: MeasurementRef
    mapped: Optional["Quantity"] = None
    reference: Optional["Quantity"] = None


@dataclass(frozen=True, eq=False)
class CoordinateFrame:
    """A coordinate frame or measurement scale held as a value.

    What a feature typed by a ``MeasurementReferences::CoordinateFrame``
    evaluates to. Reported, never accepted.

    Two frames are equal as the service judges them: a frame read from an
    object is that object of that usage (``instance_id`` and ``frame_id``),
    however much of its transformation was sent; one composed by arithmetic is
    its dimensions, axes, scale and transformation, whatever names it.

    Attributes:
        name (str): The frame as a reader names it: its declared name, else the
            expression that composed it (``datum / s``)
        frame_id (str): FQN of the usage declaring the frame; empty for one composed
        type_id (str): FQN of the frame's type; empty for none
        instance_id (int): The object the frame was read from; 0 for none
        dimensions (Tuple[int, ...]): The frame's ``dimensions``
        axes (Tuple[MeasurementRef, ...]): Its ``mRefs``, one per axis
        transformation (Optional[CoordinateTransformation]): What places the
            frame in another, its ``target`` left ``None`` because this frame
            is that target; ``None`` for a frame stating none
        scale (Optional[MeasurementScale]): Set for a measurement scale, which
            has no axes
    """

    name: str = ""
    frame_id: str = ""
    type_id: str = ""
    instance_id: int = 0
    dimensions: Tuple[int, ...] = ()
    axes: Tuple[MeasurementRef, ...] = ()
    transformation: Optional["CoordinateTransformation"] = None
    scale: Optional[MeasurementScale] = None

    @classmethod
    def from_pb(cls, pb_frame, resolve_instance=None) -> "CoordinateFrame":
        """Build from a ``CoordinateFrame`` protobuf message.

        Raises:
            UnsupportedValueError: If an axis or the scale names no readable unit.
        """
        scale = None
        if pb_frame.HasField('scale'):
            mapping = pb_frame.scale.mapping if pb_frame.scale.HasField('mapping') else None
            scale = MeasurementScale(
                unit=MeasurementRef.from_pb(pb_frame.scale.unit),
                mapped=Quantity.from_pb(mapping.mapped) if mapping is not None else None,
                reference=Quantity.from_pb(mapping.reference) if mapping is not None else None,
            )
        transformation = None
        if pb_frame.HasField('transformation'):
            transformation = CoordinateTransformation.from_pb(pb_frame.transformation, resolve_instance)
        return cls(
            name=pb_frame.name, frame_id=pb_frame.frame_id, type_id=pb_frame.type_id,
            instance_id=pb_frame.instance_id,
            dimensions=tuple(pb_frame.dimensions),
            axes=tuple(MeasurementRef.from_pb(axis) for axis in pb_frame.axes),
            transformation=transformation, scale=scale,
        )

    def __eq__(self, other) -> bool:
        if not isinstance(other, CoordinateFrame):
            return NotImplemented
        if self.instance_id != 0 or other.instance_id != 0:
            return self.instance_id == other.instance_id and self.frame_id == other.frame_id
        return (self.dimensions == other.dimensions and self.axes == other.axes
                and self.scale == other.scale and self.transformation == other.transformation)

    def __hash__(self) -> int:
        if self.instance_id != 0:
            return hash((self.instance_id, self.frame_id))
        return hash((self.dimensions, len(self.axes)))

    def __str__(self) -> str:
        units = [self.scale.unit.unit.text] if self.scale is not None else [a.unit.text for a in self.axes]
        return f"{self.name} [{', '.join(units)}]"


@dataclass(frozen=True)
class FramePlacement:
    """A target frame's origin in its source frame and, when stated, its basis directions there."""

    origin: Any = None
    basis_directions: Tuple[Any, ...] = ()


@dataclass(frozen=True)
class FrameRotation:
    """A turn by ``angle`` about ``axis_direction``.

    About the axes as already rotated when ``intrinsic``, about the source's
    fixed axes otherwise.
    """

    axis_direction: Any = None
    angle: Optional["Quantity"] = None
    intrinsic: bool = False


@dataclass(frozen=True, eq=False)
class FrameStep:
    """One step of a ``TranslationRotationSequence``: a translation, or else a rotation.

    Steps are equal for one kind with equal parts, whatever object each was read from.

    Attributes:
        translation: The translation vector; ``None`` for a rotation
        rotation (Optional[FrameRotation]): The rotation; ``None`` for a translation
        instance_id (int): The Translation or Rotation object the step was read from
    """

    translation: Any = None
    rotation: Optional[FrameRotation] = None
    instance_id: int = 0

    def __eq__(self, other) -> bool:
        if not isinstance(other, FrameStep):
            return NotImplemented
        return self.translation == other.translation and self.rotation == other.rotation

    def __hash__(self) -> int:
        return hash(self.rotation is None)


@dataclass(frozen=True)
class AffineTransformation3d:
    """A 3x3 rotation matrix, row-major, and a translation."""

    rotation: Tuple[float, ...] = ()
    translation: Tuple[float, ...] = ()


@dataclass(frozen=True)
class FramePose:
    """Where a target frame sits in its source frame, in the source's axis units.

    Target coordinates ``v`` lie at ``origin + basis · v``, ``basis`` an n×n
    matrix in row-major order.
    """

    origin: Tuple[float, ...] = ()
    basis: Tuple[float, ...] = ()


@dataclass(frozen=True, eq=False)
class CoordinateTransformation:
    """A coordinate transformation held as a value.

    The frames it relates, the shape the model states it in, and the pose that
    shape resolves to. At most one of ``placement``, ``steps`` and ``affine``
    is set. Reported, never accepted.

    Two transformations are equal as the service judges them: one object of
    one usage read twice (``instance_id`` and ``transformation_id``), or equal
    ``source``, ``target`` and stated shape; one of no library shape is only
    its object. The name, the type and the pose do not count.

    Attributes:
        name (str): The transformation as a reader names it
        transformation_id (str): FQN of the usage declaring it; empty for none
        type_id (str): FQN of the transformation's type; empty for none
        instance_id (int): The object it was read from; 0 for none
        source (Optional[CoordinateFrame]): The frame it is stated in
        target (Optional[CoordinateFrame]): The frame it places; ``None`` on a
            frame's own ``transformation``
        placement (Optional[FramePlacement]): Set for a ``CoordinateFramePlacement``
        steps (Optional[Tuple[FrameStep, ...]]): The elements of a
            ``TranslationRotationSequence``, in the order applied
        affine (Optional[AffineTransformation3d]): Set for an
            ``AffineTransformationMatrix3d``
        pose (Optional[FramePose]): Where the target sits in the source; ``None``
            when no source is stated or the shape resolves to none
    """

    name: str = ""
    transformation_id: str = ""
    type_id: str = ""
    instance_id: int = 0
    source: Optional[CoordinateFrame] = None
    target: Optional[CoordinateFrame] = None
    placement: Optional[FramePlacement] = None
    steps: Optional[Tuple[FrameStep, ...]] = None
    affine: Optional[AffineTransformation3d] = None
    pose: Optional[FramePose] = None

    @classmethod
    def from_pb(cls, pb_t, resolve_instance=None) -> "CoordinateTransformation":
        """Build from a ``CoordinateTransformation`` protobuf message.

        Raises:
            UnsupportedValueError: If a part of it cannot be read.
        """
        placement = steps = affine = pose = None
        shape = pb_t.WhichOneof('shape')
        if shape == 'placement':
            placement = FramePlacement(
                origin=value_to_python(pb_t.placement.origin, resolve_instance),
                basis_directions=tuple(
                    value_to_python(d, resolve_instance) for d in pb_t.placement.basis_directions),
            )
        elif shape == 'sequence':
            steps = tuple(_frame_step_from_pb(step, resolve_instance) for step in pb_t.sequence.steps)
        elif shape == 'affine':
            affine = AffineTransformation3d(
                rotation=tuple(pb_t.affine.rotation), translation=tuple(pb_t.affine.translation))
        if pb_t.HasField('pose'):
            pose = FramePose(origin=tuple(pb_t.pose.origin), basis=tuple(pb_t.pose.basis))
        return cls(
            name=pb_t.name, transformation_id=pb_t.transformation_id, type_id=pb_t.type_id,
            instance_id=pb_t.instance_id,
            source=CoordinateFrame.from_pb(pb_t.source, resolve_instance) if pb_t.HasField('source') else None,
            target=CoordinateFrame.from_pb(pb_t.target, resolve_instance) if pb_t.HasField('target') else None,
            placement=placement, steps=steps, affine=affine, pose=pose,
        )

    def __eq__(self, other) -> bool:
        if not isinstance(other, CoordinateTransformation):
            return NotImplemented
        same_object = (self.instance_id == other.instance_id
                       and self.transformation_id == other.transformation_id)
        if same_object and self.instance_id != 0:
            return True
        if self.source != other.source or self.target != other.target:
            return False
        if self.placement is not None or other.placement is not None:
            return self.placement == other.placement
        if self.steps is not None or other.steps is not None:
            return self.steps == other.steps
        if self.affine is not None or other.affine is not None:
            return self.affine == other.affine
        return same_object

    def __hash__(self) -> int:
        # One object read twice is equal whatever else differs, so no field may enter the hash.
        return hash(CoordinateTransformation)

    def __str__(self) -> str:
        source = self.source.name if self.source is not None else "?"
        target = self.target.name if self.target is not None else "?"
        return f"{self.name} ({source} → {target})"


def _frame_step_from_pb(pb_step, resolve_instance) -> FrameStep:
    kind = pb_step.WhichOneof('step')
    if kind == 'translation':
        return FrameStep(
            translation=value_to_python(pb_step.translation, resolve_instance),
            instance_id=pb_step.instance_id)
    if kind == 'rotation':
        return FrameStep(
            rotation=FrameRotation(
                axis_direction=value_to_python(pb_step.rotation.axis_direction, resolve_instance),
                angle=Quantity.from_pb(pb_step.rotation.angle),
                intrinsic=pb_step.rotation.is_intrinsic),
            instance_id=pb_step.instance_id)
    raise UnsupportedValueError("a transformation step this client does not know")


# The value arms a single conversion settles, keyed by the oneof field set.
_SIMPLE_VALUE_ARMS = {
    'int_value': lambda pb, resolve: pb.int_value,
    'big_int_value': lambda pb, resolve: integer_from_decimal(pb.big_int_value),
    'real_value': lambda pb, resolve: pb.real_value,
    'rational_value': lambda pb, resolve: rational_from_pb(pb.rational_value),
    'complex': lambda pb, resolve: complex(pb.complex.real, pb.complex.imaginary),
    'bool_value': lambda pb, resolve: pb.bool_value,
    'string_value': lambda pb, resolve: pb.string_value,
    'quantity': lambda pb, resolve: Quantity.from_pb(pb.quantity),
    'measurement_ref': lambda pb, resolve: MeasurementRef.from_pb(pb.measurement_ref),
    'function': lambda pb, resolve: Function.from_pb(pb.function),
    'metaobject': lambda pb, resolve: Metaobject.from_pb(pb.metaobject),
    'sequence': lambda pb, resolve: [value_to_python(v, resolve) for v in pb.sequence.elements],
    'array': lambda pb, resolve: Array.from_pb(pb.array, resolve),
    'vector': lambda pb, resolve: Vector.from_pb(pb.vector),
    'vector_quantity': lambda pb, resolve: VectorQuantity.from_pb(pb.vector_quantity),
    'set': lambda pb, resolve: SetValue.from_pb(pb.set, resolve),
    'tensor_quantity': lambda pb, resolve: TensorQuantity.from_pb(pb.tensor_quantity),
    'unset': lambda pb, resolve: UNSET,
    'undetermined': lambda pb, resolve: Undetermined.from_pb(pb.undetermined),
    'coordinate_frame': lambda pb, resolve: CoordinateFrame.from_pb(pb.coordinate_frame, resolve),
    'coordinate_transformation': lambda pb, resolve: CoordinateTransformation.from_pb(
        pb.coordinate_transformation, resolve),
}

def value_to_python(pb_value, resolve_instance=None):
    """Convert a protobuf Value into a plain Python value.

    Args:
        pb_value: sysml_pb2.Value message
        resolve_instance: optional callable mapping an instance id to an object;
            when omitted, instance references are returned as an
            :class:`InstanceRef` holding the id.

    Returns:
        int, :class:`fractions.Fraction` for an exact Rational no double
        holds, float, complex, bool, str, list, None, :data:`UNSET`,
        :data:`INFINITY`, an :class:`Undetermined`, a :class:`CoordinateFrame`,
        a :class:`CoordinateTransformation`, a
        :class:`Quantity`, a :class:`MeasurementRef`, a :class:`Function`, a
        :class:`Metaobject`, an :class:`Array`, a :class:`Vector`, a
        :class:`VectorQuantity`, a :class:`SetValue`, a
        :class:`TensorQuantity`, an :class:`~opensysml.enumeration.EnumLiteral`,
        an :class:`InstanceRef`, or the resolved instance object. A Complex is one ``complex``, never two
        floats; a Vector is one :class:`Vector`, never a list of numbers; a set
        is one :class:`SetValue`, never a list.

    Raises:
        UnsupportedValueError: If the service reported the value as unsupported,
            or sent a value arm this client predates.
    """
    kind = pb_value.WhichOneof('kind')
    simple = _SIMPLE_VALUE_ARMS.get(kind)
    if simple is not None:
        return simple(pb_value, resolve_instance)
    if kind == 'instance_id':
        if resolve_instance is None:
            return InstanceRef(pb_value.instance_id)
        return resolve_instance(pb_value.instance_id)
    if kind == 'enum_literal':
        lit = pb_value.enum_literal
        value = None
        if lit.HasField('value'):
            value = value_to_python(lit.value, resolve_instance)
        return EnumLiteral(lit.literal_id, lit.enumeration_id, lit.name, value)
    if kind == 'infinity':
        # Only an asserted arm carries the unbounded value.
        if not pb_value.infinity:
            raise UnsupportedValueError(
                "the infinity arm states no value unless it is true")
        return INFINITY
    if kind == 'null':
        # A non-empty null carries the reason the value could not be sent.
        if pb_value.null:
            raise UnsupportedValueError(pb_value.null)
        return None
    # A newer service's arm parses as an unknown field: no kind at all.
    raise UnsupportedValueError("a value arm this client does not know")


def feature_value_to_python(feature_name, pb_value_msg, resolve_instance=None):
    """Convert a protobuf FeatureValue into a plain Python value.

    Args:
        feature_name (str): Feature name, used for error reporting
        pb_value_msg: sysml_pb2.FeatureValue message
        resolve_instance: optional callable mapping an instance id to an object

    Returns:
        The single value, :data:`UNSET` for one holding no value, or a list for
        a multi-valued feature.

    Raises:
        FeatureValueError: If evaluation failed or nothing was materialized.
    """
    if pb_value_msg.error:
        raise FeatureValueError(feature_name, pb_value_msg.error)

    if pb_value_msg.HasField('value'):
        try:
            return value_to_python(pb_value_msg.value, resolve_instance)
        except UnsupportedValueError as exc:
            raise FeatureValueError(feature_name, str(exc)) from exc

    if pb_value_msg.values:
        try:
            return [value_to_python(v, resolve_instance) for v in pb_value_msg.values]
        except UnsupportedValueError as exc:
            raise FeatureValueError(feature_name, str(exc)) from exc

    if pb_value_msg.materialized:
        return []

    raise FeatureValueError(feature_name, "feature value is not materialized")

