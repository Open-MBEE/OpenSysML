package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InvalidObjectException;
import java.io.ObjectInputStream;
import java.io.ObjectOutputStream;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.time.Duration;
import org.junit.jupiter.api.Test;
import org.openmbee.opensysml.internal.ConnectTransport;
import org.openmbee.opensysml.internal.Protos;

/** The public value types: immutable, comparable by value, and free of generated types. */
class PublicTypesTest {

  @Test
  void aSequenceCopiesWhatItWasGiven() {
    List<Value> elements = new ArrayList<>(List.of(new Value.IntegerValue(1)));
    Value.Sequence sequence = new Value.Sequence(elements);
    elements.add(new Value.IntegerValue(2));
    List<Value> copied = sequence.elements();
    Value added = new Value.NullValue();
    assertEquals(1, copied.size());
    assertThrows(UnsupportedOperationException.class, () -> copied.add(added));
  }

  @Test
  void typeAndSpecializationFactsStillConstructWithoutAQualifiedName() {
    Optional<String> none = Optional.empty();
    Symbol.TypeFacts type = new Symbol.TypeFacts(none, Optional.of("P::'@2'"), none, none, none, false, none, List.of());
    assertEquals(none, type.resolvedQualifiedName());
    assertEquals(none, new Symbol.Specialization("typing", "T", Optional.of("P::T"), none).targetQualifiedName());
  }

  @Test
  void valuesCompareByValue() {
    assertEquals(new Value.RealValue(1.5), new Value.RealValue(1.5));
    assertEquals(
        new Value.EnumerationValue(new EnumLiteral("D::Color::red", "D::Color", "Color::red")),
        new Value.EnumerationValue(new EnumLiteral("D::Color::red", "D::Color", "Color::red")));
    Value one = new Value.IntegerValue(1);
    Value oneAsReal = new Value.RealValue(1.0);
    assertNotEquals(one, oneAsReal);
  }

  @Test
  void aComplexValueIsOneNumberWithBothParts() {
    Value.ComplexValue z = new Value.ComplexValue(1.5, -2.0);
    assertEquals(new Value.ComplexValue(1.5, -2.0), z);
    assertEquals(new Value.ComplexValue(1.5, -2.0).hashCode(), z.hashCode());
    assertNotEquals(new Value.ComplexValue(1.5, 2.0), z);
    Value realPartOnly = new Value.RealValue(1.5);
    Value realThenImaginary =
        new Value.Sequence(List.of(new Value.RealValue(1.5), new Value.RealValue(-2.0)));
    Value zAsValue = z;
    assertNotEquals(realPartOnly, zAsValue);
    assertNotEquals(realThenImaginary, zAsValue);

    assertEquals("1.5 - 2.0i", z.format());
    assertEquals("1.0 + 2.0i", new Value.ComplexValue(1.0, 2.0).format());
    assertEquals("0.0 + 0.0i", new Value.ComplexValue(0.0, 0.0).format());
    assertEquals("-3.25 - 0.0i", new Value.ComplexValue(-3.25, -0.0).format());

    // A complex number has no single real magnitude, so it is not narrowed to one.
    assertThrows(IllegalStateException.class, z::asDouble);
    assertThrows(IllegalStateException.class, z::asLong);
  }

