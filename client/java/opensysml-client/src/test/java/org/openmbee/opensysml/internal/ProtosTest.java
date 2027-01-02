package org.openmbee.opensysml.internal;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import org.openmbee.opensysml.Diagnostic;
import org.openmbee.opensysml.ElementProperties;
import org.openmbee.opensysml.ElementRef;
import org.openmbee.opensysml.OperationResult;
import org.openmbee.opensysml.Instance;
import org.openmbee.opensysml.InstancePaths;
import org.openmbee.opensysml.Instantiation;
import org.openmbee.opensysml.Quantity;
import org.openmbee.opensysml.Symbol;
import org.openmbee.opensysml.TransportException;
import org.openmbee.opensysml.Value;
import org.openmbee.opensysml.proto.Array;
import org.openmbee.opensysml.proto.AttributeInfo;
import org.openmbee.opensysml.proto.Complex;
import org.openmbee.opensysml.proto.DiagnosticEdit;
import org.openmbee.opensysml.proto.DiagnosticFix;
import org.openmbee.opensysml.proto.FeatureValue;
import org.openmbee.opensysml.proto.Function;
import org.openmbee.opensysml.proto.MeasurementRef;
import org.openmbee.opensysml.proto.Span;
import org.openmbee.opensysml.proto.SymbolInfo;
import org.openmbee.opensysml.proto.TensorQuantity;
import org.openmbee.opensysml.proto.UnitFactor;
import org.openmbee.opensysml.proto.UnitTerm;
import org.openmbee.opensysml.proto.ValueSequence;
import org.openmbee.opensysml.proto.ValueSet;
import org.openmbee.opensysml.proto.Vector;
import org.openmbee.opensysml.proto.VectorQuantity;
import java.util.List;
import java.util.Optional;
import org.junit.jupiter.api.Test;

/** Reading the wire into the client's own types, including what a future service may send. */
class ProtosTest {

  @Test
  void readsDiagnosticFixesInOrderAndDefaultsToEmpty() {
    var wire =
        org.openmbee.opensysml.proto.Diagnostic.newBuilder()
            .addFixes(
                DiagnosticFix.newBuilder()
                    .setTitle("Declare a type")
                    .setPreferred(true)
                    .addEdits(
                        DiagnosticEdit.newBuilder()
                            .setSpan(Span.newBuilder().setFile("a.sysml")
                                .setStartLine(2).setStartCol(5).setEndLine(2).setEndCol(5))
                            .setNewText(" : Vehicle"))
                    .addEdits(DiagnosticEdit.newBuilder().setNewText(";")))
            .addFixes(DiagnosticFix.newBuilder().setTitle("Alternative"))
            .build();
    var diagnostic = Protos.diagnostics(List.of(wire)).get(0);
    var expected = List.of(
        new Diagnostic.Fix("Declare a type", true, List.of(
            new Diagnostic.Edit(Optional.of(new Diagnostic.Span("a.sysml", 2, 5, 2, 5)), " : Vehicle"),
            new Diagnostic.Edit(Optional.empty(), ";"))),
        new Diagnostic.Fix("Alternative", false, List.of()));
    assertEquals(expected, diagnostic.fixes());
    assertEquals(wire.getFixesList(), diagnostic.fixes().stream().map(Protos::proto).toList());
    var fixes = diagnostic.fixes();
    assertThrows(UnsupportedOperationException.class, fixes::clear);
    var edits = fixes.get(0).edits();
    assertThrows(UnsupportedOperationException.class, edits::clear);
    assertTrue(Protos.diagnostics(List.of(wire.toBuilder().clearFixes().build())).get(0).fixes().isEmpty());
    assertTrue(new Diagnostic(Diagnostic.Severity.WARNING, "m", "", Optional.empty()).fixes().isEmpty());
  }

  @Test
  void aScalarValuedEnumLiteralKeepsTheScalarItEquals() {
    var high =
        org.openmbee.opensysml.proto.EnumLiteral.newBuilder()
            .setLiteralId("D::Level::high")
            .setEnumerationId("D::Level")
            .setName("Level::high")
            .setValue(org.openmbee.opensysml.proto.Value.newBuilder().setIntValue(3))
            .build();
    var red =
        org.openmbee.opensysml.proto.EnumLiteral.newBuilder()
            .setLiteralId("D::Color::red")
            .setEnumerationId("D::Color")
            .setName("Color::red")
            .build();
    assertEquals(
        Optional.of(
            new Value.EnumerationValue(
                new org.openmbee.opensysml.EnumLiteral(
                    "D::Level::high", "D::Level", "Level::high", Optional.of(new Value.IntegerValue(3))))),
        Protos.value(org.openmbee.opensysml.proto.Value.newBuilder().setEnumLiteral(high).build()));
    assertEquals(
        Optional.of(
            new Value.EnumerationValue(
                new org.openmbee.opensysml.EnumLiteral("D::Color::red", "D::Color", "Color::red"))),
        Protos.value(org.openmbee.opensysml.proto.Value.newBuilder().setEnumLiteral(red).build()));
    // A scalar that is present but of no known kind is malformed, not absent.
    var unreadable =
        org.openmbee.opensysml.proto.EnumLiteral.newBuilder()
            .setLiteralId("D::Level::high")
            .setValue(org.openmbee.opensysml.proto.Value.newBuilder())
            .build();
    var malformed =
        org.openmbee.opensysml.proto.Value.newBuilder().setEnumLiteral(unreadable).build();
    assertThrows(TransportException.class, () -> Protos.value(malformed));
  }

  @Test
  void aValueOfNoKindIsAbsentRatherThanGuessed() {
    assertEquals(Optional.empty(), Protos.value(org.openmbee.opensysml.proto.Value.getDefaultInstance()));
  }

  @Test
  void aComplexNumberReadsAsOneValueWithBothParts() {
    org.openmbee.opensysml.proto.Value complex =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setComplex(Complex.newBuilder().setReal(1.5).setImaginary(-2.0))
            .build();
    assertEquals(Optional.of(new Value.ComplexValue(1.5, -2.0)), Protos.value(complex));

    // Proto3 defaults are zero, so a Complex with neither part set is 0 + 0i.
    org.openmbee.opensysml.proto.Value zero =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setComplex(Complex.getDefaultInstance())
            .build();
    assertEquals(Optional.of(new Value.ComplexValue(0.0, 0.0)), Protos.value(zero));

    org.openmbee.opensysml.proto.Value sequence =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(
                ValueSequence.newBuilder()
                    .addElements(complex)
                    .addElements(
                        org.openmbee.opensysml.proto.Value.newBuilder()
                            .setComplex(Complex.newBuilder().setReal(3.0).setImaginary(4.0))))
            .build();
    assertEquals(
        Optional.of(
            new Value.Sequence(
                List.of(new Value.ComplexValue(1.5, -2.0), new Value.ComplexValue(3.0, 4.0)))),
        Protos.value(sequence));
  }

  @Test
  void anIntegerBeyondLongIsReadAndWrittenExactly() {
    java.math.BigInteger twoTo70 = java.math.BigInteger.ONE.shiftLeft(70);
    var wire =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setBigIntValue("1180591620717411303424")
            .build();
    Value read = Protos.value(wire).orElseThrow();
    assertEquals(new Value.BigIntegerValue(twoTo70), read);
    assertEquals(wire, Protos.proto(read));
    assertTrue(read.sameValue(new Value.RealValue(0x1p70)));
    assertFalse(read.sameValue(new Value.RealValue(0x1p71)));
    assertFalse(read.sameValue(new Value.IntegerValue(Long.MAX_VALUE)));
    assertEquals(0x1p70, read.asDouble());
    for (String malformed : List.of("", "-", "007", "+5", "1e3", "9223372036854775807")) {
      var bad = org.openmbee.opensysml.proto.Value.newBuilder().setBigIntValue(malformed).build();
      assertThrows(TransportException.class, () -> Protos.value(bad), malformed);
    }
    java.math.BigInteger withinLong = java.math.BigInteger.valueOf(Long.MIN_VALUE);
    assertThrows(IllegalArgumentException.class, () -> new Value.BigIntegerValue(withinLong));
    var quantity =
        org.openmbee.opensysml.proto.Quantity.newBuilder()
            .setBigIntMagnitude("-9223372036854775809")
            .setUnit("kg")
            .build();
    Quantity kilograms = Protos.quantity(quantity);
    assertEquals(new java.math.BigInteger("-9223372036854775809"), kilograms.magnitude());
    assertTrue(kilograms.isIntegral());
    assertEquals(
        org.openmbee.opensysml.proto.Value.newBuilder().setQuantity(quantity).build(),
        Protos.proto(new Value.QuantityValue(kilograms)));
  }

  @Test
  void aQuantityKeepsTheValueTypeItIsHeldAsAcrossARoundTrip() {
    var held = metres(5.0).toBuilder().setValueType("ISQSpaceTime::LengthValue").build();
    Quantity read = Protos.quantity(held);
    assertEquals(Optional.of("ISQSpaceTime::LengthValue"), read.valueType());
    assertEquals(
        org.openmbee.opensysml.proto.Value.newBuilder().setQuantity(held).build(),
        Protos.proto(new Value.QuantityValue(read)));

    // One held as no type reads back with none, as one a caller builds has none.
    Quantity bare = Protos.quantity(metres(5.0));
    assertEquals(Optional.empty(), bare.valueType());
    assertEquals(bare, new Quantity(5.0, Optional.of("m"), bare.reduction()));
    assertEquals("", Protos.proto(new Value.QuantityValue(bare)).getQuantity().getValueType());
  }

  private static org.openmbee.opensysml.proto.Value integer(long value) {
    return org.openmbee.opensysml.proto.Value.newBuilder().setIntValue(value).build();
  }

  private static org.openmbee.opensysml.proto.Value real(double value) {
    return org.openmbee.opensysml.proto.Value.newBuilder().setRealValue(value).build();
  }

  private static org.openmbee.opensysml.proto.Quantity metres(double magnitude) {
    return org.openmbee.opensysml.proto.Quantity.newBuilder()
        .setRealMagnitude(magnitude)
        .setUnit("m")
        .setUnitTerm(
            UnitTerm.newBuilder()
                .setScaleNum(1.0)
                .setScaleDen(1.0)
                .addFactors(UnitFactor.newBuilder().setUnitId("SI::metre").setExponent(1.0)))
        .build();
  }

  private static final Quantity.UnitTerm METRE =
      new Quantity.UnitTerm(1.0, 1.0, List.of(new Quantity.UnitFactor("SI::metre", 1.0)));