  @Test
  void aSetIsItsMembersInAnyOrderAndNoneTwice() {
    Value.SetValue set =
        new Value.SetValue(
            List.of(new Value.IntegerValue(3), new Value.IntegerValue(1), new Value.IntegerValue(2)));
    Value.SetValue reordered =
        new Value.SetValue(
            List.of(new Value.IntegerValue(1), new Value.IntegerValue(2), new Value.IntegerValue(3)));
    assertEquals(reordered, set);
    assertEquals(reordered.hashCode(), set.hashCode());
    assertEquals(3, set.size());
    assertFalse(set.isEmpty());
    assertTrue(set.contains(new Value.IntegerValue(2)));
    assertFalse(set.contains(new Value.IntegerValue(4)));
    assertEquals(List.of(3L, 1L, 2L), set.elements().stream().map(Value::asLong).toList());

    Value asSequence =
        new Value.Sequence(
            List.of(new Value.IntegerValue(1), new Value.IntegerValue(2), new Value.IntegerValue(3)));
    Value setAsValue = set;
    assertNotEquals(asSequence, setAsValue);
    assertNotEquals(new Value.SetValue(List.of(new Value.IntegerValue(1))), setAsValue);

    Value.SetValue empty = new Value.SetValue(List.of());
    assertTrue(empty.isEmpty());
    assertEquals(new Value.SetValue(List.of()), empty);
    assertEquals(
        new Value.SetValue(List.of(empty, set)), new Value.SetValue(List.of(set, empty)));

    List<Value> members = new ArrayList<>(List.of(new Value.IntegerValue(1)));
    Value.SetValue copied = new Value.SetValue(members);
    members.add(new Value.IntegerValue(2));
    assertEquals(1, copied.size());
    List<Value> exposed = copied.elements();
    Value added = new Value.IntegerValue(3);
    assertThrows(UnsupportedOperationException.class, () -> exposed.add(added));

    List<Value> twice = List.of(new Value.IntegerValue(1), new Value.IntegerValue(1));
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(twice));
  }

  @Test
  void aSetEquatesNumbersAsTheModelDoes() {
    Value one = new Value.IntegerValue(1);
    Value oneReal = new Value.RealValue(1.0);
    Value oneComplex = new Value.ComplexValue(1.0, 0.0);
    Value twoPointFive = new Value.RealValue(2.5);
    Value.SetValue set = new Value.SetValue(List.of(one, twoPointFive));

    // An Integer and the whole Real of its value are one member, as is a Complex on the real axis.
    assertTrue(set.contains(oneReal));
    assertTrue(set.contains(oneComplex));
    assertTrue(set.contains(new Value.ComplexValue(2.5, 0.0)));
    assertFalse(set.contains(new Value.RealValue(1.5)));
    assertFalse(set.contains(new Value.BooleanValue(true)));
    Value.SetValue byReals = new Value.SetValue(List.of(twoPointFive, oneReal));
    assertEquals(byReals, set);
    assertEquals(byReals.hashCode(), set.hashCode());
    assertNotEquals(one, oneReal);
    for (List<Value> twice :
        List.<List<Value>>of(
            List.of(one, oneReal),
            List.of(oneReal, oneComplex),
            List.of(one, oneComplex),
            List.of(new Value.IntegerValue(0), new Value.RealValue(-0.0)),
            List.of(new Value.QuantityValue(metres(1L)), new Value.QuantityValue(metres(1.0))))) {
      assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(twice), twice::toString);
    }
  }

  @Test
  void aSetKeepsMembersThatOnlyLookAlikeApart() {
    Value one = new Value.IntegerValue(1);
    Value oneReal = new Value.RealValue(1.0);
    Value twoPointFive = new Value.RealValue(2.5);

    // Nearby numbers beyond 2^53, a Complex off the axis, a Boolean, another unit, another order
    // of a sequence, another shape of an array.
    Value big = new Value.IntegerValue((1L << 53) + 1);
    Value bigReal = new Value.RealValue(0x1p53);
    for (List<Value> apart :
        List.<List<Value>>of(
            List.of(big, bigReal),
            List.of(new Value.IntegerValue(Long.MAX_VALUE), new Value.RealValue(0x1p63)),
            List.of(one, new Value.RealValue(1.5)),
            List.of(oneReal, new Value.ComplexValue(1.0, 1.0)),
            List.of(one, new Value.BooleanValue(true)),
            List.of(one, new Value.StringValue("1")),
            List.of(
                new Value.QuantityValue(metres(1L)),
                new Value.QuantityValue(new Quantity(1L, Optional.of("km"), Optional.empty()))),
            List.of(
                new Value.Sequence(List.of(one, twoPointFive)),
                new Value.Sequence(List.of(twoPointFive, one))),
            List.of(
                new Value.ArrayValue(List.of(2L, 1L), List.of(one, one)),
                new Value.ArrayValue(List.of(1L, 2L), List.of(one, one))),
            List.of(new Value.Sequence(List.of(one)), new Value.SetValue(List.of(one))))) {
      assertEquals(2, new Value.SetValue(apart).size(), apart::toString);
    }
    assertNotEquals(new Value.SetValue(List.of(big)), new Value.SetValue(List.of(bigReal)));
    assertEquals(
        new Value.SetValue(List.of(new Value.IntegerValue(Long.MIN_VALUE))),
        new Value.SetValue(List.of(new Value.RealValue(-0x1p63))));
  }

  @Test
  void numbersNestedInCollectionsAreJudgedAsTheModelDoes() {
    Value one = new Value.IntegerValue(1);
    Value oneReal = new Value.RealValue(1.0);
    Value oneComplex = new Value.ComplexValue(1.0, 0.0);
    Value twoPointFive = new Value.RealValue(2.5);

    // Numbers nested in sequences, vectors, arrays and quantities are judged the same way.
    assertTrue(
        new Value.Sequence(List.of(one, twoPointFive))
            .sameValue(new Value.Sequence(List.of(oneReal, twoPointFive))));
    assertTrue(
        new Value.VectorValue(List.of(one, new Value.RealValue(2.0)))
            .sameValue(new Value.VectorValue(List.of(oneReal, new Value.IntegerValue(2)))));
    assertTrue(
        new Value.ArrayValue(List.of(1L), List.of(one))
            .sameValue(new Value.ArrayValue(List.of(1L), List.of(oneComplex))));
    assertTrue(
        new Value.VectorQuantityValue(List.of(metres(1L)))
            .sameValue(new Value.VectorQuantityValue(List.of(metres(1.0)))));
    assertTrue(
        new Value.TensorQuantityValue(List.of(1L, 1L), List.of(metres(1L)))
            .sameValue(new Value.TensorQuantityValue(List.of(1L, 1L), List.of(metres(1.0)))));
    assertFalse(
        new Value.TensorQuantityValue(List.of(1L, 1L), List.of(metres(1L)))
            .sameValue(new Value.TensorQuantityValue(List.of(1L), List.of(metres(1.0)))));
    assertFalse(new Value.NullValue().sameValue(new Value.UnsetValue()));
    assertTrue(new Value.NullValue().sameValue(new Value.NullValue()));
  }

  @Test
  void aRationalMeetsARealAtRealPrecision() {
    Value third = new Value.RationalValue(Rational.of(1, 3));
    assertTrue(third.sameValue(new Value.RealValue(1.0 / 3.0)));
    assertTrue(new Value.RealValue(1.0 / 3.0).sameValue(third));
    assertFalse(third.sameValue(new Value.RealValue(0.3333)));
    assertFalse(
        third.sameValue(
            new Value.RationalValue(Rational.of(6004799503160661L, 18014398509481984L))));
    List<Value> mixed = List.of(third, new Value.RealValue(1.0 / 3.0));
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(mixed));
  }

  @Test
  void aNullAndTheEmptyCollectionsAreOneMember() {
    Value one = new Value.IntegerValue(1);

    // A null and the empty collections are one value: the absent value however spelt.
    Value nul = new Value.NullValue();
    Value emptySequence = new Value.Sequence(List.of());
    Value emptySet = new Value.SetValue(List.of());
    for (Value x : List.of(nul, emptySequence, emptySet)) {
      for (Value y : List.of(nul, emptySequence, emptySet)) {
        assertTrue(x.sameValue(y), x + " vs " + y);
        List<Value> twice = List.of(one, x, y);
        assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(twice), x + " " + y);
      }
      assertFalse(x.sameValue(new Value.UnsetValue()));
      assertFalse(x.sameValue(new Value.SetValue(List.of(emptySet))));
      assertFalse(x.sameValue(new Value.Sequence(List.of(one))));
      assertFalse(x.sameValue(new Value.BooleanValue(false)));
    }
    assertEquals(1, new Value.SetValue(List.of(nul)).size());
    assertTrue(new Value.SetValue(List.of(nul)).contains(emptySequence));
    assertTrue(new Value.SetValue(List.of(emptySet)).contains(nul));
    assertEquals(new Value.SetValue(List.of(one, nul)), new Value.SetValue(List.of(emptySet, one)));
    assertEquals(
        new Value.SetValue(List.of(one, nul)).hashCode(),
        new Value.SetValue(List.of(emptySequence, one)).hashCode());
    assertEquals(
        new Value.SetValue(List.of(one, nul)).hashCode(),
        new Value.SetValue(List.of(emptySet, one)).hashCode());
    Map<Value, String> keyed = new HashMap<>();
    keyed.put(new Value.SetValue(List.of(nul)), "absent");
    assertEquals("absent", keyed.get(new Value.SetValue(List.of(emptySet))));
    assertTrue(
        new Value.Sequence(List.of(one, nul))
            .sameValue(new Value.Sequence(List.of(one, emptySequence))));
    assertEquals(
        2, new Value.SetValue(List.of(nul, new Value.Sequence(List.of(emptySequence)))).size());
  }

  private static Quantity metres(Number magnitude) {
    return new Quantity(magnitude, Optional.of("m"), Optional.empty());
  }

  private static Quantity reduced(
      Number magnitude, String unit, double scaleNum, double scaleDen, Quantity.UnitFactor... factors) {
    return new Quantity(
        magnitude,
        Optional.of(unit),
        Optional.of(new Quantity.UnitTerm(scaleNum, scaleDen, List.of(factors))));
  }

  @Test
  void quantitiesAreTheSameValueOverTheirBaseUnits() {
    Quantity.UnitFactor metre = new Quantity.UnitFactor("SI::metre", 1.0);
    Quantity.UnitFactor second = new Quantity.UnitFactor("SI::second", 1.0);
    Quantity.UnitFactor perSecond = new Quantity.UnitFactor("SI::second", -1.0);
    Value m = new Value.QuantityValue(reduced(1L, "m", 1.0, 1.0, metre));
    Value cm = new Value.QuantityValue(reduced(100L, "cm", 1.0, 100.0, metre));
    Value km = new Value.QuantityValue(reduced(1L, "km", 1000.0, 1.0, metre));
    long huge = (1L << 53) + 1;

    // A library unit named by element id is not the model's unit of its name.
    Quantity.UnitFactor libraryMetre =
        new Quantity.UnitFactor("9b6ca5f3-2a51-5f0c-9d0e-6f4a6d2e8a11", 1.0);
    assertFalse(m.sameValue(new Value.QuantityValue(reduced(1L, "m", 1.0, 1.0, libraryMetre))));

    // 1 m is 100 cm however the scale is written, exactly for integers over whole scales.
    assertTrue(m.sameValue(cm));
    assertTrue(cm.sameValue(m));
    assertTrue(m.sameValue(new Value.QuantityValue(reduced(100.0, "cm", 0.01, 1.0, metre))));
    assertTrue(new Value.QuantityValue(reduced(1.0, "m", 1.0, 1.0, metre)).sameValue(cm));
    assertFalse(m.sameValue(new Value.QuantityValue(reduced(1L, "cm", 1.0, 100.0, metre))));
    assertTrue(new Value.QuantityValue(reduced(1000L, "m", 1.0, 1.0, metre)).sameValue(km));
    assertFalse(new Value.QuantityValue(reduced(1001L, "m", 1.0, 1.0, metre)).sameValue(km));
    assertTrue(
        new Value.QuantityValue(reduced(1000 * huge, "m", 1.0, 1.0, metre))
            .sameValue(new Value.QuantityValue(reduced(huge, "km", 1000.0, 1.0, metre))));
    assertFalse(
        new Value.QuantityValue(reduced(1000 * huge + 1, "m", 1.0, 1.0, metre))
            .sameValue(new Value.QuantityValue(reduced(huge, "km", 1000.0, 1.0, metre))));
    // A whole scale beyond a long is read exactly too, so 1e24 is the double it is, not 10^24.
    assertTrue(
        new Value.QuantityValue(reduced(3L, "x", 0x1p63, 1.0, metre))
            .sameValue(new Value.QuantityValue(reduced(1L, "y", 3 * 0x1p63, 1.0, metre))));
    assertFalse(
        new Value.QuantityValue(reduced(1L, "Ym", 1e24, 1.0, metre))
            .sameValue(new Value.QuantityValue(reduced(1000L, "Zm", 1e21, 1.0, metre))));

    // Different dimensions, or a scale nothing converts through, are never the same value.
    assertFalse(m.sameValue(new Value.QuantityValue(reduced(1L, "s", 1.0, 1.0, second))));
    Value zeroScale = new Value.QuantityValue(reduced(0L, "x", 0.0, 1.0, metre));
    assertFalse(m.sameValue(zeroScale));
    assertFalse(zeroScale.sameValue(zeroScale));

    // Compound units compare over their summed, cancelled factors.
    assertTrue(
        new Value.QuantityValue(reduced(5.4, "km/h", 1000.0, 3600.0, metre, perSecond))
            .sameValue(new Value.QuantityValue(reduced(1.5, "m/s", 1.0, 1.0, perSecond, metre))));
    assertTrue(
        new Value.QuantityValue(reduced(36L, "km/h", 1000.0, 3600.0, metre, perSecond))
            .sameValue(new Value.QuantityValue(reduced(10L, "m/s", 1.0, 1.0, metre, perSecond))));
    assertFalse(
        new Value.QuantityValue(reduced(36L, "km/h", 1000.0, 3600.0, metre, perSecond))
            .sameValue(new Value.QuantityValue(reduced(11L, "m/s", 1.0, 1.0, metre, perSecond))));
    assertTrue(m.sameValue(new Value.QuantityValue(reduced(1L, "m·s/s", 1.0, 1.0, metre, perSecond, second))));
  }

  @Test
  void quantitiesWithoutAReductionCompareByTheUnitAsWritten() {
    Quantity.UnitFactor metre = new Quantity.UnitFactor("SI::metre", 1.0);
    Value m = new Value.QuantityValue(reduced(1L, "m", 1.0, 1.0, metre));
    assertTrue(new Value.QuantityValue(metres(1L)).sameValue(new Value.QuantityValue(metres(1.0))));
    assertFalse(
        new Value.QuantityValue(metres(1L))
            .sameValue(new Value.QuantityValue(new Quantity(100L, Optional.of("cm"), Optional.empty()))));
    assertFalse(new Value.QuantityValue(metres(1L)).sameValue(m));
  }

  @Test
  void collectionsOfQuantitiesFollowTheirSameValue() {
    Quantity.UnitFactor metre = new Quantity.UnitFactor("SI::metre", 1.0);
    Value m = new Value.QuantityValue(reduced(1L, "m", 1.0, 1.0, metre));
    Value cm = new Value.QuantityValue(reduced(100L, "cm", 1.0, 100.0, metre));
    Value km = new Value.QuantityValue(reduced(1L, "km", 1000.0, 1.0, metre));

    // Membership, duplicate detection and set equality follow.
    Value.SetValue lengths = new Value.SetValue(List.of(m, km));
    assertTrue(lengths.contains(cm));
    assertFalse(lengths.contains(new Value.QuantityValue(reduced(1L, "cm", 1.0, 100.0, metre))));
    List<Value> twice = List.of(m, cm);
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(twice));
    assertEquals(
        2, new Value.SetValue(List.of(m, new Value.QuantityValue(reduced(1L, "cm", 1.0, 100.0, metre)))).size());
    Value.SetValue rewritten =
        new Value.SetValue(List.of(new Value.QuantityValue(reduced(1000L, "m", 1.0, 1.0, metre)), cm));
    assertEquals(rewritten, lengths);
    assertEquals(rewritten.hashCode(), lengths.hashCode());
    assertNotEquals(
        new Value.SetValue(
            List.of(
                new Value.QuantityValue(reduced(1000L, "m", 1.0, 1.0, metre)),
                new Value.QuantityValue(reduced(1L, "cm", 1.0, 100.0, metre)))),
        lengths);
    assertTrue(
        new Value.VectorQuantityValue(List.of(reduced(1L, "m", 1.0, 1.0, metre), reduced(1L, "km", 1000.0, 1.0, metre)))
            .sameValue(
                new Value.VectorQuantityValue(
                    List.of(reduced(100L, "cm", 1.0, 100.0, metre), reduced(1000L, "m", 1.0, 1.0, metre)))));
    assertTrue(
        new Value.TensorQuantityValue(List.of(1L, 1L), List.of(reduced(1L, "m", 1.0, 1.0, metre)))
            .sameValue(
                new Value.TensorQuantityValue(List.of(1L, 1L), List.of(reduced(100L, "cm", 1.0, 100.0, metre)))));
  }

  private static Value reference(
      String unit, String unitId, double scaleNum, double scaleDen, Quantity.UnitFactor... factors) {
    return new Value.MeasurementRefValue(
        unit,
        new Quantity.UnitTerm(scaleNum, scaleDen, List.of(factors)),
        Optional.ofNullable(unitId));
  }

  @Test
  void measurementRefsAreTheSameValueOverOneReduction() {
    Quantity.UnitFactor metre = new Quantity.UnitFactor("SI::metre", 1.0);
    Quantity.UnitFactor perMetre = new Quantity.UnitFactor("SI::metre", -1.0);
    Quantity.UnitFactor perSecond = new Quantity.UnitFactor("SI::second", -1.0);
    Value namedSpeed = reference("SI::'m/s'", "SI::'m/s'", 1.0, 1.0, metre, perSecond);
    Value composedSpeed = reference("m / s", null, 1.0, 1.0, perSecond, metre);
    Value km = reference("km", "SI::kilometre", 1000.0, 1.0, metre);
    Value kmAlias = reference("km", "SI::km", 2000.0, 2.0, metre);
    Value rad = reference("rad", "SI::radian", 1.0, 1.0);
    Value sr = reference("sr", "SI::steradian", 1.0, 1.0);
    Value ratio = reference("m / m", null, 1.0, 1.0, metre, perMetre);

    // One reduction at one scale, however it is spelt or which declaration names it.
    assertTrue(namedSpeed.sameValue(composedSpeed));
    assertTrue(composedSpeed.sameValue(namedSpeed));
    assertTrue(km.sameValue(kmAlias));
    assertTrue(reference("km/m", null, 1000.0, 1.0).sameValue(reference("m/mm", null, 1.0, 0.001)));
    assertFalse(km.sameValue(reference("m", "SI::metre", 1.0, 1.0, metre)));
    assertFalse(
        reference("m", "SI::metre", 1.0, 1.0, metre)
            .sameValue(reference("s", "SI::second", 1.0, 1.0, new Quantity.UnitFactor("SI::second", 1.0))));
    Value zeroScale = reference("x", null, 0.0, 1.0, metre);
    assertFalse(zeroScale.sameValue(zeroScale));

    // A named unit of dimension one reduces to nothing, so it is only itself.
    assertFalse(rad.sameValue(sr));
    assertTrue(rad.sameValue(reference("SI::rad", "SI::radian", 1.0, 1.0, metre, perMetre)));
    assertFalse(rad.sameValue(ratio));
    assertTrue(ratio.sameValue(reference("", null, 1.0, 1.0)));

    // Membership, duplicate detection and set equality follow.
    assertTrue(new Value.SetValue(List.of(namedSpeed)).contains(composedSpeed));
    assertFalse(new Value.SetValue(List.of(rad)).contains(sr));
    List<Value> speedTwice = List.of(namedSpeed, composedSpeed);
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(speedTwice));
    List<Value> kmTwice = List.of(km, kmAlias);
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(kmTwice));
    assertEquals(2, new Value.SetValue(List.of(rad, sr)).size());
    Value.SetValue references = new Value.SetValue(List.of(namedSpeed, rad));
    Value.SetValue rewritten = new Value.SetValue(List.of(rad, composedSpeed));
    assertEquals(rewritten, references);
    assertEquals(rewritten.hashCode(), references.hashCode());
    assertNotEquals(new Value.SetValue(List.of(sr, composedSpeed)), references);
  }

  @Test
  void enumerationLiteralsAreTheSameValueByLiteralId() {
    Value red = new Value.EnumerationValue(new EnumLiteral("D::Color::red", "D::Color", "Color::red"));
    Value same = new Value.EnumerationValue(new EnumLiteral("D::Color::red", "E::Palette", "red"));
    Value green = new Value.EnumerationValue(new EnumLiteral("D::Color::green", "D::Color", "Color::red"));
    assertTrue(red.sameValue(same));
    assertFalse(red.sameValue(green));
    assertTrue(new Value.SetValue(List.of(red)).contains(new Value.EnumerationValue(new EnumLiteral("D::Color::red", "", ""))));
    List<Value> twice = List.of(red, same);
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(twice));
    assertEquals(2, new Value.SetValue(List.of(red, green)).size());
    Value.SetValue colours = new Value.SetValue(List.of(red, green));
    Value.SetValue rewritten =
        new Value.SetValue(List.of(new Value.EnumerationValue(new EnumLiteral("D::Color::green", "", "")), same));
    assertEquals(rewritten, colours);
    assertEquals(rewritten.hashCode(), colours.hashCode());
  }

  @Test
  void aTensorQuantityIsShapedAndIndexedInRowMajorOrder() {
    List<Quantity> pascals = new ArrayList<>();
    for (int i = 1; i <= 8; i++) {
      pascals.add(new Quantity((double) i, Optional.of("Pa"), Optional.empty()));
    }
    Value.TensorQuantityValue cube = new Value.TensorQuantityValue(List.of(2L, 2L, 2L), pascals);
    assertEquals(3, cube.rank());
    assertEquals(Optional.of("Pa"), cube.unit());
    assertEquals(1.0, cube.get(0, 0, 0).magnitude());
    assertEquals(6.0, cube.get(1, 0, 1).magnitude());
    assertEquals(8.0, cube.get(1, 1, 1).magnitude());
    assertEquals(new Value.TensorQuantityValue(List.of(2L, 2L, 2L), pascals), cube);
    assertNotEquals(new Value.TensorQuantityValue(List.of(2L, 4L), pascals), cube);

    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(1, 1));
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(1, 1, 1, 1));
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(0, 2, 0));
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(0, -1, 0));

    Value.TensorQuantityValue line = new Value.TensorQuantityValue(List.of(2L), pascals.subList(0, 2));
    assertEquals(1, line.rank());
    Value lineAsValue = line;
    assertNotEquals(new Value.VectorQuantityValue(pascals.subList(0, 2)), lineAsValue);

    Value.TensorQuantityValue mixed =
        new Value.TensorQuantityValue(
            List.of(2L),
            List.of(
                new Quantity(1.0, Optional.of("m"), Optional.empty()),
                new Quantity(2.0, Optional.of("s"), Optional.empty())));
    assertEquals(Optional.empty(), mixed.unit());

    List<Quantity> seven = pascals.subList(0, 7);
    List<Long> cubeShape = List.of(2L, 2L, 2L);
    assertThrows(
        IllegalArgumentException.class, () -> new Value.TensorQuantityValue(cubeShape, seven));
    List<Long> emptyShape = List.of(0L);
    List<Quantity> none = List.of();
    assertThrows(
        IllegalArgumentException.class, () -> new Value.TensorQuantityValue(emptyShape, none));
    List<Long> negativeShape = List.of(-2L, -4L);
    assertThrows(
        IllegalArgumentException.class, () -> new Value.TensorQuantityValue(negativeShape, pascals));
    List<Long> overflowingShape = List.of(Long.MAX_VALUE, 2L);
    IllegalArgumentException overflow =
        assertThrows(
            IllegalArgumentException.class,
            () -> new Value.TensorQuantityValue(overflowingShape, pascals));
    assertInstanceOf(ArithmeticException.class, overflow.getCause());

    List<Long> shape = new ArrayList<>(List.of(8L));
    Value.TensorQuantityValue copied = new Value.TensorQuantityValue(shape, pascals);
    shape.set(0, 4L);
    assertEquals(List.of(8L), copied.dimensions());
  }

  @Test
  void aMetaobjectIsItsElementWhateverItWasCastTo() {
    Value.MetaobjectValue asUsage =
        new Value.MetaobjectValue("Demo::seatBelt", "SysML::Systems::PartUsage");
    Value.MetaobjectValue asFeature = new Value.MetaobjectValue("Demo::seatBelt", "KerML::Feature");
    assertEquals(asUsage, asFeature);
    assertEquals(asUsage.hashCode(), asFeature.hashCode());
    assertTrue(asUsage.sameValue(asFeature));
    assertNotEquals(asUsage, new Value.MetaobjectValue("Demo::Vehicle", "SysML::Systems::PartUsage"));
    assertEquals("SysML::Systems::PartUsage", asUsage.metaclassId());
    // A set holds the element once, however many times it was cast.
    List<Value> cast = List.of(asUsage, asFeature);
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(cast));
    assertThrows(IllegalArgumentException.class, () -> new Value.MetaobjectValue("", "KerML::Feature"));
  }

  @Test
  void anUnsetValueIsNotTheModelsNull() {
    Value unset = new Value.UnsetValue();
    Value modelsNull = new Value.NullValue();
    assertNotEquals(unset, modelsNull);
  }

  @Test
  void aQuantityKeepsIntegerAndRealApart() {
    Quantity integral = new Quantity(5L, Optional.of("kg"), Optional.empty());
    Quantity real = new Quantity(5.0, Optional.of("kg"), Optional.empty());
    assertTrue(integral.isIntegral());
    assertFalse(real.isIntegral());
    assertNotEquals(integral, real);
  }

  @Test
  void anInstanceCopiesItsFeatureValues() {
    Map<String, Instance.FeatureValue> featureValues = new java.util.LinkedHashMap<>();
    featureValues.put(
        "mass",
        new Instance.FeatureValue(
            "mass",
            Optional.of(new Value.RealValue(1500.0)),
            List.of(),
            true,
            Optional.empty()));
    Instance instance = new Instance(1, "Demo::Vehicle", featureValues);
    featureValues.clear();
    Map<String, Instance.FeatureValue> copied = instance.featureValues();
    assertEquals(1, copied.size());
    assertThrows(UnsupportedOperationException.class, copied::clear);
  }

  @Test
  void anInstantiationResolvesReferences() {
    Instance root = new Instance(1, "Demo::Vehicle", Map.of());
    Instance engine = new Instance(2, "Demo::Engine", Map.of());
    Instantiation instantiation = new Instantiation(root, List.of(root, engine), List.of());
    assertEquals(
        Optional.of(engine), instantiation.resolve(new Value.InstanceReference(2)));
    assertEquals(Optional.empty(), instantiation.resolve(new Value.InstanceReference(3)));
  }

  @Test
  void languageReadsTheWireNameAndKnowsAGraph() {
    for (Language language : Language.values()) {
      assertEquals(language, Language.fromWireName(language.wireName()));
    }
    assertEquals(Language.SYSML, Language.fromWireName(""));
    assertThrows(IllegalArgumentException.class, () -> Language.fromWireName("json"));
    assertTrue(Language.API_JSON.isGraph());
    assertTrue(Language.TURTLE.isGraph());
    assertFalse(Language.SYSML.isGraph());
    assertFalse(Language.KERML.isGraph());
    assertTrue(Language.isGraphPath("models/Vehicle.TTL"));
    assertTrue(Language.isGraphPath("vehicle.turtle"));
    assertFalse(Language.isGraphPath("vehicle.json"));
    assertFalse(Language.isGraphPath("vehicle.sysml"));
  }

  @Test
  void diagnosticSeverityReadsTheWireName() {
    assertEquals(Diagnostic.Severity.ERROR, Diagnostic.Severity.fromWireName("error"));
    assertEquals(Diagnostic.Severity.WARNING, Diagnostic.Severity.fromWireName("warning"));
    assertEquals(Diagnostic.Severity.INFO, Diagnostic.Severity.fromWireName("info"));
    assertEquals(Diagnostic.Severity.UNKNOWN, Diagnostic.Severity.fromWireName("hint"));
    assertEquals(Diagnostic.Severity.UNKNOWN, Diagnostic.Severity.fromWireName(""));
  }

  @Test
  void diagnosticCarriesTheWireCode() {
    List<Diagnostic> read =
        Protos.diagnostics(
            List.of(
                org.openmbee.opensysml.proto.Diagnostic.newBuilder()
                    .setSeverity("info")
                    .setMessage("choice point: 2 steppable tokens")
                    .setCode("choice-point")
                    .build(),
                org.openmbee.opensysml.proto.Diagnostic.newBuilder()
                    .setSeverity("error")
                    .setMessage("uncoded")
                    .build()));
    assertEquals("choice-point", read.get(0).code());
    assertEquals("", read.get(1).code());
    assertThrows(
        NullPointerException.class,
        () -> new Diagnostic(Diagnostic.Severity.ERROR, "m", null, Optional.empty()));
  }

  @Test
  void aQueryOutcomeExceptionPreservesItsOutcomeWhenSerialized() throws Exception {
    QueryOutcome outcome =
        new QueryOutcome(
            QueryOutcome.MODEL_ERROR,
            "Named(Duplicates::repeated)",
            List.of(),
            List.of(
                new QueryOutcome.Finding(
                    "Named(Duplicates::repeated)",
                    "Duplicates",
                    "ambiguousName",
                    "Duplicates::repeated (declared 2 times)")),
            List.of(
                new QueryOutcome.Failure(
                    "Feature(mass)",
                    "a feature named mass on the element",
                    new QueryOutcome.Frontier(
                        "Duplicates::repeated",
                        List.of(new QueryOutcome.Frontier.Member("mass", "AttributeUsage")),
                        List.of(new QueryOutcome.Frontier.Feature("mass", "")),
                        List.of("connect"),
                        "mass",
                        14,
                        203,
                        1))),
            0,
            9,
            17);
    QueryOutcomeException original =
        new QueryOutcomeException(StatusCode.FAILED_PRECONDITION, "names 2 elements", outcome);

    ByteArrayOutputStream bytes = new ByteArrayOutputStream();
    try (ObjectOutputStream output = new ObjectOutputStream(bytes)) {
      output.writeObject(original);
    }
    try (ObjectInputStream input =
        new ObjectInputStream(new ByteArrayInputStream(bytes.toByteArray()))) {
      QueryOutcomeException restored = (QueryOutcomeException) input.readObject();
      assertEquals(original.getMessage(), restored.getMessage());
      assertEquals(StatusCode.FAILED_PRECONDITION, restored.status());
      assertEquals(outcome, restored.outcome());
      QueryOutcome.Frontier frontier = restored.outcome().pathFailures().get(0).frontier();
      assertEquals(
          List.of(14, 203, 1),
          List.of(frontier.membersTotal(), frontier.featuresTotal(), frontier.kindsTotal()));
      assertEquals(
          List.of(0, 9, 17),
          List.of(
              restored.outcome().failuresTotal(),
              restored.outcome().findingsTotal(),
              restored.outcome().pathFailuresTotal()));
      List<QueryOutcome.Finding> findings = restored.outcome().findings();
      QueryOutcome.Finding first = findings.get(0);
      assertThrows(UnsupportedOperationException.class, () -> findings.add(first));
    }
  }

  @Test
  void aQueryOutcomeTotalIsNeverBelowTheListItCounts() {
    QueryOutcome.Frontier.Member member = new QueryOutcome.Frontier.Member("cab", "PartUsage");
    QueryOutcome.Frontier.Feature feature = new QueryOutcome.Frontier.Feature("mass", "");
    QueryOutcome.Frontier whole =
        new QueryOutcome.Frontier(
            "Fleet::truck", List.of(member, member), List.of(feature), List.of("connect"), "");
    assertEquals(
        List.of(2, 1, 1),
        List.of(whole.membersTotal(), whole.featuresTotal(), whole.kindsTotal()),
        "a frontier given no totals holds every candidate");
    QueryOutcome.Frontier cut =
        new QueryOutcome.Frontier(
            "Fleet::truck", List.of(member, member), List.of(feature), List.of(), "", 1, 30, -4);
    assertEquals(
        List.of(2, 30, 0),
        List.of(cut.membersTotal(), cut.featuresTotal(), cut.kindsTotal()),
        "a total below the list's size is that size");
    assertEquals(
        whole,
        new QueryOutcome.Frontier(
            whole.at(), whole.members(), whole.features(), whole.kinds(), "", 2, 1, 1));

    QueryOutcome.Failure failure = new QueryOutcome.Failure("Feature(mass)", "a feature", whole);
    QueryOutcome.Finding finding =
        new QueryOutcome.Finding("Named(x)", "Fleet", "ambiguousName", "x");
    QueryOutcome all =
        new QueryOutcome(
            QueryOutcome.MODEL_ERROR, "Named(x)", List.of(), List.of(finding), List.of(failure));
    assertEquals(
        List.of(0, 1, 1),
        List.of(all.failuresTotal(), all.findingsTotal(), all.pathFailuresTotal()));
    QueryOutcome bounded =
        new QueryOutcome(
            QueryOutcome.PATH_ERROR,
            "Feature(mass)",
            List.of(failure, failure),
            List.of(),
            List.of(),
            1,
            0,
            0);
    assertEquals(2, bounded.failuresTotal());
    assertEquals(
        40,
        new QueryOutcome(
                QueryOutcome.PATH_ERROR,
                "Feature(mass)",
                List.of(failure),
                List.of(),
                List.of(),
                40,
                0,
                0)
            .failuresTotal());
  }

  @Test
  void aModelExceptionPreservesDiagnosticsWhenSerialized() throws Exception {
    List<Diagnostic> diagnostics =
        List.of(
            new Diagnostic(
                Diagnostic.Severity.ERROR,
                "invalid model",
                "unresolved",
                Optional.of(new Diagnostic.Span("model.sysml", 2, 3, 2, 8)),
                List.of(new Diagnostic.Fix("Declare a type", true, List.of(
                    new Diagnostic.Edit(Optional.empty(), " : Vehicle"))))),
            new Diagnostic(Diagnostic.Severity.WARNING, "unlocated", "", Optional.empty()));
    DocumentValue.DocumentEvent event =
        new DocumentValue.DocumentEvent(
            "entry",
            new DocumentValue.RealValue(1.5),
            "enter: active",
            Optional.empty(),
            "Machine",
            "active",
            "",
            "",
            Optional.empty(),
            "",
            List.of(),
            List.of(),
            "",
            0,
            0,
            "",
            Optional.empty());
    ModelException original =
        new ModelException(
            "rejected", FailureReason.UNSPECIFIED, diagnostics, List.of(event), 2);

    ByteArrayOutputStream bytes = new ByteArrayOutputStream();
    try (ObjectOutputStream output = new ObjectOutputStream(bytes)) {
      output.writeObject(original);
    }
    try (ObjectInputStream input =
        new ObjectInputStream(new ByteArrayInputStream(bytes.toByteArray()))) {
      ModelException restored = (ModelException) input.readObject();
      assertEquals(original.getMessage(), restored.getMessage());
      assertEquals(List.of(event), restored.trace());
      assertEquals(2, restored.traceDropped());
      List<Diagnostic> restoredDiagnostics = restored.diagnostics();
      Diagnostic first = diagnostics.get(0);
      assertEquals(diagnostics, restoredDiagnostics);
      assertThrows(UnsupportedOperationException.class, () -> restoredDiagnostics.add(first));
    }
  }

  @Test
  void aModelExceptionRejectsExcessiveSerializedDiagnostics() throws Exception {
    ByteArrayOutputStream bytes = new ByteArrayOutputStream();
    try (ObjectOutputStream output = new ExcessiveDiagnosticCountStream(bytes)) {
      output.writeObject(new ModelException("rejected", List.of()));
    }

    try (ObjectInputStream input =
        new ObjectInputStream(new ByteArrayInputStream(bytes.toByteArray()))) {
      InvalidObjectException failure =
          assertThrows(InvalidObjectException.class, input::readObject);
      assertEquals("too many diagnostics", failure.getMessage());
    }
  }

  private static final class ExcessiveDiagnosticCountStream extends ObjectOutputStream {
    private boolean replaceNextInt;

    ExcessiveDiagnosticCountStream(ByteArrayOutputStream output) throws IOException {
      super(output);
    }

    @Override
    public void defaultWriteObject() throws IOException {
      super.defaultWriteObject();
      replaceNextInt = true;
    }

    @Override
    public void writeInt(int value) throws IOException {
      if (replaceNextInt) {
        super.writeInt(Integer.MAX_VALUE);
        replaceNextInt = false;
      } else {
        super.writeInt(value);
      }
    }
  }

  @Test
  void anEditExceptionPreservesItsRefusalWhenSerialized() throws Exception {
    List<Diagnostic> diagnostics =
        List.of(
            new Diagnostic(Diagnostic.Severity.ERROR, "still referred", "", Optional.empty()));
    List<Referrer> referrers =
        List.of(
            new Referrer("EngineUser::Car", "engine_user.sysml"),
            new Referrer("EngineUser::Truck", "engine_user.sysml"));
    List<String> referringElements = List.of("EngineUser::Car (engine_user.sysml)");
    EditException original =
        new EditException(
            "Demo::sc is referred to",
            EditFailure.DELETE_REFERENCED,
            "EDIT_FAILURE_DELETE_REFERENCED",
            diagnostics,
            referringElements,
            referrers);

    ByteArrayOutputStream bytes = new ByteArrayOutputStream();
    try (ObjectOutputStream output = new ObjectOutputStream(bytes)) {
      output.writeObject(original);
    }
    try (ObjectInputStream input =
        new ObjectInputStream(new ByteArrayInputStream(bytes.toByteArray()))) {
      EditException restored = (EditException) input.readObject();
      assertEquals(original.getMessage(), restored.getMessage());
      assertEquals(original.failure(), restored.failure());
      assertEquals(original.failureName(), restored.failureName());
      assertEquals(referrers, restored.referrers());
      assertEquals(referringElements, restored.referringElements());
      assertEquals(diagnostics, restored.diagnostics());
    }
  }

  @Test
  void theExploreEngineNeedsScheduleExploreBesideEngines() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.ENGINES)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.withEngine("explore"));
      assertEquals(Capabilities.SCHEDULE_EXPLORE, refused.capability());
    }
  }

  @Test
  void addingAConnectionNeedsConnectionAuthoringBesideAuthoring() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.APPLY_EDITS, Capabilities.AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      List<Edit> edits =
          List.of(
              new Edit.AddConnection(
                  "Demo::System", "allocation", "a", "b", Optional.empty(), Optional.empty()));
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.applyEdits(edits));
      assertEquals(Capabilities.CONNECTION_AUTHORING, refused.capability());
    }
  }

  @Test
  void newAuthoringOperationsRequireTheirCapabilitiesBeforeRpc() {
    assertEditCapability(
        Edit.AddMember.of("Demo", "part def", "Abstract").withAbstract(true),
        Capabilities.MEMBER_MODIFIERS);
    assertEditCapability(
        Edit.AddMember.of("Demo", "ref", "x"),
        Capabilities.MEMBER_MODIFIERS);
    assertEditCapability(
        Edit.AddMember.of("Demo", "return", "result"),
        Capabilities.MEMBER_MODIFIERS);
    assertEditCapability(Edit.AddSatisfy.of("Demo::r", "Demo::r"), Capabilities.SATISFY_AUTHORING);
    assertEditCapability(
        Edit.AddRequirementConstraint.of("Demo::r", "require", "true"),
        Capabilities.REQUIREMENT_CONSTRAINT_AUTHORING);
    assertEditCapability(
        Edit.AddTransition.of("Demo::S", "idle", "toasting"),
        Capabilities.TRANSITION_AUTHORING);
    assertEditCapability(
        Edit.AddVerify.of("Demo::Case", "Demo::r"),
        Capabilities.VERIFICATION_OBJECTIVE_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo::Case", "objective", ""),
        Capabilities.VERIFICATION_OBJECTIVE_AUTHORING);
    assertEditCapability(
        Edit.AddMetadata.of("Demo", "Demo::M"),
        Capabilities.METADATA_AUTHORING);
    assertEditCapability(
        Edit.addMetadataPrefix("Demo::Part", "Demo::M"),
        Capabilities.METADATA_PREFIX_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "part def", "P")
            .withMetadataPrefixes(List.of("Demo::M")),
        Capabilities.METADATA_AUTHORING);
    assertEditCapability(
        Edit.AddSequence.first("Demo::A", "start"), Capabilities.SEQUENCE_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "assert constraint", "bounded"),
        Capabilities.CONSTRAINT_BODY_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "assert", "bounded"),
        Capabilities.CONSTRAINT_BODY_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "assert not", "bounded"),
        Capabilities.CONSTRAINT_BODY_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "constraint", "bounded").withBodyExpression("x > 1"),
        Capabilities.CONSTRAINT_BODY_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "calc def", "Double").withBodyExpression("x * 2"),
        Capabilities.CONSTRAINT_BODY_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo::S", "do action", "run"),
        Capabilities.STATE_ACTION_AUTHORING);
    assertEditCapability(
        Edit.AddImport.of("Demo", "ScalarValues::*"),
        Capabilities.IMPORT_AUTHORING);
    assertEditCapability(
        Edit.AddDocumentation.of("Demo::A", "Text."), Capabilities.DOCUMENTATION_AUTHORING);
    assertEditCapability(
        Edit.AddMember.of("Demo", "part def", "A").withDoc("Text."),
        Capabilities.DOCUMENTATION_AUTHORING);
    assertEditCapability(Edit.AddComment.of("Demo", "Text."), Capabilities.COMMENT_AUTHORING);
    assertEditCapability(new Edit.AddNote("Demo::A", "Text."), Capabilities.COMMENT_AUTHORING);
  }

  @Test
  void anEmptyConstraintBodyDoesNotRequireConstraintBodyAuthoring() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev", java.util.Set.of(Capabilities.APPLY_EDITS, Capabilities.AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      List<Edit> edits =
          List.of(Edit.AddMember.of("Demo", "constraint", "bounded").withBodyExpression(""));
      assertThrows(TransportException.class, () -> model.applyEdits(edits));
    }
  }

  @Test
  void anAddMemberDirectionRetainsItsBodyExpression() {
    Edit.AddMember member =
        Edit.AddMember.of("Demo", "constraint", "bounded")
            .withBodyExpression("x > 1")
            .withDirection("in");

    assertEquals(Optional.of("x > 1"), member.bodyExpression());
    assertEquals("in", member.direction());
  }

  @Test
  void addingATransitionAlsoRequiresAuthoring() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev", java.util.Set.of(Capabilities.APPLY_EDITS, Capabilities.TRANSITION_AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      List<Edit> edits = List.of(Edit.AddTransition.of("Demo::S", "idle", "toasting"));
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.applyEdits(edits));
      assertEquals(Capabilities.AUTHORING, refused.capability());
    }
  }

  @Test
  void addingASequenceAlsoRequiresAuthoring() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev", java.util.Set.of(Capabilities.APPLY_EDITS, Capabilities.SEQUENCE_AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      List<Edit> edits = List.of(Edit.AddSequence.then("Demo::A", "done"));
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.applyEdits(edits));
      assertEquals(Capabilities.AUTHORING, refused.capability());
    }
  }

  @Test
  void anActionBodyStatementAlsoRequiresItsCapability() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev",
                java.util.Set.of(
                    Capabilities.APPLY_EDITS,
                    Capabilities.AUTHORING,
                    Capabilities.SEQUENCE_AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      Edit.AddSequence statement =
          Edit.AddSequence.thenMember("Demo::A", "assign", "")
              .withTarget("x")
              .withValue("1");
      List<Edit> edits = List.of(statement);
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.applyEdits(edits));
      assertEquals(Capabilities.ACTION_BODY_STATEMENT_AUTHORING, refused.capability());
    }
  }

  @Test
  void addingAnImportAlsoRequiresAuthoring() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev", java.util.Set.of(Capabilities.APPLY_EDITS, Capabilities.IMPORT_AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      List<Edit> edits = List.of(Edit.AddImport.of("Demo", "ScalarValues::*"));
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.applyEdits(edits));
      assertEquals(Capabilities.AUTHORING, refused.capability());
    }
  }

  private static void assertEditCapability(Edit edit, String capability) {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev", java.util.Set.of(Capabilities.APPLY_EDITS, Capabilities.AUTHORING)))) {
      Model model = new Model(limited, "hash", List.of(), List.of());
      List<Edit> edits = List.of(edit);
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.applyEdits(edits));
      assertEquals(capability, refused.capability());
    }
  }

  @Test
  void migrationOptionsCarryTheCompanionFlags() {
    MigrationOptions defaults = MigrationOptions.defaults();
    assertTrue(defaults.fromFormat().isEmpty());
    assertFalse(defaults.report());
    assertFalse(defaults.results());
    assertTrue(defaults.layoutFile().isEmpty());
    assertTrue(defaults.layoutContent().isEmpty());
    assertEquals("", defaults.imageBaseUrl());
    assertFalse(defaults.strict());
    assertEquals("", defaults.projectId());

    MigrationOptions asked =
        defaults
            .withFromFormat("mdzip")
            .withReport(true)
            .withResults(true)
            .withLayoutFile(java.nio.file.Path.of("Model_mtip.xml"))
            .withImageBaseUrl("https://img/")
            .withStrict(true)
            .withProjectId("proj-1");
    assertEquals("proj-1", asked.projectId());
    assertEquals(java.util.Optional.of("mdzip"), asked.fromFormat());
    assertTrue(asked.report() && asked.results() && asked.strict());
    assertEquals(java.util.Optional.of(java.nio.file.Path.of("Model_mtip.xml")), asked.layoutFile());
    assertEquals("https://img/", asked.imageBaseUrl());
    // A layout is a file or inline content; naming one drops the other.
    MigrationOptions inline = asked.withLayoutContent("<mtip/>");
    assertTrue(inline.layoutFile().isEmpty());
    assertEquals(java.util.Optional.of("<mtip/>"), inline.layoutContent());
    java.util.Optional<String> noFormat = java.util.Optional.empty();
    java.util.Optional<java.nio.file.Path> layoutFile =
        java.util.Optional.of(java.nio.file.Path.of("l.xml"));
    java.util.Optional<String> layoutContent = java.util.Optional.of("<mtip/>");
    assertThrows(
        IllegalArgumentException.class,
        () ->
            new MigrationOptions(noFormat, false, false, layoutFile, layoutContent, "", false, ""));
  }

  @Test
  void aMigrationReportAccountsByVerdict() {
    MigrationEntry mapped = new MigrationEntry("_a", "Class", "P::A", "A", "mapped", "");
    MigrationEntry unmapped =
        new MigrationEntry("_u", "«Unit» InstanceSpecification", "P::kg", "", "unmapped", "units");
    MigrationReport report =
        new MigrationReport(
            "Model.xmi",
            "MagicDraw",
            "migrated 2 element(s): 1 mapped, 0 approximated, 1 unmapped",
            1,
            0,
            1,
            0,
            new java.util.ArrayList<>(List.of(mapped, unmapped)),
            "");
    assertEquals(List.of(mapped), report.byVerdict("mapped"));
    assertEquals(List.of(unmapped), report.byVerdict("unmapped"));
    assertEquals(List.of(), report.byVerdict("skipped"));
    List<MigrationEntry> entries = report.entries();
    assertThrows(UnsupportedOperationException.class, () -> entries.add(mapped));

    byte[] png = {(byte) 0x89, 'P', 'N', 'G'};
    java.util.Map<String, byte[]> files = new java.util.LinkedHashMap<>();
    files.put("images/a.png", png);
    Migration migration =
        new Migration("part def A;", "xmi", "sysml", true, "experimental", report, "", files);
    png[0] = 0;
    assertEquals((byte) 0x89, migration.files().get("images/a.png")[0], "files are copied");
    migration.files().get("images/a.png")[0] = 0;
    assertEquals(
        (byte) 0x89, migration.files().get("images/a.png")[0], "files are copied on the way out");
    java.util.Map<String, byte[]> copied = migration.files();
    byte[] empty = new byte[0];
    assertThrows(UnsupportedOperationException.class, () -> copied.put("other", empty));
    assertEquals(report, migration.report());
  }

  @Test
  void capabilitiesNegotiateOnNames() {
    Capabilities capabilities =
        new Capabilities("dev", java.util.Set.of(Capabilities.QUERY, Capabilities.TYPE_FACTS));
    assertTrue(capabilities.has(Capabilities.QUERY));
    assertFalse(capabilities.has(Capabilities.CONVERT));
    capabilities.require(Capabilities.TYPE_FACTS);
    CapabilityException refused =
        assertThrows(CapabilityException.class, () -> capabilities.require(Capabilities.CONVERT));
    assertEquals(Capabilities.CONVERT, refused.capability());
    java.util.Set<String> names = capabilities.names();
    assertThrows(UnsupportedOperationException.class, () -> names.add("invented"));
  }

  @Test
  void optionsRejectWhatWouldFailLater() {
    ConnectionOptions.Builder builder = ConnectionOptions.builder();
    assertThrows(IllegalArgumentException.class, () -> builder.service("localhost", 0));
    assertThrows(IllegalArgumentException.class, () -> builder.expectedBinarySha256("not-a-digest"));
    assertThrows(
        IllegalArgumentException.class, () -> builder.requestTimeout(java.time.Duration.ZERO));
    ConnectionOptions options = ConnectionOptions.defaults();
    assertEquals(Encoding.PROTOBUF, options.encoding());
    assertTrue(options.autoStart());
    assertFalse(options.isolatedService());
    assertEquals(Optional.empty(), options.host());
  }

  @Test
  void refusingToStartWithoutAServiceIsReportedAtOpen() {
    ConnectionOptions options = ConnectionOptions.builder().autoStart(false).build();
    if (System.getenv(ConnectionOptions.SERVICE_ENV) != null) {
      return; // an external service is named in this environment, so opening would succeed
    }
    ServiceStartException refused =
        assertThrows(ServiceStartException.class, () -> Connection.open(options));
    assertTrue(refused.getMessage().contains("autoStart"));
  }

  @Test
  void writerOptionsRequireTheFormCapabilityEvenWithoutAForm() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.RENDER_VIEW)))) {
      RenderViewOptions options =
          new RenderViewOptions(
              RenderViewPorts.MINIMAL, List.of(), 0, "", RenderViewRoles.SEPARATE,
              "", "", "", "", "LR", "", "");
      Model model = limited.model("hash");
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.renderView("v", options));
      assertEquals(Capabilities.RENDER_VIEW_FORM, refused.capability());
    }
  }

  @Test
  void gettingAnInstanceRequiresTheFetchCapabilityBeforeDispatch() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.INSTANCE_PATHS)))) {
      Model model = limited.model("hash");
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> model.getInstance(1));
      assertEquals(Capabilities.INSTANCE_FETCH, refused.capability());
    }
  }

  @Test
  void theCompactFormNeedsConvertCompact() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities(
                "dev", java.util.Set.of(Capabilities.CONVERT, Capabilities.CONVERT_CHECK_DIAGNOSTICS)))) {
      ConversionOptions sysml = ConversionOptions.defaults().withFromFormat("sysml");
      for (ConversionOptions options :
          List.of(
              sysml.withCompact(true),
              sysml.withOmitDerived(true),
              sysml.withKeepDerived(List.of("qualifiedName")))) {
        CapabilityException refused =
            assertThrows(
                CapabilityException.class,
                () -> limited.convert("package P;", "api-json", options));
        assertEquals(Capabilities.CONVERT_COMPACT, refused.capability());
      }
      ConversionOptions libraryStubs = sysml.withIncludeLibraryStubs(true);
      CapabilityException refused =
          assertThrows(
              CapabilityException.class,
              () -> limited.convert("package P;", "api-json", libraryStubs));
      assertEquals(Capabilities.CONVERT_LIBRARY_STUBS, refused.capability());
    }
  }

  @Test
  void theChecksDiagnosticsNeedConvertCheckDiagnostics() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.CONVERT, Capabilities.CONVERT_COMPACT)))) {
      ConversionOptions options =
          ConversionOptions.defaults().withFromFormat("sysml").withIncludeCheckDiagnostics(true);
      CapabilityException refused =
          assertThrows(
              CapabilityException.class, () -> limited.convert("package P;", "api-json", options));
      assertEquals(Capabilities.CONVERT_CHECK_DIAGNOSTICS, refused.capability());
    }
  }

  @Test
  void aBaseModelNeedsParseSourcesAffectedAndSeveralDocuments() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.PARSE_SOURCES)))) {
      ParseOptions related = ParseOptions.defaults().withBaseModelHash("base-hash");
      List<SourceDocument> documents = List.of(SourceDocument.inline("a.sysml", "package A;"));
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> limited.parseSources(documents, related));
      assertEquals(Capabilities.PARSE_SOURCES_AFFECTED, refused.capability());
      assertThrows(IllegalArgumentException.class, () -> limited.parse("package A;", related));
      ParseOptions defaults = ParseOptions.defaults();
      assertThrows(IllegalArgumentException.class, () -> defaults.withBaseModelHash(""));
    }
  }

  @Test
  void aTransientParseNeedsParseSourcesKeepAndSeveralDocuments() {
    try (Connection limited =
        new Connection(
            new ConnectTransport(
                "127.0.0.1:1", Encoding.PROTOBUF, Duration.ofSeconds(1), Optional.empty()),
            new Capabilities("dev", java.util.Set.of(Capabilities.PARSE_SOURCES)))) {
      ParseOptions transientParse = ParseOptions.defaults().withKeep(false);
      assertEquals(Optional.of(false), transientParse.keep());
      assertEquals(Optional.empty(), ParseOptions.defaults().keep());
      ParseOptions threeArguments = new ParseOptions(Language.SYSML, true, Optional.of("base-hash"));
      assertEquals(Optional.of("base-hash"), threeArguments.baseModelHash());
      assertEquals(Optional.empty(), threeArguments.keep());
      List<SourceDocument> documents = List.of(SourceDocument.inline("a.sysml", "package A;"));
      CapabilityException refused =
          assertThrows(CapabilityException.class, () -> limited.parseSources(documents, transientParse));
      assertEquals(Capabilities.PARSE_SOURCES_KEEP, refused.capability());
      assertThrows(IllegalArgumentException.class, () -> limited.parse("package A;", transientParse));
    }
  }

  @Test
  void conversionOptionsDefaultToTheElementArrayWithoutCheckDiagnostics() {
    ConversionOptions defaults = ConversionOptions.defaults();
    assertFalse(defaults.compact());
    assertFalse(defaults.omitDerived());
    assertEquals(List.of(), defaults.keepDerived());
    assertFalse(defaults.includeCheckDiagnostics());
    ConversionOptions asked =
        defaults.withCompact(true).withOmitDerived(true).withKeepDerived(List.of("name"))
            .withIncludeCheckDiagnostics(true);
    assertEquals(
        new ConversionOptions(
            Optional.empty(), false, Optional.empty(), false, true, true, List.of("name"), true),
        asked);
    assertEquals(defaults, new ConversionOptions(Optional.empty(), false));
  }
}