  private static org.openmbee.opensysml.proto.Value array(
      List<Long> dimensions, org.openmbee.opensysml.proto.Value... elements) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setArray(Array.newBuilder().addAllDimensions(dimensions).addAllElements(List.of(elements)))
        .build();
  }

  private static org.openmbee.opensysml.proto.Value vector(
      org.openmbee.opensysml.proto.Value... components) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setVector(Vector.newBuilder().addAllComponents(List.of(components)))
        .build();
  }

  private static org.openmbee.opensysml.proto.Value vectorQuantity(
      org.openmbee.opensysml.proto.Quantity... components) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setVectorQuantity(VectorQuantity.newBuilder().addAllComponents(List.of(components)))
        .build();
  }

  @Test
  void anArrayReadsWithItsShapeAndItsElementsInRowMajorOrder() {
    Value.ArrayValue grid =
        (Value.ArrayValue)
            Protos.value(
                    array(
                        List.of(2L, 3L),
                        integer(1), integer(2), integer(3), integer(4), integer(5), integer(6)))
                .orElseThrow();
    assertEquals(List.of(2L, 3L), grid.dimensions());
    assertEquals(2, grid.rank());
    assertEquals(new Value.IntegerValue(6), grid.get(1, 2));
    assertEquals(new Value.IntegerValue(2), grid.get(0, 1));
    assertEquals(
        new Value.ArrayValue(
            List.of(2L, 3L),
            List.of(
                new Value.IntegerValue(1), new Value.IntegerValue(2), new Value.IntegerValue(3),
                new Value.IntegerValue(4), new Value.IntegerValue(5), new Value.IntegerValue(6))),
        grid);

    // Rank 0 holds exactly one element; rank 1 and 3 keep every extent.
    Value.ArrayValue scalar =
        (Value.ArrayValue) Protos.value(array(List.of(), real(7.0))).orElseThrow();
    assertEquals(0, scalar.rank());
    assertEquals(new Value.RealValue(7.0), scalar.get());
    Value.ArrayValue cube =
        (Value.ArrayValue)
            Protos.value(
                    array(
                        List.of(2L, 2L, 2L),
                        integer(0), integer(1), integer(2), integer(3),
                        integer(4), integer(5), integer(6), integer(7)))
                .orElseThrow();
    assertEquals(new Value.IntegerValue(5), cube.get(1, 0, 1));

    // An element is any value: a nested array holding a quantity, or a vector.
    Value nested =
        Protos.value(
                array(
                    List.of(2L),
                    array(
                        List.of(1L),
                        org.openmbee.opensysml.proto.Value.newBuilder().setQuantity(metres(3.0)).build()),
                    vector(real(1.0), real(2.0))))
            .orElseThrow();
    assertEquals(
        new Value.ArrayValue(
            List.of(2L),
            List.of(
                new Value.ArrayValue(
                    List.of(1L),
                    List.of(
                        new Value.QuantityValue(
                            new Quantity(3.0, Optional.of("m"), Optional.of(METRE))))),
                new Value.VectorValue(List.of(new Value.RealValue(1.0), new Value.RealValue(2.0))))),
        nested);
  }

  @Test
  void anArrayWhoseElementsDoNotFillItsShapeIsRefused() {
    org.openmbee.opensysml.proto.Value twoOfSix = array(List.of(2L, 3L), integer(1), integer(2));
    TransportException short_ =
        assertThrows(TransportException.class, () -> Protos.value(twoOfSix));
    assertTrue(short_.getMessage().contains("malformed array"), short_.getMessage());
    org.openmbee.opensysml.proto.Value zeroExtent = array(List.of(0L));
    assertThrows(TransportException.class, () -> Protos.value(zeroExtent));
    org.openmbee.opensysml.proto.Value negativeExtent = array(List.of(-1L), integer(1));
    assertThrows(TransportException.class, () -> Protos.value(negativeExtent));
    List<Long> shape = List.of(2L);
    List<Value> one = List.of(new Value.IntegerValue(1));
    assertThrows(IllegalArgumentException.class, () -> new Value.ArrayValue(shape, one));
    Value.ArrayValue two =
        new Value.ArrayValue(shape, List.of(new Value.IntegerValue(1), new Value.IntegerValue(2)));
    assertThrows(IndexOutOfBoundsException.class, () -> two.get(2));
    assertThrows(IndexOutOfBoundsException.class, () -> two.get(0, 0));
  }

  @Test
  void aVectorReadsAsOneValueKeepingIntegerAndRealApart() {
    Value.VectorValue reals =
        (Value.VectorValue) Protos.value(vector(real(3.0), real(4.0))).orElseThrow();
    assertEquals(2, reals.dimension());
    assertEquals(List.of(new Value.RealValue(3.0), new Value.RealValue(4.0)), reals.components());
    assertNotEquals(
        new Value.Sequence(List.of(new Value.RealValue(3.0), new Value.RealValue(4.0))), (Value) reals);
    assertEquals(
        new Value.VectorValue(List.of(new Value.IntegerValue(1), new Value.RealValue(2.5))),
        Protos.value(vector(integer(1), real(2.5))).orElseThrow());
    assertEquals(new Value.VectorValue(List.of()), Protos.value(vector()).orElseThrow());

    org.openmbee.opensysml.proto.Value oneThenTwo =
        vector(real(1.0), org.openmbee.opensysml.proto.Value.newBuilder().setStringValue("two").build());
    TransportException text =
        assertThrows(TransportException.class, () -> Protos.value(oneThenTwo));
    assertTrue(text.getMessage().contains("not a number"), text.getMessage());
    org.openmbee.opensysml.proto.Value unset = vector(org.openmbee.opensysml.proto.Value.getDefaultInstance());
    assertThrows(TransportException.class, () -> Protos.value(unset));
    List<Value> aBoolean = List.of(new Value.BooleanValue(true));
    assertThrows(IllegalArgumentException.class, () -> new Value.VectorValue(aBoolean));
  }

  @Test
  void aVectorQuantityReadsOneQuantityPerComponentEachWithItsUnit() {
    Value.VectorQuantityValue position =
        (Value.VectorQuantityValue)
            Protos.value(vectorQuantity(metres(3.0), metres(4.0))).orElseThrow();
    assertEquals(2, position.dimension());
    assertEquals(Optional.of("m"), position.unit());
    assertEquals(
        List.of(
            new Quantity(3.0, Optional.of("m"), Optional.of(METRE)),
            new Quantity(4.0, Optional.of("m"), Optional.of(METRE))),
        position.components());

    // The units may differ per component, and a composed unit keeps its reduction.
    org.openmbee.opensysml.proto.Quantity speed =
        org.openmbee.opensysml.proto.Quantity.newBuilder()
            .setRealMagnitude(5.0)
            .setUnit("m/s")
            .setUnitTerm(
                UnitTerm.newBuilder()
                    .setScaleNum(1.0)
                    .setScaleDen(1.0)
                    .addFactors(UnitFactor.newBuilder().setUnitId("SI::metre").setExponent(1.0))
                    .addFactors(UnitFactor.newBuilder().setUnitId("SI::second").setExponent(-1.0)))
            .build();
    Value.VectorQuantityValue mixed =
        (Value.VectorQuantityValue) Protos.value(vectorQuantity(metres(1.0), speed)).orElseThrow();
    assertEquals(Optional.empty(), mixed.unit());
    assertEquals(Optional.of("m/s"), mixed.components().get(1).unit());
    assertEquals(
        List.of(
            new Quantity.UnitFactor("SI::metre", 1.0), new Quantity.UnitFactor("SI::second", -1.0)),
        mixed.components().get(1).reduction().orElseThrow().factors());

    org.openmbee.opensysml.proto.Value noComponents = vectorQuantity();
    TransportException empty =
        assertThrows(TransportException.class, () -> Protos.value(noComponents));
    assertTrue(empty.getMessage().contains("no components"), empty.getMessage());
    List<Quantity> none = List.of();
    assertThrows(IllegalArgumentException.class, () -> new Value.VectorQuantityValue(none));
  }

  private static org.openmbee.opensysml.proto.Value set(
      org.openmbee.opensysml.proto.Value... elements) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setSet(ValueSet.newBuilder().addAllElements(List.of(elements)))
        .build();
  }

  private static org.openmbee.opensysml.proto.Value tensor(
      List<Long> dimensions, org.openmbee.opensysml.proto.Quantity... components) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setTensorQuantity(
            TensorQuantity.newBuilder()
                .addAllDimensions(dimensions)
                .addAllComponents(List.of(components)))
        .build();
  }

  @Test
  void aSetHoldsEachMemberOnceAndComparesInAnyOrder() {
    Value.SetValue members =
        (Value.SetValue) Protos.value(set(integer(1), integer(2), integer(3))).orElseThrow();
    assertEquals(3, members.size());
    assertTrue(!members.isEmpty());
    assertEquals(
        List.of(new Value.IntegerValue(1), new Value.IntegerValue(2), new Value.IntegerValue(3)),
        members.elements());
    assertTrue(members.contains(new Value.IntegerValue(2)));
    assertTrue(!members.contains(new Value.IntegerValue(4)));
    assertTrue(members.contains(new Value.RealValue(2.0)));
    assertTrue(!members.contains(new Value.RealValue(2.5)));

    // The same members in another order are the same set, with the same hash; a sequence is not.
    Value.SetValue reordered =
        new Value.SetValue(
            List.of(new Value.IntegerValue(3), new Value.IntegerValue(1), new Value.IntegerValue(2)));
    assertEquals(members, reordered);
    assertEquals(members.hashCode(), reordered.hashCode());
    Value inOrder =
        new Value.Sequence(
            List.of(new Value.IntegerValue(1), new Value.IntegerValue(2), new Value.IntegerValue(3)));
    assertFalse(members.sameValue(inOrder));
    assertFalse(inOrder.sameValue(members));
    assertNotEquals(
        members, new Value.SetValue(List.of(new Value.IntegerValue(1), new Value.IntegerValue(2))));

    // An empty set is a set; a set nests in a set and in a sequence.
    Value.SetValue empty = (Value.SetValue) Protos.value(set()).orElseThrow();
    assertTrue(empty.isEmpty());
    Value.SetValue nested = (Value.SetValue) Protos.value(set(set(integer(1)), set())).orElseThrow();
    assertEquals(2, nested.size());
    assertTrue(nested.contains(empty));
    Value.Sequence holding =
        (Value.Sequence)
            Protos.value(
                    org.openmbee.opensysml.proto.Value.newBuilder()
                        .setSequence(
                            ValueSequence.newBuilder().addElements(set(integer(1))).addElements(integer(2)))
                        .build())
                .orElseThrow();
    assertEquals(new Value.SetValue(List.of(new Value.IntegerValue(1))), holding.elements().get(0));

    // A member listed twice is not a set, on the wire or in the constructor.
    org.openmbee.opensysml.proto.Value twice = set(integer(1), integer(1));
    TransportException repeated =
        assertThrows(TransportException.class, () -> Protos.value(twice));
    assertTrue(repeated.getMessage().contains("twice"), repeated.getMessage());
    List<Value> duplicated = List.of(new Value.StringValue("a"), new Value.StringValue("a"));
    assertThrows(IllegalArgumentException.class, () -> new Value.SetValue(duplicated));
    org.openmbee.opensysml.proto.Value unknown =
        set(org.openmbee.opensysml.proto.Value.getDefaultInstance());
    assertThrows(TransportException.class, () -> Protos.value(unknown));

    // A null and the empty collections are one member: the absent value however spelt.
    org.openmbee.opensysml.proto.Value nul =
        org.openmbee.opensysml.proto.Value.newBuilder().setNull("").build();
    org.openmbee.opensysml.proto.Value emptySequence =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(ValueSequence.newBuilder())
            .build();
    for (org.openmbee.opensysml.proto.Value spelt :
        List.of(
            set(nul, emptySequence),
            set(integer(1), nul, set()),
            set(emptySequence, set()),
            set(set(nul, integer(1)), set(integer(1), emptySequence)))) {
      TransportException absent = assertThrows(TransportException.class, () -> Protos.value(spelt));
      assertTrue(absent.getMessage().contains("twice"), absent.getMessage());
    }
    assertEquals(2, ((Value.SetValue) Protos.value(set(nul, integer(0))).orElseThrow()).size());
    assertEquals(
        2, ((Value.SetValue) Protos.value(set(set(), set(set()))).orElseThrow()).size());
  }

  @Test
  void aTensorQuantityKeepsItsRankShapeAndRowMajorComponents() {
    Value.TensorQuantityValue cube =
        (Value.TensorQuantityValue)
            Protos.value(
                    tensor(
                        List.of(2L, 2L, 2L),
                        metres(1), metres(2), metres(3), metres(4),
                        metres(5), metres(6), metres(7), metres(8)))
                .orElseThrow();
    assertEquals(3, cube.rank());
    assertEquals(List.of(2L, 2L, 2L), cube.dimensions());
    assertEquals(8, cube.components().size());
    assertEquals(Optional.of("m"), cube.unit());
    assertEquals(6.0, cube.get(1, 0, 1).magnitude().doubleValue());
    assertEquals(1.0, cube.get(0, 0, 0).magnitude().doubleValue());
    assertEquals(8.0, cube.get(1, 1, 1).magnitude().doubleValue());
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(1, 1));
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(1, 1, 1, 0));
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(2, 0, 0));
    assertThrows(IndexOutOfBoundsException.class, () -> cube.get(0, -1, 0));

    // A rank-one tensor stays a tensor, never a vector quantity.
    Value line = Protos.value(tensor(List.of(2L), metres(1), metres(2))).orElseThrow();
    assertTrue(line instanceof Value.TensorQuantityValue, line.toString());
    assertNotEquals(
        line,
        new Value.VectorQuantityValue(
            List.of(
                new Quantity(1.0, Optional.of("m"), Optional.of(METRE)),
                new Quantity(2.0, Optional.of("m"), Optional.of(METRE)))));

    // Components with differing units report no shared one.
    org.openmbee.opensysml.proto.Quantity speed =
        org.openmbee.opensysml.proto.Quantity.newBuilder().setIntMagnitude(5).setUnit("m/s").build();
    Value.TensorQuantityValue mixed =
        (Value.TensorQuantityValue)
            Protos.value(tensor(List.of(1L, 2L), metres(1), speed)).orElseThrow();
    assertEquals(Optional.empty(), mixed.unit());
    assertEquals(5L, mixed.get(0, 1).magnitude());

    // Shape and components must agree, and every dimension is positive.
    org.openmbee.opensysml.proto.Value shortOne = tensor(List.of(2L, 2L), metres(1), metres(2), metres(3));
    TransportException few = assertThrows(TransportException.class, () -> Protos.value(shortOne));
    assertTrue(few.getMessage().contains("want 4"), few.getMessage());
    org.openmbee.opensysml.proto.Value scalarWithTwo = tensor(List.of(), metres(1), metres(2));
    assertThrows(TransportException.class, () -> Protos.value(scalarWithTwo));
    org.openmbee.opensysml.proto.Value zero = tensor(List.of(0L));
    TransportException nonPositive = assertThrows(TransportException.class, () -> Protos.value(zero));
    assertTrue(nonPositive.getMessage().contains("not positive"), nonPositive.getMessage());
    org.openmbee.opensysml.proto.Value negative = tensor(List.of(-1L), metres(1));
    assertThrows(TransportException.class, () -> Protos.value(negative));
    org.openmbee.opensysml.proto.Value overflow = tensor(List.of(Long.MAX_VALUE, 2L));
    assertThrows(TransportException.class, () -> Protos.value(overflow));
    org.openmbee.opensysml.proto.Value noMagnitude =
        tensor(List.of(1L), org.openmbee.opensysml.proto.Quantity.newBuilder().setUnit("m").build());
    TransportException unmeasured =
        assertThrows(TransportException.class, () -> Protos.value(noMagnitude));
    assertTrue(unmeasured.getMessage().contains("no magnitude"), unmeasured.getMessage());
    List<Long> twoWide = List.of(2L);
    List<Quantity> none = List.of();
    assertThrows(IllegalArgumentException.class, () -> new Value.TensorQuantityValue(twoWide, none));
  }

  private static org.openmbee.opensysml.proto.Value measurementRef(MeasurementRef.Builder ref) {
    return org.openmbee.opensysml.proto.Value.newBuilder().setMeasurementRef(ref).build();
  }

  private static UnitTerm.Builder unitTerm(double scale, UnitFactor.Builder... factors) {
    UnitTerm.Builder term = UnitTerm.newBuilder().setScaleNum(scale).setScaleDen(1.0);
    for (UnitFactor.Builder factor : factors) {
      term.addFactors(factor);
    }
    return term;
  }

  private static UnitFactor.Builder factor(String unitId, double exponent) {
    return UnitFactor.newBuilder().setUnitId(unitId).setExponent(exponent);
  }

  @Test
  void aMeasurementReferenceReadsItsUnitItsReductionAndTheDeclarationItNames() {
    Value.MeasurementRefValue km =
        (Value.MeasurementRefValue)
            Protos.value(
                    measurementRef(
                        MeasurementRef.newBuilder()
                            .setUnit("km")
                            .setUnitId("SI::kilometre")
                            .setUnitTerm(unitTerm(1000.0, factor("SI::metre", 1.0)))))
                .orElseThrow();
    assertEquals("km", km.unit());
    assertEquals(Optional.of("SI::kilometre"), km.unitId());
    assertEquals(
        new Quantity.UnitTerm(1000.0, 1.0, List.of(new Quantity.UnitFactor("SI::metre", 1.0))),
        km.reduction());

    // A unit an operation composed names no declaration, and none is invented for it.
    Value.MeasurementRefValue speed =
        (Value.MeasurementRefValue)
            Protos.value(
                    measurementRef(
                        MeasurementRef.newBuilder()
                            .setUnit("m/s")
                            .setUnitTerm(
                                unitTerm(1.0, factor("SI::metre", 1.0), factor("SI::second", -1.0)))))
                .orElseThrow();
    assertEquals(Optional.empty(), speed.unitId());
    assertEquals(
        List.of(
            new Quantity.UnitFactor("SI::metre", 1.0), new Quantity.UnitFactor("SI::second", -1.0)),
        speed.reduction().factors());

    // Naming no unit, or a unit without its reduction, is malformed at any depth.
    org.openmbee.opensysml.proto.Value noUnit = measurementRef(MeasurementRef.newBuilder());
    TransportException nothing =
        assertThrows(TransportException.class, () -> Protos.value(noUnit));
    assertTrue(nothing.getMessage().contains("names no unit"), nothing.getMessage());
    org.openmbee.opensysml.proto.Value noReduction =
        measurementRef(MeasurementRef.newBuilder().setUnit("km"));
    TransportException unreduced =
        assertThrows(TransportException.class, () -> Protos.value(noReduction));
    assertTrue(unreduced.getMessage().contains("km: it has no reduction"), unreduced.getMessage());
    org.openmbee.opensysml.proto.Value nested =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(
                ValueSequence.newBuilder()
                    .addElements(measurementRef(MeasurementRef.newBuilder().setUnitId("SI::kilometre"))))
            .build();
    assertThrows(TransportException.class, () -> Protos.value(nested));
  }

  private static org.openmbee.opensysml.proto.Value function(String calcId, long selfId) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setFunction(Function.newBuilder().setCalcId(calcId).setSelfId(selfId))
        .build();
  }

  @Test
  void aFunctionIsTheCalcItNamesReadAgainstAnObjectOrNone() {
    assertEquals(
        Optional.of(new Value.FunctionValue("Demo::Sq", Optional.empty())),
        Protos.value(function("Demo::Sq", 0)));
    assertEquals(
        Optional.of(new Value.FunctionValue("Demo::Scaler::scale", Optional.of(7L))),
        Protos.value(function("Demo::Scaler::scale", 7)));
    // The object is part of the identity: another object's read is another value.
    assertNotEquals(
        Protos.value(function("Demo::Scaler::scale", 7)),
        Protos.value(function("Demo::Scaler::scale", 8)));

    // Naming no calc is malformed at any depth, on the wire and in the record.
    org.openmbee.opensysml.proto.Value noCalc = function("", 0);
    TransportException nothing =
        assertThrows(TransportException.class, () -> Protos.value(noCalc));
    assertTrue(nothing.getMessage().contains("names no calc"), nothing.getMessage());
    org.openmbee.opensysml.proto.Value nested =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(ValueSequence.newBuilder().addElements(function("", 3)))
            .build();
    assertThrows(TransportException.class, () -> Protos.value(nested));
    assertThrows(
        IllegalArgumentException.class, () -> new Value.FunctionValue("", Optional.empty()));
  }

  private static org.openmbee.opensysml.proto.Value metaobject(
      String elementId, String metaclassId) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setMetaobject(
            org.openmbee.opensysml.proto.Metaobject.newBuilder()
                .setElementId(elementId)
                .setMetaclassId(metaclassId))
        .build();
  }

  @Test
  void aMetaobjectIsTheElementItReflectsOnUnderItsOwnMetaclass() {
    Value seatBelt =
        Protos.value(metaobject("Demo::seatBelt", "SysML::Systems::PartUsage")).orElseThrow();
    assertEquals(new Value.MetaobjectValue("Demo::seatBelt", "SysML::Systems::PartUsage"), seatBelt);
    assertEquals(
        "SysML::Systems::PartUsage", ((Value.MetaobjectValue) seatBelt).metaclassId());

    // The element is the identity: the type it was cast to does not distinguish two reads.
    Value asFeature = Protos.value(metaobject("Demo::seatBelt", "KerML::Feature")).orElseThrow();
    assertEquals(seatBelt, asFeature);
    assertEquals(seatBelt.hashCode(), asFeature.hashCode());
    assertTrue(seatBelt.sameValue(asFeature));
    assertNotEquals(
        seatBelt, Protos.value(metaobject("Demo::Vehicle", "SysML::Systems::PartUsage")).orElseThrow());
    assertFalse(seatBelt.sameValue(new Value.StringValue("Demo::seatBelt")));
    org.openmbee.opensysml.proto.Value twice =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSet(
                ValueSet.newBuilder()
                    .addElements(metaobject("Demo::seatBelt", "KerML::Feature"))
                    .addElements(metaobject("Demo::seatBelt", "KerML::Type")))
            .build();
    assertThrows(TransportException.class, () -> Protos.value(twice));

    // Naming no element is malformed at any depth, on the wire and in the record.
    org.openmbee.opensysml.proto.Value noElement = metaobject("", "KerML::Feature");
    TransportException nothing =
        assertThrows(TransportException.class, () -> Protos.value(noElement));
    assertTrue(nothing.getMessage().contains("names no element"), nothing.getMessage());
    org.openmbee.opensysml.proto.Value nested =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(ValueSequence.newBuilder().addElements(metaobject("", "")))
            .build();
    assertThrows(TransportException.class, () -> Protos.value(nested));
    assertThrows(IllegalArgumentException.class, () -> new Value.MetaobjectValue("", ""));
  }

  @Test
  void aQuantityWithoutAMagnitudeIsRefusedRatherThanReadAsZero() {
    org.openmbee.opensysml.proto.Quantity noMagnitude =
        org.openmbee.opensysml.proto.Quantity.newBuilder().setUnit("m").build();

    org.openmbee.opensysml.proto.Value partlyUnmeasured = vectorQuantity(metres(3.0), noMagnitude);
    TransportException component =
        assertThrows(TransportException.class, () -> Protos.value(partlyUnmeasured));
    assertTrue(component.getMessage().contains("no magnitude"), component.getMessage());

    org.openmbee.opensysml.proto.Value alone =
        org.openmbee.opensysml.proto.Value.newBuilder().setQuantity(noMagnitude).build();
    assertThrows(TransportException.class, () -> Protos.value(alone));
  }

  @Test
  void aStructuredValueSurvivesTheWireBytes() throws Exception {
    for (org.openmbee.opensysml.proto.Value value :
        List.of(
            array(List.of(2L, 3L), integer(1), integer(2), integer(3), integer(4), integer(5), integer(6)),
            vector(real(3.0), integer(4)),
            vectorQuantity(metres(3.0), metres(4.0)),
            measurementRef(
                MeasurementRef.newBuilder()
                    .setUnit("km")
                    .setUnitId("SI::kilometre")
                    .setUnitTerm(unitTerm(1000.0, factor("SI::metre", 1.0)))))) {
      org.openmbee.opensysml.proto.Value again =
          org.openmbee.opensysml.proto.Value.parseFrom(value.toByteArray());
      assertEquals(Protos.value(value), Protos.value(again));
    }
  }

  @Test
  void aSequenceElementOfAKindTheClientCannotReadIsRefusedRatherThanDropped() {
    // A newer service sending a value kind this release has no arm for must not silently shorten
    // the sequence it belongs to.
    org.openmbee.opensysml.proto.Value sequence =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(
                ValueSequence.newBuilder()
                    .addElements(org.openmbee.opensysml.proto.Value.newBuilder().setIntValue(1))
                    .addElements(org.openmbee.opensysml.proto.Value.getDefaultInstance())
                    .addElements(org.openmbee.opensysml.proto.Value.newBuilder().setIntValue(3)))
            .build();
    TransportException failed = assertThrows(TransportException.class, () -> Protos.value(sequence));
    assertTrue(failed.getMessage().contains("does not know"), failed.getMessage());
  }

  @Test
  void aFeatureValueOfAKindTheClientCannotReadIsRefusedRatherThanDropped() {
    org.openmbee.opensysml.proto.Instance instance =
        org.openmbee.opensysml.proto.Instance.newBuilder()
            .setId(1)
            .setTypeSymbolId("Demo::Vehicle")
            .putFeatureValues(
                "wheels",
                FeatureValue.newBuilder()
                    .setFeatureName("wheels")
                    .addValues(org.openmbee.opensysml.proto.Value.newBuilder().setInstanceId(2))
                    .addValues(org.openmbee.opensysml.proto.Value.getDefaultInstance())
                    .setMaterialized(true)
                    .build())
            .build();
    assertThrows(TransportException.class, () -> Protos.instance(instance));
  }

  @Test
  void aSingularValueOfAKindTheClientCannotReadIsRefusedRatherThanReadAsNoValue() {
    org.openmbee.opensysml.proto.Instance instance =
        org.openmbee.opensysml.proto.Instance.newBuilder()
            .setId(1)
            .setTypeSymbolId("Demo::Vehicle")
            .putFeatureValues(
                "mass",
                FeatureValue.newBuilder()
                    .setFeatureName("mass")
                    .setValue(org.openmbee.opensysml.proto.Value.getDefaultInstance())
                    .setMaterialized(true)
                    .build())
            .build();
    assertThrows(TransportException.class, () -> Protos.instance(instance));

    SymbolInfo symbol =
        SymbolInfo.newBuilder()
            .setId("Demo::Vehicle")
            .setName("Vehicle")
            .setKind("partDef")
            .addAttributes(
                AttributeInfo.newBuilder()
                    .setName("mass")
                    .setValue(org.openmbee.opensysml.proto.Value.getDefaultInstance()))
            .build();
    assertThrows(TransportException.class, () -> Protos.symbol(symbol));
  }

  @Test
  void anAttributeThatWasSentNoValueHoldsNone() {
    SymbolInfo symbol =
        SymbolInfo.newBuilder()
            .setId("Demo::Vehicle")
            .setName("Vehicle")
            .setKind("partDef")
            .addAttributes(AttributeInfo.newBuilder().setName("mass").setType("Real"))
            .build();
    assertEquals(Optional.empty(), Protos.symbol(symbol).attributes().get(0).value());
  }

  @Test
  void aSequenceOfReadableElementsKeepsItsOrderAndLength() {
    org.openmbee.opensysml.proto.Value sequence =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(
                ValueSequence.newBuilder()
                    .addElements(org.openmbee.opensysml.proto.Value.newBuilder().setIntValue(1))
                    .addElements(org.openmbee.opensysml.proto.Value.newBuilder().setUnset(true))
                    .addElements(org.openmbee.opensysml.proto.Value.newBuilder().setStringValue("x")))
            .build();
    assertEquals(
        Optional.of(
            new Value.Sequence(
                List.of(new Value.IntegerValue(1), new Value.UnsetValue(), new Value.StringValue("x")))),
        Protos.value(sequence));
  }

  @Test
  void anInstanceReadsItsFeatureValuesWholeAndImmutably() {
    org.openmbee.opensysml.proto.Instance instance =
        org.openmbee.opensysml.proto.Instance.newBuilder()
            .setId(7)
            .setTypeSymbolId("Demo::Vehicle")
            .putFeatureValues(
                "mass",
                FeatureValue.newBuilder()
                    .setFeatureName("mass")
                    .setValue(org.openmbee.opensysml.proto.Value.newBuilder().setRealValue(1200.0))
                    .setMaterialized(true)
                    .build())
            .build();
    Instance read = Protos.instance(instance);
    assertEquals(7, read.id());
    Instance.FeatureValue mass = read.featureValues().get("mass");
    assertEquals(Optional.of(new Value.RealValue(1200.0)), mass.value());
    assertEquals(List.of(), mass.values());
    assertTrue(mass.materialized());
    assertEquals(Optional.empty(), mass.error());
  }

  @Test
  void anUndeterminedResultKeepsItsReasonAndCountAndIsNotUnset() {
    org.openmbee.opensysml.proto.Value open =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setUndetermined(
                org.openmbee.opensysml.proto.Undetermined.newBuilder()
                    .setReason("u has no value in the model")
                    .setCount(
                        org.openmbee.opensysml.proto.MultiplicityInfo.newBuilder()
                            .setLower("1")
                            .setUpper("*")))
            .build();
    Value want = new Value.UndeterminedValue("u has no value in the model", "1", "*");
    assertEquals(Optional.of(want), Protos.value(open));
    assertFalse(want.sameValue(new Value.UnsetValue()));
    assertFalse(want.sameValue(new Value.NullValue()));

    org.openmbee.opensysml.proto.Value uncounted =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setUndetermined(
                org.openmbee.opensysml.proto.Undetermined.newBuilder().setReason("x"))
            .build();
    assertEquals(
        Optional.of(new Value.UndeterminedValue("x", "", "")), Protos.value(uncounted));
  }

  private static org.openmbee.opensysml.proto.MeasurementRef millimetre() {
    return org.openmbee.opensysml.proto.MeasurementRef.newBuilder()
        .setUnit("mm")
        .setUnitId("SI::millimetre")
        .setUnitTerm(
            org.openmbee.opensysml.proto.UnitTerm.newBuilder()
                .setScaleNum(1)
                .setScaleDen(1000)
                .addFactors(
                    org.openmbee.opensysml.proto.UnitFactor.newBuilder()
                        .setUnitId("SI::metre")
                        .setExponent(1)))
        .build();
  }

  private static org.openmbee.opensysml.proto.CoordinateFrame.Builder wireFrame(String name) {
    return org.openmbee.opensysml.proto.CoordinateFrame.newBuilder()
        .setName(name)
        .setFrameId("Frames::" + name)
        .setTypeId("ISQSpaceTime::CartesianSpatial3dCoordinateFrame")
        .addDimensions(3)
        .addAxes(millimetre())
        .addAxes(millimetre())
        .addAxes(millimetre());
  }

  private static org.openmbee.opensysml.proto.Quantity wireLength(double real) {
    return org.openmbee.opensysml.proto.Quantity.newBuilder()
        .setRealMagnitude(real)
        .setUnit("mm")
        .setUnitTerm(millimetre().getUnitTerm())
        .build();
  }

  private static org.openmbee.opensysml.proto.Value wireVector(double x, double y, double z) {
    return org.openmbee.opensysml.proto.Value.newBuilder()
        .setVectorQuantity(
            org.openmbee.opensysml.proto.VectorQuantity.newBuilder()
                .addComponents(wireLength(x))
                .addComponents(wireLength(y))
                .addComponents(wireLength(z)))
        .build();
  }

  @Test
  void aPosedFrameCarriesItsIdentityAxesSequenceAndPose() {
    org.openmbee.opensysml.proto.CoordinateTransformation.Builder posing =
        org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
            .setName("transformation")
            .setSource(wireFrame("datum"))
            .setSequence(
                org.openmbee.opensysml.proto.TranslationRotationSequence.newBuilder()
                    .addSteps(
                        org.openmbee.opensysml.proto.FrameStep.newBuilder()
                            .setTranslation(wireVector(10, 0, 0))
                            .setInstanceId(7))
                    .addSteps(
                        org.openmbee.opensysml.proto.FrameStep.newBuilder()
                            .setRotation(
                                org.openmbee.opensysml.proto.FrameRotation.newBuilder()
                                    .setAxisDirection(wireVector(0, 0, 1))
                                    .setAngle(wireLength(180))
                                    .setIsIntrinsic(true))))
            .setPose(
                org.openmbee.opensysml.proto.FramePose.newBuilder()
                    .addAllOrigin(List.of(10.0, 0.0, 0.0))
                    .addAllBasis(List.of(-1.0, 0.0, 0.0, 0.0, -1.0, 0.0, 0.0, 0.0, 1.0)));
    org.openmbee.opensysml.proto.Value sent =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setCoordinateFrame(wireFrame("lbcf").setInstanceId(4).setTransformation(posing))
            .build();
    Value read = Protos.value(sent).orElseThrow();
    org.openmbee.opensysml.CoordinateFrame frame = ((Value.CoordinateFrameValue) read).frame();
    assertEquals("lbcf", frame.name());
    assertEquals(Optional.of("Frames::lbcf"), frame.frameId());
    assertEquals(Optional.of(4L), frame.instanceId());
    assertEquals(List.of(3L), frame.dimensions());
    assertEquals(3, frame.axes().size());
    assertEquals(Optional.of("SI::millimetre"), frame.axes().get(0).unitId());
    assertEquals(Optional.empty(), frame.scale());

    org.openmbee.opensysml.CoordinateTransformation t = frame.transformation().orElseThrow();
    assertEquals(Optional.of("Frames::datum"), t.source().orElseThrow().frameId());
    assertEquals(Optional.empty(), t.target());
    org.openmbee.opensysml.CoordinateTransformation.Sequence sequence =
        (org.openmbee.opensysml.CoordinateTransformation.Sequence) t.shape().orElseThrow();
    org.openmbee.opensysml.CoordinateTransformation.Translation shift =
        (org.openmbee.opensysml.CoordinateTransformation.Translation) sequence.steps().get(0);
    assertTrue(shift.translation() instanceof Value.VectorQuantityValue);
    assertEquals(Optional.of(7L), shift.instanceId());
    org.openmbee.opensysml.CoordinateTransformation.Rotation turn =
        (org.openmbee.opensysml.CoordinateTransformation.Rotation) sequence.steps().get(1);
    assertTrue(turn.intrinsic());
    assertEquals(Optional.empty(), turn.instanceId());
    assertEquals(List.of(10.0, 0.0, 0.0), t.pose().orElseThrow().origin());
    assertEquals(9, t.pose().orElseThrow().basis().size());

    assertEquals(sent, Protos.proto(read));

    org.openmbee.opensysml.Capabilities all =
        new org.openmbee.opensysml.Capabilities(
            "test", java.util.Set.of(org.openmbee.opensysml.Capabilities.RATIONAL_VALUES));
    List<Value> positional = List.of(read);
    assertThrows(IllegalArgumentException.class, () -> Protos.protos(positional, all));
    java.util.Map<String, Value> named = java.util.Map.of("x", new Value.Sequence(positional));
    assertThrows(IllegalArgumentException.class, () -> Protos.protos(named, all));
    org.openmbee.opensysml.SweepRange range = org.openmbee.opensysml.SweepRange.of("x", read, read);
    assertThrows(IllegalArgumentException.class, () -> Protos.proto(range));
  }

  private static org.openmbee.opensysml.CoordinateFrame readFrame(
      org.openmbee.opensysml.proto.CoordinateFrame.Builder frame) {
    Value read =
        Protos.value(
                org.openmbee.opensysml.proto.Value.newBuilder().setCoordinateFrame(frame).build())
            .orElseThrow();
    return ((Value.CoordinateFrameValue) read).frame();
  }

  private static org.openmbee.opensysml.CoordinateTransformation readTransformation(
      org.openmbee.opensysml.proto.CoordinateTransformation.Builder transformation) {
    Value read =
        Protos.value(
                org.openmbee.opensysml.proto.Value.newBuilder()
                    .setCoordinateTransformation(transformation)
                    .build())
            .orElseThrow();
    return ((Value.CoordinateTransformationValue) read).transformation();
  }

  private static org.openmbee.opensysml.proto.CoordinateTransformation.Builder wirePlacing(
      String name, double x) {
    return org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
        .setName(name)
        .setSource(wireFrame("datum").setInstanceId(3))
        .setPlacement(
            org.openmbee.opensysml.proto.FramePlacement.newBuilder()
                .setOrigin(wireVector(x, 0, 0)));
  }

  @Test
  void framesAndTransformationsCompareAsTheServiceDoes() {
    org.openmbee.opensysml.proto.FramePose.Builder pose =
        org.openmbee.opensysml.proto.FramePose.newBuilder()
            .addAllOrigin(List.of(1.0, 0.0, 0.0))
            .addAllBasis(List.of(1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0));
    org.openmbee.opensysml.CoordinateFrame posed =
        readFrame(
            wireFrame("posed")
                .setInstanceId(7)
                .setTransformation(wirePlacing("placed", 1).setInstanceId(9).setPose(pose)));
    org.openmbee.opensysml.CoordinateFrame cut = readFrame(wireFrame("posed").setInstanceId(7));
    assertEquals(posed, cut);
    assertEquals(cut, posed);
    assertEquals(posed.hashCode(), cut.hashCode());
    assertEquals(new Value.CoordinateFrameValue(posed), new Value.CoordinateFrameValue(cut));
    assertNotEquals(cut, readFrame(wireFrame("posed").setInstanceId(8)));
    assertNotEquals(cut, readFrame(wireFrame("datum").setInstanceId(7)));

    org.openmbee.opensysml.CoordinateFrame composed =
        readFrame(wireFrame("datum / s").clearFrameId());
    org.openmbee.opensysml.CoordinateFrame renamed =
        readFrame(wireFrame("rate").setTypeId("Frames::Rate"));
    assertEquals(composed, renamed);
    assertEquals(composed.hashCode(), renamed.hashCode());
    assertNotEquals(composed, readFrame(wireFrame("datum / s").clearFrameId().addDimensions(1)));
    assertNotEquals(composed, readFrame(wireFrame("datum").setInstanceId(3)));

    org.openmbee.opensysml.CoordinateTransformation own =
        readTransformation(wirePlacing("placed", 1).setInstanceId(9).setPose(pose));
    org.openmbee.opensysml.CoordinateTransformation direct =
        readTransformation(
            wirePlacing("trs", 1).setInstanceId(9).setTarget(wireFrame("posed").setInstanceId(7)));
    assertEquals(own, direct);
    assertEquals(own.hashCode(), direct.hashCode());
    org.openmbee.opensysml.CoordinateTransformation reshaped =
        readTransformation(
            org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
                .setName("placed")
                .setInstanceId(9)
                .setAffine(org.openmbee.opensysml.proto.AffineTransformation3d.newBuilder()));
    assertEquals(own, reshaped);
    assertEquals(own.hashCode(), reshaped.hashCode());
    assertEquals(1, java.util.Set.copyOf(List.of(own, direct, reshaped)).size());
    assertEquals(
        readTransformation(wirePlacing("a", 1)), readTransformation(wirePlacing("b", 1).setPose(pose)));
    assertNotEquals(readTransformation(wirePlacing("a", 1)), readTransformation(wirePlacing("a", 2)));
    assertNotEquals(
        readTransformation(wirePlacing("a", 1).clearPlacement().setInstanceId(4)),
        readTransformation(wirePlacing("a", 1).clearPlacement().setInstanceId(5)));
    assertEquals(
        new org.openmbee.opensysml.CoordinateTransformation.Translation(
            new Value.RealValue(1), Optional.of(7L)),
        new org.openmbee.opensysml.CoordinateTransformation.Translation(
            new Value.RealValue(1), Optional.of(8L)));
  }

  @Test
  void aTransformationCarriesItsEndpointsAndTheShapeItIsStatedIn() {
    org.openmbee.opensysml.proto.Value placement =
                org.openmbee.opensysml.proto.Value.newBuilder()
                    .setCoordinateTransformation(
                        org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
                            .setName("placement")
                            .setSource(wireFrame("datum"))
                            .setTarget(wireFrame("placed"))
                            .setPlacement(
                                org.openmbee.opensysml.proto.FramePlacement.newBuilder()
                                    .setOrigin(wireVector(1, 2, 3))
                                    .addBasisDirections(wireVector(1, 0, 0))))
                    .build();
    Value placed = Protos.value(placement).orElseThrow();
    assertEquals(placement, Protos.proto(placed));
    org.openmbee.opensysml.CoordinateTransformation t =
        ((Value.CoordinateTransformationValue) placed).transformation();
    assertEquals("placed", t.target().orElseThrow().name());
    assertEquals(Optional.empty(), t.pose());
    assertEquals(
        1,
        ((org.openmbee.opensysml.CoordinateTransformation.Placement) t.shape().orElseThrow())
            .basisDirections()
            .size());

    Value affine =
        Protos.value(
                org.openmbee.opensysml.proto.Value.newBuilder()
                    .setCoordinateTransformation(
                        org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
                            .setAffine(
                                org.openmbee.opensysml.proto.AffineTransformation3d.newBuilder()
                                    .addAllRotation(
                                        List.of(1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0))
                                    .addAllTranslation(List.of(1.0, 2.0, 3.0))))
                    .build())
            .orElseThrow();
    assertEquals(
        Optional.of(
            new org.openmbee.opensysml.CoordinateTransformation.Affine(
                List.of(1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0), List.of(1.0, 2.0, 3.0))),
        ((Value.CoordinateTransformationValue) affine).transformation().shape());

    org.openmbee.opensysml.proto.Value noStep =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setCoordinateTransformation(
                org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
                    .setSequence(
                        org.openmbee.opensysml.proto.TranslationRotationSequence.newBuilder()
                            .addSteps(org.openmbee.opensysml.proto.FrameStep.newBuilder())))
            .build();
    assertThrows(TransportException.class, () -> Protos.value(noStep));
  }

  @Test
  void aMeasurementScaleCarriesItsUnitAndMapping() {
    Value read =
        Protos.value(
                org.openmbee.opensysml.proto.Value.newBuilder()
                    .setCoordinateFrame(
                        org.openmbee.opensysml.proto.CoordinateFrame.newBuilder()
                            .setName("celsius")
                            .setScale(
                                org.openmbee.opensysml.proto.MeasurementScale.newBuilder()
                                    .setUnit(millimetre())
                                    .setMapping(
                                        org.openmbee.opensysml.proto.QuantityValueMapping
                                            .newBuilder()
                                            .setMapped(wireLength(0))
                                            .setReference(wireLength(273.15)))))
                    .build())
            .orElseThrow();
    org.openmbee.opensysml.CoordinateFrame.Scale scale =
        ((Value.CoordinateFrameValue) read).frame().scale().orElseThrow();
    assertEquals(Optional.of("SI::millimetre"), scale.unit().unitId());
    assertTrue(scale.mapping().isPresent());
  }

  @Test
  void onlyAnAssertedInfinityArmIsTheUnboundedValue() {
    org.openmbee.opensysml.proto.Value asserted =
        org.openmbee.opensysml.proto.Value.newBuilder().setInfinity(true).build();
    assertEquals(Optional.of(new Value.InfinityValue()), Protos.value(asserted));

    org.openmbee.opensysml.proto.Value denied =
        org.openmbee.opensysml.proto.Value.newBuilder().setInfinity(false).build();
    assertThrows(TransportException.class, () -> Protos.value(denied));

    org.openmbee.opensysml.proto.Value nested =
        org.openmbee.opensysml.proto.Value.newBuilder()
            .setSequence(ValueSequence.newBuilder().addElements(denied))
            .build();
    assertThrows(TransportException.class, () -> Protos.value(nested));
  }

  @Test
  void anUnsupportedNullKeepsWhatTheServiceCouldNotSendAndIsNotTheModelsNull() {
    String reason = "unsupported: coordinate frame datum [mm, mm, mm]";
    org.openmbee.opensysml.proto.Value unsupported =
        org.openmbee.opensysml.proto.Value.newBuilder().setNull(reason).build();
    Value read = Protos.value(unsupported).orElseThrow();
    assertEquals(new Value.NullValue(reason), read);
    assertTrue(((Value.NullValue) read).isUnsupported());
    assertNotEquals(new Value.NullValue(), read);
    assertFalse(read.sameValue(new Value.NullValue()));
    assertFalse(new Value.Sequence(List.of()).sameValue(read));
    assertTrue(read.sameValue(new Value.NullValue(reason)));
    assertEquals(reason, Protos.proto(read).getNull());

    Value plain =
        Protos.value(org.openmbee.opensysml.proto.Value.newBuilder().setNull("").build())
            .orElseThrow();
    assertEquals(new Value.NullValue(), plain);
    assertFalse(((Value.NullValue) plain).isUnsupported());
    assertEquals("", Protos.proto(plain).getNull());
  }

  @Test
  void aSymbolCarriesItsMembersWithTheirProvenance() {
    SymbolInfo info =
        SymbolInfo.newBuilder()
            .setId("Demo::m")
            .setName("m")
            .setKind("partUsage")
            .addMembers(
                org.openmbee.opensysml.proto.MemberInfo.newBuilder()
                    .setId("Demo::Base::p")
                    .setName("p")
                    .setKind("partUsage")
                    .setInherited(true)
                    .setInheritedFrom("Demo::Base"))
            .addMembers(
                org.openmbee.opensysml.proto.MemberInfo.newBuilder()
                    .setId("Parts::Part::ownedPorts")
                    .setName("ownedPorts")
                    .setKind("portUsage")
                    .setInherited(true)
                    .setInheritedFrom("Parts::Part")
                    .setLibrary(true))
            .setWithheldLibraryMembers(3)
            .build();
    Symbol symbol = Protos.symbol(info);
    assertEquals(
        List.of(
            new Symbol.Member(
                "Demo::Base::p", "p", "partUsage", true, Optional.of("Demo::Base"), false),
            new Symbol.Member(
                "Parts::Part::ownedPorts",
                "ownedPorts",
                "portUsage",
                true,
                Optional.of("Parts::Part"),
                true)),
        symbol.members());
    assertEquals(List.of(), symbol.ownMembers());
    assertEquals(2, symbol.inheritedMembers().size());
    assertEquals(3, symbol.withheldLibraryMembers());
    Symbol own =
        Protos.symbol(
            SymbolInfo.newBuilder()
                .setId("Demo::Base")
                .setName("Base")
                .setKind("partDef")
                .addChildIds("Demo::Base::p")
                .addMembers(
                    org.openmbee.opensysml.proto.MemberInfo.newBuilder()
                        .setId("Demo::Base::p")
                        .setName("p")
                        .setKind("partUsage"))
                .build());
    assertEquals(Optional.empty(), own.members().get(0).inheritedFrom());
    assertEquals(own.members(), own.ownMembers());
    assertEquals(List.of(), own.inheritedMembers());
  }

  @Test
  void anInstanceCarriesHowTheTraversalReachedIt() {
    org.openmbee.opensysml.proto.Instance root =
        org.openmbee.opensysml.proto.Instance.newBuilder().setId(1).setTypeSymbolId("D::car").build();
    org.openmbee.opensysml.proto.Instance wheel =
        org.openmbee.opensysml.proto.Instance.newBuilder()
            .setId(3)
            .setTypeSymbolId("D::Wheel")
            .setReachedBy(
                org.openmbee.opensysml.proto.InstanceReach.newBuilder()
                    .setInstanceId(1)
                    .setFeatureName("wheels")
                    .setFeatureSymbolId("D::Car::wheels")
                    .setIndex(2)
                    .setPath("wheels[2]"))
            .build();
    Instance rootInstance = Protos.instance(root);
    Instance wheelInstance = Protos.instance(wheel);
    assertEquals(Optional.empty(), rootInstance.reachedBy());
    assertEquals(Optional.empty(), rootInstance.owner());
    assertEquals("", rootInstance.path());
    assertEquals(
        Optional.of(new Instance.Reach(1, "wheels", "D::Car::wheels", 2, "wheels[2]")),
        wheelInstance.reachedBy());
    assertEquals(Optional.of(new Value.InstanceReference(1)), wheelInstance.owner());
    assertEquals("wheels[2]", wheelInstance.path());
    Instantiation instantiation =
        new Instantiation(rootInstance, List.of(rootInstance, wheelInstance), List.of());
    assertEquals(Optional.of(rootInstance), instantiation.owner(wheelInstance));
    assertEquals(Optional.empty(), instantiation.owner(rootInstance));
  }

  @Test
  void elementPropertiesReadEveryValueArmAndTheReasonForNone() {
    var response =
        org.openmbee.opensysml.proto.GetElementPropertiesResponse.newBuilder()
            .setElement(
                org.openmbee.opensysml.proto.ElementRef.newBuilder()
                    .setId("e1")
                    .setQualifiedName("Demo::Pair")
                    .setMetaclass("PartDefinition"))
            .addProperties(
                org.openmbee.opensysml.proto.ElementProperty.newBuilder()
                    .setName("inheritedFeature")
                    .setDefiningClass("Type")
                    .setMany(true)
                    .setDerived(true)
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setElement(
                                org.openmbee.opensysml.proto.ElementRef.newBuilder()
                                    .setId("e2")
                                    .setQualifiedName("Demo::Unit::p")
                                    .setMetaclass("PortUsage")))
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setStringValue("in"))
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setBoolValue(true))
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setIntValue(7))
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setRealValue(1.5))
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setNumber("123456789012345678901234567890")))
            .addProperties(
                org.openmbee.opensysml.proto.ElementProperty.newBuilder()
                    .setName("connectorEnd")
                    .setUnsupported("PartDefinition declares no property connectorEnd"))
            .addExcludedDocuments(
                org.openmbee.opensysml.proto.ExcludedDocument.newBuilder()
                    .setDocument("c.sysml")
                    .setError("c.sysml: 1 syntax error(s)"))
            .build();
    ElementProperties read = Protos.elementProperties(response);
    assertEquals(
        List.of(new ElementProperties.ExcludedDocument("c.sysml", "c.sysml: 1 syntax error(s)")),
        read.excludedDocuments());
    assertEquals(new ElementRef("e1", "Demo::Pair", "PartDefinition"), read.element());
    assertEquals("Demo::Pair", read.element().toString());
    ElementProperties.Property inherited = read.get("inheritedFeature").orElseThrow();
    assertTrue(inherited.many() && inherited.derived() && inherited.supported());
    assertEquals("Type", inherited.definingClass());
    ElementRef port = new ElementRef("e2", "Demo::Unit::p", "PortUsage");
    assertEquals(
        List.of(
            new ElementProperties.PropertyValue.Element(port),
            new ElementProperties.PropertyValue.Text("in"),
            new ElementProperties.PropertyValue.Bool(true),
            new ElementProperties.PropertyValue.Integer(7),
            new ElementProperties.PropertyValue.Real(1.5),
            new ElementProperties.PropertyValue.Number("123456789012345678901234567890")),
        inherited.values());
    assertEquals(List.of(port), inherited.elements());
    assertEquals(
        Optional.of(new ElementProperties.PropertyValue.Element(port)), inherited.value());
    ElementProperties.Property none = read.get("connectorEnd").orElseThrow();
    assertFalse(none.supported());
    assertEquals(
        Optional.of("PartDefinition declares no property connectorEnd"), none.unsupported());
    assertEquals(Optional.empty(), none.value());
    assertTrue(read.has("connectorEnd"));
    assertFalse(read.has("name"));
    var noValue =
        org.openmbee.opensysml.proto.GetElementPropertiesResponse.newBuilder()
            .addProperties(
                org.openmbee.opensysml.proto.ElementProperty.newBuilder()
                    .setName("x")
                    .addValues(org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()))
            .build();
    assertThrows(IllegalArgumentException.class, () -> Protos.elementProperties(noValue));
  }

  @Test
  void operationResultsAndArgumentsCarryEveryValueArm() {
    var response =
        org.openmbee.opensysml.proto.InvokeElementOperationResponse.newBuilder()
            .setElement(
                org.openmbee.opensysml.proto.ElementRef.newBuilder()
                    .setId("e1")
                    .setQualifiedName("Demo::Pair")
                    .setMetaclass("PartDefinition"))
            .setResult(
                org.openmbee.opensysml.proto.ElementOperationResult.newBuilder()
                    .setName("allSupertypes")
                    .setDefiningClass("Type")
                    .setMany(true)
                    .addValues(
                        org.openmbee.opensysml.proto.ElementPropertyValue.newBuilder()
                            .setElement(
                                org.openmbee.opensysml.proto.ElementRef.newBuilder()
                                    .setId("e2")
                                    .setQualifiedName("Demo::Unit")
                                    .setMetaclass("PartDefinition"))))
            .addExcludedDocuments(
                org.openmbee.opensysml.proto.ExcludedDocument.newBuilder()
                    .setDocument("c.sysml")
                    .setError("c.sysml: 1 syntax error(s)"))
            .build();
    OperationResult result = Protos.operationResult(response);
    assertEquals(new ElementRef("e1", "Demo::Pair", "PartDefinition"), result.element());
    assertEquals("allSupertypes", result.name());
    assertEquals("Type", result.definingClass());
    assertTrue(result.many() && result.supported());
    assertEquals(
        List.of(new ElementRef("e2", "Demo::Unit", "PartDefinition")), result.elements());
    assertEquals(1, result.excludedDocuments().size());

    OperationResult refused =
        Protos.operationResult(
            org.openmbee.opensysml.proto.InvokeElementOperationResponse.newBuilder()
                .setResult(
                    org.openmbee.opensysml.proto.ElementOperationResult.newBuilder()
                        .setName("evaluate")
                        .setUnsupported("not evaluated"))
                .build());
    assertFalse(refused.supported());
    assertTrue(refused.value().isEmpty());

    var arguments =
        Protos.operationArguments(
            List.of(
                OperationResult.Argument.elements("excludedTypes", "Demo::Pair", "e2"),
                OperationResult.Argument.bool("excludeImplied", true),
                OperationResult.Argument.text("visibility", "public"),
                OperationResult.Argument.integer("upper", -1),
                new OperationResult.Argument(
                    "mixed",
                    List.of(
                        new ElementProperties.PropertyValue.Real(1.5),
                        new ElementProperties.PropertyValue.Number("1e400")))));
    assertEquals(
        List.of("excludedTypes", "excludeImplied", "visibility", "upper", "mixed"),
        arguments.stream().map(org.openmbee.opensysml.proto.ElementOperationArgument::getName).toList());
    assertEquals(
        List.of("Demo::Pair", "e2"),
        arguments.get(0).getValuesList().stream().map(value -> value.getElement().getId()).toList());
    assertTrue(arguments.get(1).getValues(0).getBoolValue());
    assertEquals("public", arguments.get(2).getValues(0).getStringValue());
    assertEquals(-1, arguments.get(3).getValues(0).getIntValue());
    assertEquals(1.5, arguments.get(4).getValues(0).getRealValue());
    assertEquals("1e400", arguments.get(4).getValues(1).getNumber());
  }

  @Test
  void instancePathsReadEveryRootAndStep() {
    var response =
        org.openmbee.opensysml.proto.InstancePathsResponse.newBuilder()
            .setTruncated(true)
            .addPaths(
                org.openmbee.opensysml.proto.InstancePath.newBuilder()
                    .setRoot(
                        org.openmbee.opensysml.proto.InstanceRoot.newBuilder()
                            .setInstanceId(1)
                            .setSymbolId("D::car"))
                    .setPath("wheels[2].hub")
                    .addSteps(
                        org.openmbee.opensysml.proto.InstancePathStep.newBuilder()
                            .setFeatureName("wheels")
                            .setFeatureSymbolId("D::Car::wheels")
                            .setIndex(2)
                            .setInstanceId(3))
                    .addSteps(
                        org.openmbee.opensysml.proto.InstancePathStep.newBuilder()
                            .setFeatureName("hub")
                            .setFeatureSymbolId("D::Wheel::hub")
                            .setInstanceId(5)))
            .addPaths(
                org.openmbee.opensysml.proto.InstancePath.newBuilder()
                    .setRoot(
                        org.openmbee.opensysml.proto.InstanceRoot.newBuilder().setInstanceId(5)))
            .build();
    InstancePaths paths = Protos.instancePaths(response);
    assertTrue(paths.truncated());
    assertEquals(
        new InstancePaths.Path(
            1,
            Optional.of("D::car"),
            "wheels[2].hub",
            List.of(
                new InstancePaths.Step("wheels", "D::Car::wheels", 2, 3),
                new InstancePaths.Step("hub", "D::Wheel::hub", 0, 5))),
        paths.paths().get(0));
    assertEquals(
        new InstancePaths.Path(5, Optional.empty(), "", List.of()), paths.paths().get(1));
  }

  @Test
  void theStatusTheServiceStatesDecidesWhetherAConversionIsExperimental() {
    var stable = org.openmbee.opensysml.proto.StabilityStatus.STABILITY_STATUS_STABLE;
    var experimental = org.openmbee.opensysml.proto.StabilityStatus.STABILITY_STATUS_EXPERIMENTAL;
    var unstated = org.openmbee.opensysml.proto.StabilityStatus.STABILITY_STATUS_UNSPECIFIED;
    var unknown = org.openmbee.opensysml.proto.StabilityStatus.UNRECOGNIZED;
    assertFalse(Protos.experimental(stable, false));
    assertFalse(Protos.experimental(stable, true));
    assertTrue(Protos.experimental(experimental, true));
    assertTrue(Protos.experimental(experimental, false));
    assertTrue(Protos.experimental(unstated, true));
    assertFalse(Protos.experimental(unstated, false));
    assertTrue(Protos.experimental(unknown, true));

    var read =
        Protos.conversion(
            org.openmbee.opensysml.proto.ConvertResponse.newBuilder()
                .setFromFormat("sysml")
                .setToFormat("ttl")
                .setStability(stable)
                .build());
    assertFalse(read.experimental());
  }

  @Test
  void theStatusTheServiceStatesDecidesWhetherAMigrationIsExperimental() {
    var migrated =
        org.openmbee.opensysml.proto.MigrateResponse.newBuilder()
            .setFromFormat("xmi")
            .setToFormat("sysml")
            .setExperimental(true);
    assertTrue(Protos.migration(migrated.build()).experimental(), "an older service's mark");
    var stable = org.openmbee.opensysml.proto.StabilityStatus.STABILITY_STATUS_STABLE;
    assertFalse(Protos.migration(migrated.setStability(stable).build()).experimental());
    var experimental = org.openmbee.opensysml.proto.StabilityStatus.STABILITY_STATUS_EXPERIMENTAL;
    assertTrue(
        Protos.migration(migrated.setExperimental(false).setStability(experimental).build())
            .experimental());
  }
}
