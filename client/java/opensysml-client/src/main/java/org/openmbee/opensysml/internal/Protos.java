package org.openmbee.opensysml.internal;

import org.openmbee.opensysml.ActionRun;
import org.openmbee.opensysml.Analysis;
import org.openmbee.opensysml.AppliedEdit;
import org.openmbee.opensysml.Calculation;
import org.openmbee.opensysml.Capabilities;
import org.openmbee.opensysml.CaseEvaluation;
import org.openmbee.opensysml.Condition;
import org.openmbee.opensysml.Conversion;
import org.openmbee.opensysml.CoordinateFrame;
import org.openmbee.opensysml.CoordinateTransformation;
import org.openmbee.opensysml.CheckResult;
import org.openmbee.opensysml.Diagnostic;
import org.openmbee.opensysml.LibraryReference;
import org.openmbee.opensysml.DocumentQueryResult;
import org.openmbee.opensysml.DocumentRow;
import org.openmbee.opensysml.DocumentValue;
import org.openmbee.opensysml.Edit;
import org.openmbee.opensysml.ElementProperties;
import org.openmbee.opensysml.ElementRef;
import org.openmbee.opensysml.EditFailure;
import org.openmbee.opensysml.EditResult;
import org.openmbee.opensysml.EditedDocument;
import org.openmbee.opensysml.EngineInfo;
import org.openmbee.opensysml.EnumLiteral;
import org.openmbee.opensysml.Coverage;
import org.openmbee.opensysml.Exploration;
import org.openmbee.opensysml.FailureReason;
import org.openmbee.opensysml.Instance;
import org.openmbee.opensysml.InstancePaths;
import org.openmbee.opensysml.Instantiation;
import org.openmbee.opensysml.Migration;
import org.openmbee.opensysml.QueryOutcome;
import org.openmbee.opensysml.MigrationEntry;
import org.openmbee.opensysml.MigrationReport;
import org.openmbee.opensysml.OperationResult;
import org.openmbee.opensysml.Outcome;
import org.openmbee.opensysml.Quantity;
import org.openmbee.opensysml.Rational;
import org.openmbee.opensysml.Recording;
import org.openmbee.opensysml.Runs;
import org.openmbee.opensysml.SelfCheck;
import org.openmbee.opensysml.Query;
import org.openmbee.opensysml.QueryElement;
import org.openmbee.opensysml.Referrer;
import org.openmbee.opensysml.Satisfaction;
import org.openmbee.opensysml.SourceDocument;
import org.openmbee.opensysml.Standing;
import org.openmbee.opensysml.ToolDryRun;
import org.openmbee.opensysml.StateRun;
import org.openmbee.opensysml.Sweep;
import org.openmbee.opensysml.SweepRange;
import org.openmbee.opensysml.SweepRow;
import org.openmbee.opensysml.Symbol;
import org.openmbee.opensysml.TransportException;
import org.openmbee.opensysml.Validation;
import org.openmbee.opensysml.Value;
import org.openmbee.opensysml.Verdict;
import org.openmbee.opensysml.Verification;
import org.openmbee.opensysml.VerificationVerdict;
import org.openmbee.opensysml.VerdictNote;
import org.openmbee.opensysml.WitnessAssignment;
import org.openmbee.opensysml.proto.AttributeInfo;
import org.openmbee.opensysml.proto.Bound;
import org.openmbee.opensysml.proto.CalcOutput;
import org.openmbee.opensysml.proto.ApplyEditsResponse;
import org.openmbee.opensysml.proto.CompositeConstraint;
import org.openmbee.opensysml.proto.CompositeOperator;
import org.openmbee.opensysml.proto.Constraint;
import org.openmbee.opensysml.proto.ConvertResponse;
import org.openmbee.opensysml.proto.ExecuteActionResponse;
import org.openmbee.opensysml.proto.ExecuteStateResponse;
import org.openmbee.opensysml.proto.ExplorationStatus;
import org.openmbee.opensysml.proto.FeatureValue;
import org.openmbee.opensysml.proto.MigrateResponse;
import org.openmbee.opensysml.proto.MigrationFile;
import org.openmbee.opensysml.proto.MultiplicityInfo;
import org.openmbee.opensysml.proto.PrimitiveConstraint;
import org.openmbee.opensysml.proto.PrimitiveOperator;
import org.openmbee.opensysml.proto.QueryResultElement;
import org.openmbee.opensysml.proto.RunAnalysisResponse;
import org.openmbee.opensysml.proto.RunDocumentQueryResponse;
import org.openmbee.opensysml.proto.RecordRunResponse;
import org.openmbee.opensysml.proto.RunRunsResponse;
import org.openmbee.opensysml.CaseStatistic;
import org.openmbee.opensysml.CaseStatistics;
import org.openmbee.opensysml.ComparedDistribution;
import org.openmbee.opensysml.Comparison;
import org.openmbee.opensysml.ConfigurationComparison;
import org.openmbee.opensysml.DiagramEdit;
import org.openmbee.opensysml.DiagramImportResult;
import org.openmbee.opensysml.ImportResult;
import org.openmbee.opensysml.ImportedFile;
import org.openmbee.opensysml.ImportedValue;
import org.openmbee.opensysml.ObservableComparison;
import org.openmbee.opensysml.StatisticDifference;
import org.openmbee.opensysml.proto.CompareResultsResponse;
import org.openmbee.opensysml.proto.ElementOperationArgument;
import org.openmbee.opensysml.proto.ElementOperationResult;
import org.openmbee.opensysml.proto.ElementProperty;
import org.openmbee.opensysml.proto.ElementPropertyValue;
import org.openmbee.opensysml.proto.GetElementPropertiesResponse;
import org.openmbee.opensysml.proto.InvokeElementOperationResponse;
import org.openmbee.opensysml.proto.ImportDataResponse;
import org.openmbee.opensysml.proto.ImportDiagramResponse;
import org.openmbee.opensysml.proto.InstancePath;
import org.openmbee.opensysml.proto.InstancePathStep;
import org.openmbee.opensysml.proto.InstancePathsResponse;
import org.openmbee.opensysml.proto.InstanceReach;
import org.openmbee.opensysml.proto.MemberInfo;
import java.util.OptionalLong;
import org.openmbee.opensysml.proto.RunSweepResponse;
import org.openmbee.opensysml.proto.SelfCheckResponse;
import org.openmbee.opensysml.proto.Span;
import org.openmbee.opensysml.proto.Specialization;
import org.openmbee.opensysml.proto.SymbolInfo;
import org.openmbee.opensysml.proto.TensorQuantity;
import org.openmbee.opensysml.proto.TypeInfo;
import org.openmbee.opensysml.proto.Undetermined;
import org.openmbee.opensysml.proto.UnitFactor;
import org.openmbee.opensysml.proto.UnitTerm;
import org.openmbee.opensysml.proto.ValidateInstanceResponse;
import org.openmbee.opensysml.proto.ValueSequence;
import org.openmbee.opensysml.proto.ValueSet;
import org.openmbee.opensysml.proto.VerifyConstraintResponse;
import org.openmbee.opensysml.proto.VerifyRequirementResponse;
import org.openmbee.opensysml.proto.VerifySatisfactionResponse;
import java.time.Duration;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.OptionalDouble;

/**
 * Reads the generated messages into the client's own immutable types, so no generated class and no
 * builder reaches a caller, and writes the client's values into the messages a request carries.
 */
public final class Protos {

  private Protos() {}

  /**
   * A value, absent when the message names no kind.
   *
   * @param value the generated value
   * @return the value, or empty when no arm is set
   */
  public static Optional<Value> value(org.openmbee.opensysml.proto.Value value) {
    return switch (value.getKindCase()) {
      case INT_VALUE -> Optional.of(new Value.IntegerValue(value.getIntValue()));
      case BIG_INT_VALUE ->
          Optional.of(new Value.BigIntegerValue(bigInteger(value.getBigIntValue())));
      case RATIONAL_VALUE -> Optional.of(new Value.RationalValue(rational(value.getRationalValue())));
      case REAL_VALUE -> Optional.of(new Value.RealValue(value.getRealValue()));
      case COMPLEX ->
          Optional.of(
              new Value.ComplexValue(value.getComplex().getReal(), value.getComplex().getImaginary()));
      case BOOL_VALUE -> Optional.of(new Value.BooleanValue(value.getBoolValue()));
      case STRING_VALUE -> Optional.of(new Value.StringValue(value.getStringValue()));
      case INSTANCE_ID -> Optional.of(new Value.InstanceReference(value.getInstanceId()));
      case SEQUENCE -> Optional.of(sequence(value));
      case NULL -> Optional.of(new Value.NullValue(value.getNull()));
      case QUANTITY -> Optional.of(new Value.QuantityValue(quantity(value.getQuantity())));
      case ENUM_LITERAL -> Optional.of(new Value.EnumerationValue(literal(value.getEnumLiteral())));
      case UNSET -> Optional.of(new Value.UnsetValue());
      case UNDETERMINED -> Optional.of(undetermined(value.getUndetermined()));
      case INFINITY -> Optional.of(infinity(value));
      case ARRAY -> Optional.of(array(value.getArray()));
      case VECTOR -> Optional.of(vector(value.getVector()));
      case VECTOR_QUANTITY -> Optional.of(vectorQuantity(value.getVectorQuantity()));
      case MEASUREMENT_REF -> Optional.of(measurementRef(value.getMeasurementRef()));
      case FUNCTION -> Optional.of(function(value.getFunction()));
      case SET -> Optional.of(set(value.getSet()));
      case TENSOR_QUANTITY -> Optional.of(tensorQuantity(value.getTensorQuantity()));
      case METAOBJECT -> Optional.of(metaobject(value.getMetaobject()));
      case COORDINATE_FRAME ->
          Optional.of(new Value.CoordinateFrameValue(frame(value.getCoordinateFrame())));
      case COORDINATE_TRANSFORMATION ->
          Optional.of(
              new Value.CoordinateTransformationValue(
                  transformation(value.getCoordinateTransformation())));
      case KIND_NOT_SET -> Optional.empty();
    };
  }

  private static Optional<Long> presentId(long id) {
    return id == 0 ? Optional.empty() : Optional.of(id);
  }

  private static Value required(org.openmbee.opensysml.proto.Value value, String what) {
    return value(value)
        .orElseThrow(
            () ->
                new TransportException(
                    "the service answered a malformed coordinate transformation: " + what, null));
  }

  private static CoordinateFrame frame(org.openmbee.opensysml.proto.CoordinateFrame frame) {
    Optional<CoordinateFrame.Scale> scale = Optional.empty();
    if (frame.hasScale()) {
      org.openmbee.opensysml.proto.MeasurementScale wire = frame.getScale();
      Optional<CoordinateFrame.Mapping> mapping = Optional.empty();
      if (wire.hasMapping()) {
        mapping =
            Optional.of(
                new CoordinateFrame.Mapping(
                    quantity(wire.getMapping().getMapped()),
                    quantity(wire.getMapping().getReference())));
      }
      scale =
          Optional.of(
              new CoordinateFrame.Scale(
                  (Value.MeasurementRefValue) measurementRef(wire.getUnit()), mapping));
    }
    return new CoordinateFrame(
        frame.getName(),
        present(frame.getFrameId()),
        present(frame.getTypeId()),
        presentId(frame.getInstanceId()),
        frame.getDimensionsList(),
        frame.getAxesList().stream()
            .map(axis -> (Value.MeasurementRefValue) measurementRef(axis))
            .toList(),
        frame.hasTransformation()
            ? Optional.of(transformation(frame.getTransformation()))
            : Optional.empty(),
        scale);
  }

  private static CoordinateTransformation transformation(
      org.openmbee.opensysml.proto.CoordinateTransformation t) {
    Optional<CoordinateTransformation.Shape> shape =
        switch (t.getShapeCase()) {
          case PLACEMENT ->
              Optional.of(
                  new CoordinateTransformation.Placement(
                      required(t.getPlacement().getOrigin(), "a placement states no origin"),
                      t.getPlacement().getBasisDirectionsList().stream()
                          .map(d -> required(d, "a basis direction holds no value"))
                          .toList()));
          case SEQUENCE ->
              Optional.of(
                  new CoordinateTransformation.Sequence(
                      t.getSequence().getStepsList().stream().map(Protos::frameStep).toList()));
          case AFFINE ->
              Optional.of(
                  new CoordinateTransformation.Affine(
                      t.getAffine().getRotationList(), t.getAffine().getTranslationList()));
          case SHAPE_NOT_SET -> Optional.empty();
        };
    return new CoordinateTransformation(
        t.getName(),
        present(t.getTransformationId()),
        present(t.getTypeId()),
        presentId(t.getInstanceId()),
        t.hasSource() ? Optional.of(frame(t.getSource())) : Optional.empty(),
        t.hasTarget() ? Optional.of(frame(t.getTarget())) : Optional.empty(),
        shape,
        t.hasPose()
            ? Optional.of(
                new CoordinateTransformation.Pose(
                    t.getPose().getOriginList(), t.getPose().getBasisList()))
            : Optional.empty());
  }

  private static CoordinateTransformation.Step frameStep(
      org.openmbee.opensysml.proto.FrameStep step) {
    Optional<Long> id = presentId(step.getInstanceId());
    return switch (step.getStepCase()) {
      case TRANSLATION ->
          new CoordinateTransformation.Translation(
              required(step.getTranslation(), "a translation holds no value"), id);
      case ROTATION ->
          new CoordinateTransformation.Rotation(
              required(step.getRotation().getAxisDirection(), "a rotation states no axis"),
              quantity(step.getRotation().getAngle()),
              step.getRotation().getIsIntrinsic(),
              id);
      case STEP_NOT_SET ->
          throw new TransportException(
              "the service answered a malformed coordinate transformation: a step is neither a"
                  + " translation nor a rotation",
              null);
    };
  }

  /**
   * The integer beyond {@code long} a {@code big_int_value} spells: canonical decimal digits, an
   * optional {@code -} and no leading zero.
   */
  private static java.math.BigInteger bigInteger(String digits) {
    String magnitude = digits.startsWith("-") ? digits.substring(1) : digits;
    if (magnitude.isEmpty()
        || magnitude.startsWith("0")
        || !magnitude.chars().allMatch(c -> c >= '0' && c <= '9')) {
      throw new TransportException(
          "the service answered a malformed integer: " + digits + " is not decimal digits", null);
    }
    java.math.BigInteger integer = new java.math.BigInteger(digits);
    if (integer.bitLength() < 64) {
      throw new TransportException(
          "the service answered a malformed integer: " + digits + " is within int64, which"
              + " int_value carries",
          null);
    }
    return integer;
  }

  /**
   * The rational a {@code rational_value} spells: canonical decimal terms in lowest terms over a
   * positive denominator, and not a number a {@code double} holds, which {@code real_value}
   * carries.
   */
  private static Rational rational(org.openmbee.opensysml.proto.Rational wire) {
    String spelled = wire.getNumerator() + "/" + wire.getDenominator();
    if (!canonicalDigits(wire.getNumerator(), true)
        || !canonicalDigits(wire.getDenominator(), false)
        || wire.getDenominator().equals("0")) {
      throw new TransportException(
          "the service answered a malformed rational: " + spelled + " is not decimal terms", null);
    }
    java.math.BigInteger numerator = new java.math.BigInteger(wire.getNumerator());
    java.math.BigInteger denominator = new java.math.BigInteger(wire.getDenominator());
    Rational rational = Rational.of(numerator, denominator);
    if (!rational.numerator().equals(numerator) || !rational.denominator().equals(denominator)) {
      throw new TransportException(
          "the service answered a malformed rational: " + spelled + " is not in lowest terms",
          null);
    }
    if (rational.isBinary64()) {
      throw new TransportException(
          "the service answered a malformed rational: " + spelled + " is a double, which"
              + " real_value carries",
          null);
    }
    return rational;
  }

  // Decimal digits with no leading zero or '+', a '-' only where signed; zero is "0", not "-0".
  private static boolean canonicalDigits(String digits, boolean signed) {
    if (digits.equals("0")) {
      return true;
    }
    String magnitude = signed && digits.startsWith("-") ? digits.substring(1) : digits;
    return !magnitude.isEmpty()
        && !magnitude.startsWith("0")
        && magnitude.chars().allMatch(c -> c >= '0' && c <= '9');
  }

  private static org.openmbee.opensysml.proto.Rational proto(Rational rational) {
    return org.openmbee.opensysml.proto.Rational.newBuilder()
        .setNumerator(rational.numerator().toString())
        .setDenominator(rational.denominator().toString())
        .build();
  }

  /** Only an asserted arm carries the unbounded value. */
  private static Value infinity(org.openmbee.opensysml.proto.Value value) {
    if (!value.getInfinity()) {
      throw new TransportException(
          "the service answered a malformed value: the infinity arm states no value unless it is"
              + " true",
          null);
    }
    return new Value.InfinityValue();
  }

  private static Value undetermined(org.openmbee.opensysml.proto.Undetermined undetermined) {
    org.openmbee.opensysml.proto.MultiplicityInfo count = undetermined.getCount();
    return new Value.UndeterminedValue(undetermined.getReason(), count.getLower(), count.getUpper());
  }

  private static Value array(org.openmbee.opensysml.proto.Array array) {
    List<Value> elements = new ArrayList<>(array.getElementsCount());
    for (org.openmbee.opensysml.proto.Value element : array.getElementsList()) {
      elements.add(readable(element));
    }
    try {
      return new Value.ArrayValue(array.getDimensionsList(), elements);
    } catch (IllegalArgumentException | ArithmeticException malformed) {
      throw new TransportException(
          "the service answered a malformed array: " + malformed.getMessage(), malformed);
    }
  }

  private static Value vector(org.openmbee.opensysml.proto.Vector vector) {
    List<Value> components = new ArrayList<>(vector.getComponentsCount());
    for (org.openmbee.opensysml.proto.Value component : vector.getComponentsList()) {
      components.add(
          switch (component.getKindCase()) {
            case INT_VALUE -> new Value.IntegerValue(component.getIntValue());
            case BIG_INT_VALUE ->
                new Value.BigIntegerValue(bigInteger(component.getBigIntValue()));
            case RATIONAL_VALUE -> new Value.RationalValue(rational(component.getRationalValue()));
            case REAL_VALUE -> new Value.RealValue(component.getRealValue());
            default ->
                throw new TransportException(
                    "the service answered a malformed vector: component is "
                        + component.getKindCase().name().toLowerCase(Locale.ROOT)
                        + ", not a number",
                    null);
          });
    }
    return new Value.VectorValue(components);
  }

  private static Value vectorQuantity(org.openmbee.opensysml.proto.VectorQuantity vector) {
    if (vector.getComponentsCount() == 0) {
      throw new TransportException(
          "the service answered a malformed vector quantity: it has no components", null);
    }
    List<Quantity> components = new ArrayList<>(vector.getComponentsCount());
    for (org.openmbee.opensysml.proto.Quantity component : vector.getComponentsList()) {
      components.add(quantity(component));
    }
    return new Value.VectorQuantityValue(components);
  }

  private static Value set(org.openmbee.opensysml.proto.ValueSet set) {
    List<Value> elements = new ArrayList<>(set.getElementsCount());
    for (org.openmbee.opensysml.proto.Value element : set.getElementsList()) {
      elements.add(readable(element));
    }
    try {
      return new Value.SetValue(elements);
    } catch (IllegalArgumentException malformed) {
      throw new TransportException(
          "the service answered a malformed set: " + malformed.getMessage(), malformed);
    }
  }

  private static Value tensorQuantity(org.openmbee.opensysml.proto.TensorQuantity tensor) {
    List<Quantity> components = new ArrayList<>(tensor.getComponentsCount());
    for (org.openmbee.opensysml.proto.Quantity component : tensor.getComponentsList()) {
      components.add(quantity(component));
    }
    try {
      return new Value.TensorQuantityValue(tensor.getDimensionsList(), components);
    } catch (IllegalArgumentException | ArithmeticException malformed) {
      throw new TransportException(
          "the service answered a malformed tensor quantity: " + malformed.getMessage(),
          malformed);
    }
  }

  private static Value measurementRef(org.openmbee.opensysml.proto.MeasurementRef ref) {
    if (ref.getUnit().isEmpty() && ref.getUnitId().isEmpty() && !ref.hasUnitTerm()) {
      throw new TransportException(
          "the service answered a malformed measurement reference: it names no unit", null);
    }
    if (!ref.hasUnitTerm()) {
      throw new TransportException(
          "the service answered a malformed measurement reference "
              + (ref.getUnit().isEmpty() ? ref.getUnitId() : ref.getUnit())
              + ": it has no reduction to base units",
          null);
    }
    return new Value.MeasurementRefValue(
        ref.getUnit(), unitTerm(ref.getUnitTerm()), present(ref.getUnitId()));
  }

  private static Value metaobject(org.openmbee.opensysml.proto.Metaobject metaobject) {
    if (metaobject.getElementId().isEmpty()) {
      throw new TransportException(
          "the service answered a malformed metaobject: it names no element", null);
    }
    return new Value.MetaobjectValue(metaobject.getElementId(), metaobject.getMetaclassId());
  }

  private static Value function(org.openmbee.opensysml.proto.Function function) {
    if (function.getCalcId().isEmpty()) {
      throw new TransportException(
          "the service answered a malformed function: it names no calc", null);
    }
    return new Value.FunctionValue(
        function.getCalcId(),
        function.getSelfId() == 0 ? Optional.empty() : Optional.of(function.getSelfId()));
  }

  private static Value sequence(org.openmbee.opensysml.proto.Value value) {
    List<Value> elements = new ArrayList<>();
    for (org.openmbee.opensysml.proto.Value element : value.getSequence().getElementsList()) {
      elements.add(readable(element));
    }
    return new Value.Sequence(elements);
  }

  /**
   * A value the client must read rather than drop: answering nothing for a value that was sent
   * would read as a shorter sequence, or as a feature holding no value at all.
   */
  private static Value readable(org.openmbee.opensysml.proto.Value value) {
    return value(value)
        .orElseThrow(
            () ->
                new TransportException(
                    "the service answered a value of a kind this client does not know", null));
  }

  /**
   * A quantity.
   *
   * @param quantity the generated quantity
   * @return the immutable quantity
   * @throws TransportException when the quantity carries no magnitude, which no number stands in for
   */
  public static Quantity quantity(org.openmbee.opensysml.proto.Quantity quantity) {
    Number magnitude =
        switch (quantity.getMagnitudeCase()) {
          case INT_MAGNITUDE -> Long.valueOf(quantity.getIntMagnitude());
          case BIG_INT_MAGNITUDE -> bigInteger(quantity.getBigIntMagnitude());
          case RATIONAL_MAGNITUDE -> rational(quantity.getRationalMagnitude());
          case REAL_MAGNITUDE -> Double.valueOf(quantity.getRealMagnitude());
          case MAGNITUDE_NOT_SET ->
              throw new TransportException(
                  "the service answered a malformed quantity in ["
                      + quantity.getUnit()
                      + "]: it has no magnitude",
                  null);
        };
    Optional<Quantity.UnitTerm> reduction =
        quantity.hasUnitTerm() ? Optional.of(unitTerm(quantity.getUnitTerm())) : Optional.empty();
    return new Quantity(
        magnitude, present(quantity.getUnit()), reduction, present(quantity.getValueType()));
  }

  private static Quantity.UnitTerm unitTerm(UnitTerm term) {
    List<Quantity.UnitFactor> factors = new ArrayList<>();
    for (UnitFactor factor : term.getFactorsList()) {
      factors.add(new Quantity.UnitFactor(factor.getUnitId(), factor.getExponent()));
    }
    return new Quantity.UnitTerm(term.getScaleNum(), term.getScaleDen(), factors);
  }

  /**
   * An enumeration literal.
   *
   * @param literal the generated literal
   * @return the immutable literal
   */
  public static EnumLiteral literal(org.openmbee.opensysml.proto.EnumLiteral literal) {
    return new EnumLiteral(
        literal.getLiteralId(),
        literal.getEnumerationId(),
        literal.getName(),
        literal.hasValue() ? Optional.of(readable(literal.getValue())) : Optional.empty());
  }

  /**
   * Diagnostics.
   *
   * @param diagnostics the generated diagnostics
   * @return immutable diagnostics, in order
   */
  public static List<Diagnostic> diagnostics(
      List<org.openmbee.opensysml.proto.Diagnostic> diagnostics) {
    List<Diagnostic> read = new ArrayList<>(diagnostics.size());
    for (org.openmbee.opensysml.proto.Diagnostic diagnostic : diagnostics) {
      read.add(
          new Diagnostic(
              Diagnostic.Severity.fromWireName(diagnostic.getSeverity()),
              diagnostic.getMessage(),
              diagnostic.getCode(),
              diagnostic.hasSpan() ? Optional.of(span(diagnostic.getSpan())) : Optional.empty(),
              diagnostic.getFixesList().stream().map(Protos::diagnosticFix).toList()));
    }
    return List.copyOf(read);
  }

  private static Diagnostic.Fix diagnosticFix(org.openmbee.opensysml.proto.DiagnosticFix fix) {
    return new Diagnostic.Fix(
        fix.getTitle(),
        fix.getPreferred(),
        fix.getEditsList().stream()
            .map(edit -> new Diagnostic.Edit(
                edit.hasSpan() ? Optional.of(span(edit.getSpan())) : Optional.empty(),
                edit.getNewText()))
            .toList());
  }

  private static Diagnostic.Span span(Span span) {
    return new Diagnostic.Span(
        span.getFile(),
        span.getStartLine(),
        span.getStartCol(),
        span.getEndLine(),
        span.getEndCol());
  }

  public static org.openmbee.opensysml.proto.DiagnosticFix proto(Diagnostic.Fix fix) {
    var builder = org.openmbee.opensysml.proto.DiagnosticFix.newBuilder()
        .setTitle(fix.title())
        .setPreferred(fix.preferred());
    for (Diagnostic.Edit edit : fix.edits()) {
      var wireEdit = org.openmbee.opensysml.proto.DiagnosticEdit.newBuilder()
          .setNewText(edit.newText());
      edit.span().ifPresent(span -> wireEdit.setSpan(proto(span)));
      builder.addEdits(wireEdit);
    }
    return builder.build();
  }

  public static Span proto(Diagnostic.Span span) {
    return Span.newBuilder()
        .setFile(span.file())
        .setStartLine(span.startLine())
        .setStartCol(span.startColumn())
        .setEndLine(span.endLine())
        .setEndCol(span.endColumn())
        .build();
  }

  /**
   * The symbol a lookup answered, with the documents its derived properties were read without.
   *
   * @param response the generated answer
   * @return the immutable symbol
   */
  public static Symbol symbol(org.openmbee.opensysml.proto.SymbolResponse response) {
    return symbol(response.getSymbol(), excludedDocuments(response.getExcludedDocumentsList()));
  }

  /**
   * A symbol.
   *
   * @param symbol the generated symbol
   * @return the immutable symbol
   */
  public static Symbol symbol(SymbolInfo symbol) {
    return symbol(symbol, List.of());
  }

  private static Symbol symbol(
      SymbolInfo symbol, List<ElementProperties.ExcludedDocument> excluded) {
    List<Symbol.Attribute> attributes = new ArrayList<>(symbol.getAttributesCount());
    for (AttributeInfo attribute : symbol.getAttributesList()) {
      attributes.add(
          new Symbol.Attribute(
              attribute.getName(),
              attribute.getType(),
              attribute.hasValue()
                  ? Optional.of(readable(attribute.getValue()))
                  : Optional.<Value>empty(),
              present(attribute.getUnit())));
    }
    List<Symbol.Specialization> specializations = new ArrayList<>(symbol.getSpecializationsCount());
    for (Specialization specialization : symbol.getSpecializationsList()) {
      specializations.add(
          new Symbol.Specialization(
              specialization.getKind(),
              specialization.getDeclared(),
              present(specialization.getTargetId()),
              present(specialization.getTargetKind()),
              present(specialization.getTargetQualifiedName())));
    }
    List<Symbol.Member> members = new ArrayList<>(symbol.getMembersCount());
    for (MemberInfo member : symbol.getMembersList()) {
      members.add(
          new Symbol.Member(
              member.getId(),
              member.getName(),
              member.getKind(),
              member.getInherited(),
              present(member.getInheritedFrom()),
              member.getLibrary()));
    }
    return new Symbol(
        symbol.getId(),
        symbol.getName(),
        symbol.getKind(),
        symbol.getMetadataMap(),
        symbol.getChildIdsList(),
        attributes,
        symbol.hasTypeInfo() ? Optional.of(typeFacts(symbol.getTypeInfo())) : Optional.empty(),
        symbol.hasMultiplicity()
            ? Optional.of(multiplicity(symbol.getMultiplicity()))
            : Optional.empty(),
        specializations,
        symbol.getWithheldLibraryAttributes(),
        members,
        symbol.getWithheldLibraryMembers(),
        symbol.getAnnotatingMetadataIdsList(),
        writtenFacts(symbol),
        symbol.getPropertiesList().stream().map(Protos::property).toList(),
        symbol.getAllSupertypesList().stream()
            .map(ref -> new Symbol.TypeRef(ref.getId(), present(ref.getKind())))
            .toList(),
        excluded);
  }

  private static Symbol.WrittenFacts writtenFacts(SymbolInfo symbol) {
    return new Symbol.WrittenFacts(
        symbol.getShortName(),
        symbol.getOwnerId(),
        symbol.getMetaclass(),
        symbol.hasIsIndividual() ? Optional.of(symbol.getIsIndividual()) : Optional.empty(),
        symbol.hasIsComposite() ? Optional.of(symbol.getIsComposite()) : Optional.empty(),
        symbol.hasIsReference() ? Optional.of(symbol.getIsReference()) : Optional.empty(),
        symbol.hasIsEnd() ? Optional.of(symbol.getIsEnd()) : Optional.empty(),
        symbol.hasValue()
            ? Optional.of(
                new Symbol.DeclaredValue(
                    symbol.getValue().getIsDefault(),
                    symbol.getValue().getIsInitial(),
                    symbol.getValue().getExpressionId()))
            : Optional.empty(),
        annotations(symbol.getDocumentationList()),
        annotations(symbol.getCommentsList()),
        annotations(symbol.getTextualRepresentationsList()),
        symbol.getAnnotatedElementIdsList(),
        symbol.getAnnotating());
  }

  private static List<Symbol.Annotation> annotations(
      List<org.openmbee.opensysml.proto.AnnotationInfo> annotations) {
    return annotations.stream()
        .map(
            annotation ->
                new Symbol.Annotation(
                    annotation.getId(),
                    annotation.getBody(),
                    annotation.getLocale(),
                    annotation.getLanguage()))
        .toList();
  }

  private static ElementProperties.Property property(ElementProperty property) {
    List<ElementProperties.PropertyValue> values = new ArrayList<>(property.getValuesCount());
    for (ElementPropertyValue value : property.getValuesList()) {
      values.add(propertyValue(value));
    }
    return new ElementProperties.Property(
        property.getName(),
        property.getDefiningClass(),
        property.getMany(),
        property.getDerived(),
        values,
        present(property.getUnsupported()));
  }

  private static List<ElementProperties.ExcludedDocument> excludedDocuments(
      List<org.openmbee.opensysml.proto.ExcludedDocument> documents) {
    return documents.stream()
        .map(
            document ->
                new ElementProperties.ExcludedDocument(document.getDocument(), document.getError()))
        .toList();
  }

  /**
   * An element's metamodel properties.
   *
   * @param response the generated answer
   * @return the immutable read
   */
  public static ElementProperties elementProperties(GetElementPropertiesResponse response) {
    return new ElementProperties(
        elementRef(response.getElement()),
        response.getPropertiesList().stream().map(Protos::property).toList(),
        excludedDocuments(response.getExcludedDocumentsList()));
  }

  /**
   * What a metamodel operation returned.
   *
   * @param response the generated answer
   * @return the immutable result
   */
  public static OperationResult operationResult(InvokeElementOperationResponse response) {
    ElementOperationResult result = response.getResult();
    return new OperationResult(
        elementRef(response.getElement()),
        result.getName(),
        result.getDefiningClass(),
        result.getMany(),
        result.getValuesList().stream().map(Protos::propertyValue).toList(),
        result.getUnsupported(),
        excludedDocuments(response.getExcludedDocumentsList()));
  }

  /**
   * An operation's arguments as the request carries them; an element is named by its id alone.
   *
   * @param arguments the arguments by parameter name
   * @return the generated arguments
   */
  public static List<ElementOperationArgument> operationArguments(
      List<OperationResult.Argument> arguments) {
    List<ElementOperationArgument> out = new ArrayList<>(arguments.size());
    for (OperationResult.Argument argument : arguments) {
      ElementOperationArgument.Builder builder =
          ElementOperationArgument.newBuilder().setName(argument.name());
      for (ElementProperties.PropertyValue value : argument.values()) {
        builder.addValues(argumentValue(value));
      }
      out.add(builder.build());
    }
    return out;
  }

  private static ElementPropertyValue argumentValue(ElementProperties.PropertyValue value) {
    ElementPropertyValue.Builder builder = ElementPropertyValue.newBuilder();
    if (value instanceof ElementProperties.PropertyValue.Element element) {
      return builder
          .setElement(
              org.openmbee.opensysml.proto.ElementRef.newBuilder().setId(element.element().id()))
          .build();
    }
    if (value instanceof ElementProperties.PropertyValue.Text text) {
      return builder.setStringValue(text.value()).build();
    }
    if (value instanceof ElementProperties.PropertyValue.Bool bool) {
      return builder.setBoolValue(bool.value()).build();
    }
    if (value instanceof ElementProperties.PropertyValue.Integer integer) {
      return builder.setIntValue(integer.value()).build();
    }
    if (value instanceof ElementProperties.PropertyValue.Real real) {
      return builder.setRealValue(real.value()).build();
    }
    return builder.setNumber(((ElementProperties.PropertyValue.Number) value).digits()).build();
  }

  private static ElementRef elementRef(org.openmbee.opensysml.proto.ElementRef reference) {
    return new ElementRef(reference.getId(), reference.getQualifiedName(), reference.getMetaclass());
  }

  private static ElementProperties.PropertyValue propertyValue(ElementPropertyValue value) {
    return switch (value.getValueCase()) {
      case ELEMENT -> new ElementProperties.PropertyValue.Element(elementRef(value.getElement()));
      case STRING_VALUE -> new ElementProperties.PropertyValue.Text(value.getStringValue());
      case BOOL_VALUE -> new ElementProperties.PropertyValue.Bool(value.getBoolValue());
      case INT_VALUE -> new ElementProperties.PropertyValue.Integer(value.getIntValue());
      case REAL_VALUE -> new ElementProperties.PropertyValue.Real(value.getRealValue());
      case NUMBER -> new ElementProperties.PropertyValue.Number(value.getNumber());
      case VALUE_NOT_SET ->
          throw new IllegalArgumentException("an ElementPropertyValue with no value");
    };
  }

  /**
   * Every path to one object.
   *
   * @param response the generated answer
   * @return the immutable paths
   */
  public static InstancePaths instancePaths(InstancePathsResponse response) {
    List<InstancePaths.Path> paths = new ArrayList<>(response.getPathsCount());
    for (InstancePath path : response.getPathsList()) {
      List<InstancePaths.Step> steps = new ArrayList<>(path.getStepsCount());
      for (InstancePathStep step : path.getStepsList()) {
        steps.add(
            new InstancePaths.Step(
                step.getFeatureName(),
                step.getFeatureSymbolId(),
                step.getIndex(),
                step.getInstanceId()));
      }
      paths.add(
          new InstancePaths.Path(
              path.getRoot().getInstanceId(),
              present(path.getRoot().getSymbolId()),
              path.getPath(),
              steps));
    }
    return new InstancePaths(paths, response.getTruncated(), response.getGeneration());
  }

  private static Symbol.TypeFacts typeFacts(TypeInfo typeInfo) {
    return new Symbol.TypeFacts(
        present(typeInfo.getDeclared()),
        present(typeInfo.getResolvedId()),
        present(typeInfo.getResolvedKind()),
        present(typeInfo.getPrimitive()),
        present(typeInfo.getPrimitiveSource()),
        typeInfo.getQuantity(),
        present(typeInfo.getUnit()),
        typeInfo.getTypesList().stream()
            .map(ref -> new Symbol.TypeRef(ref.getId(), present(ref.getKind())))
            .toList(),
        present(typeInfo.getResolvedQualifiedName()));
  }

  private static Symbol.Multiplicity multiplicity(MultiplicityInfo multiplicity) {
    return new Symbol.Multiplicity(
        present(multiplicity.getLower()), present(multiplicity.getUpper()));
  }

  /**
   * An instance.
   *
   * @param instance the generated instance
   * @return the immutable instance
   */
  public static Instance instance(org.openmbee.opensysml.proto.Instance instance) {
    Map<String, Instance.FeatureValue> featureValues = new LinkedHashMap<>();
    for (Map.Entry<String, FeatureValue> entry : instance.getFeatureValuesMap().entrySet()) {
      FeatureValue featureValue = entry.getValue();
      List<Value> values = new ArrayList<>(featureValue.getValuesCount());
      for (org.openmbee.opensysml.proto.Value each : featureValue.getValuesList()) {
        values.add(readable(each));
      }
      featureValues.put(
          entry.getKey(),
          new Instance.FeatureValue(
              featureValue.getFeatureName(),
              featureValue.hasValue()
                  ? Optional.of(readable(featureValue.getValue()))
                  : Optional.<Value>empty(),
              values,
              featureValue.getMaterialized(),
              present(featureValue.getError())));
    }
    Optional<Instance.Reach> reachedBy = Optional.empty();
    if (instance.hasReachedBy()) {
      InstanceReach reach = instance.getReachedBy();
      reachedBy =
          Optional.of(
              new Instance.Reach(
                  reach.getInstanceId(),
                  reach.getFeatureName(),
                  reach.getFeatureSymbolId(),
                  reach.getIndex(),
                  reach.getPath()));
    }
    return new Instance(
        instance.getId(), instance.getTypeSymbolId(), featureValues, reachedBy, instance.getGeneration());
  }

  /**
   * An object graph, whether built or fetched.
   *
   * @param root the generated root object
   * @param reachable the generated list of reachable objects
   * @param diagnostics the generated diagnostics
   * @return the immutable instantiation
   */
  public static Instantiation instantiation(
      org.openmbee.opensysml.proto.Instance root,
      List<org.openmbee.opensysml.proto.Instance> reachable,
      List<org.openmbee.opensysml.proto.Diagnostic> diagnostics) {
    return new Instantiation(instance(root), instances(reachable), diagnostics(diagnostics));
  }

  /**
   * A string field, absent when it holds its default.
   *
   * @param field the field value
   * @return the string, or empty when it is empty
   */
  public static Optional<String> present(String field) {
    return field.isEmpty() ? Optional.empty() : Optional.of(field);
  }

  /**
   * A value as a request carries it.
   *
   * @param value the immutable value
   * @return the generated value
   */
  public static org.openmbee.opensysml.proto.Value proto(Value value) {
    org.openmbee.opensysml.proto.Value.Builder builder =
        org.openmbee.opensysml.proto.Value.newBuilder();
    if (value instanceof Value.IntegerValue integral) {
      builder.setIntValue(integral.value());
    } else if (value instanceof Value.BigIntegerValue integral) {
      builder.setBigIntValue(integral.value().toString());
    } else if (value instanceof Value.RationalValue rational) {
      builder.setRationalValue(proto(rational.value()));
    } else if (value instanceof Value.RealValue real) {
      builder.setRealValue(real.value());
    } else if (value instanceof Value.ComplexValue complex) {
      builder.setComplex(
          org.openmbee.opensysml.proto.Complex.newBuilder()
              .setReal(complex.real())
              .setImaginary(complex.imaginary()));
    } else if (value instanceof Value.BooleanValue flag) {
      builder.setBoolValue(flag.value());
    } else if (value instanceof Value.StringValue text) {
      builder.setStringValue(text.value());
    } else if (value instanceof Value.InstanceReference reference) {
      builder.setInstanceId(reference.instanceId());
    } else if (value instanceof Value.Sequence sequence) {
      ValueSequence.Builder elements = ValueSequence.newBuilder();
      sequence.elements().forEach(element -> elements.addElements(proto(element)));
      builder.setSequence(elements);
    } else if (value instanceof Value.NullValue nul) {
      builder.setNull(nul.unsupported());
    } else if (value instanceof Value.UnsetValue) {
      builder.setUnset(true);
    } else if (value instanceof Value.UndeterminedValue undetermined) {
      builder.setUndetermined(
          Undetermined.newBuilder()
              .setReason(undetermined.reason())
              .setCount(
                  MultiplicityInfo.newBuilder()
                      .setLower(undetermined.countLower())
                      .setUpper(undetermined.countUpper())));
    } else if (value instanceof Value.InfinityValue) {
      builder.setInfinity(true);
    } else if (value instanceof Value.QuantityValue quantity) {
      builder.setQuantity(proto(quantity.quantity()));
    } else if (value instanceof Value.EnumerationValue literal) {
      builder.setEnumLiteral(proto(literal.literal()));
    } else if (value instanceof Value.ArrayValue array) {
      org.openmbee.opensysml.proto.Array.Builder elements =
          org.openmbee.opensysml.proto.Array.newBuilder().addAllDimensions(array.dimensions());
      array.elements().forEach(element -> elements.addElements(proto(element)));
      builder.setArray(elements);
    } else if (value instanceof Value.VectorValue vector) {
      org.openmbee.opensysml.proto.Vector.Builder components =
          org.openmbee.opensysml.proto.Vector.newBuilder();
      vector.components().forEach(component -> components.addComponents(proto(component)));
      builder.setVector(components);
    } else if (value instanceof Value.VectorQuantityValue vector) {
      org.openmbee.opensysml.proto.VectorQuantity.Builder components =
          org.openmbee.opensysml.proto.VectorQuantity.newBuilder();
      vector.components().forEach(component -> components.addComponents(proto(component)));
      builder.setVectorQuantity(components);
    } else if (value instanceof Value.MeasurementRefValue ref) {
      org.openmbee.opensysml.proto.MeasurementRef.Builder reference =
          org.openmbee.opensysml.proto.MeasurementRef.newBuilder()
              .setUnit(ref.unit())
              .setUnitTerm(proto(ref.reduction()));
      ref.unitId().ifPresent(reference::setUnitId);
      builder.setMeasurementRef(reference);
    } else if (value instanceof Value.FunctionValue function) {
      builder.setFunction(
          org.openmbee.opensysml.proto.Function.newBuilder()
              .setCalcId(function.calcId())
              .setSelfId(function.selfId().orElse(0L)));
    } else if (value instanceof Value.SetValue set) {
      ValueSet.Builder elements = ValueSet.newBuilder();
      set.elements().forEach(element -> elements.addElements(proto(element)));
      builder.setSet(elements);
    } else if (value instanceof Value.TensorQuantityValue tensor) {
      TensorQuantity.Builder components =
          TensorQuantity.newBuilder().addAllDimensions(tensor.dimensions());
      tensor.components().forEach(component -> components.addComponents(proto(component)));
      builder.setTensorQuantity(components);
    } else if (value instanceof Value.MetaobjectValue metaobject) {
      builder.setMetaobject(
          org.openmbee.opensysml.proto.Metaobject.newBuilder()
              .setElementId(metaobject.elementId())
              .setMetaclassId(metaobject.metaclassId()));
    } else if (value instanceof Value.CoordinateFrameValue frame) {
      builder.setCoordinateFrame(proto(frame.frame()));
    } else if (value instanceof Value.CoordinateTransformationValue transformation) {
      builder.setCoordinateTransformation(proto(transformation.transformation()));
    } else {
      throw new IllegalArgumentException("no wire form for " + value.getClass().getName());
    }
    return builder.build();
  }

  private static org.openmbee.opensysml.proto.MeasurementRef proto(Value.MeasurementRefValue ref) {
    return proto((Value) ref).getMeasurementRef();
  }

  private static org.openmbee.opensysml.proto.CoordinateFrame proto(CoordinateFrame frame) {
    org.openmbee.opensysml.proto.CoordinateFrame.Builder out =
        org.openmbee.opensysml.proto.CoordinateFrame.newBuilder()
            .setName(frame.name())
            .setFrameId(frame.frameId().orElse(""))
            .setTypeId(frame.typeId().orElse(""))
            .setInstanceId(frame.instanceId().orElse(0L))
            .addAllDimensions(frame.dimensions());
    frame.axes().forEach(axis -> out.addAxes(proto(axis)));
    frame.transformation().ifPresent(t -> out.setTransformation(proto(t)));
    frame
        .scale()
        .ifPresent(
            scale -> {
              org.openmbee.opensysml.proto.MeasurementScale.Builder wire =
                  org.openmbee.opensysml.proto.MeasurementScale.newBuilder()
                      .setUnit(proto(scale.unit()));
              scale
                  .mapping()
                  .ifPresent(
                      mapping ->
                          wire.setMapping(
                              org.openmbee.opensysml.proto.QuantityValueMapping.newBuilder()
                                  .setMapped(proto(mapping.mapped()))
                                  .setReference(proto(mapping.reference()))));
              out.setScale(wire);
            });
    return out.build();
  }

  private static org.openmbee.opensysml.proto.CoordinateTransformation proto(
      CoordinateTransformation t) {
    org.openmbee.opensysml.proto.CoordinateTransformation.Builder out =
        org.openmbee.opensysml.proto.CoordinateTransformation.newBuilder()
            .setName(t.name())
            .setTransformationId(t.transformationId().orElse(""))
            .setTypeId(t.typeId().orElse(""))
            .setInstanceId(t.instanceId().orElse(0L));
    t.source().ifPresent(frame -> out.setSource(proto(frame)));
    t.target().ifPresent(frame -> out.setTarget(proto(frame)));
    t.pose()
        .ifPresent(
            pose ->
                out.setPose(
                    org.openmbee.opensysml.proto.FramePose.newBuilder()
                        .addAllOrigin(pose.origin())
                        .addAllBasis(pose.basis())));
    if (t.shape().isEmpty()) {
      return out.build();
    }
    CoordinateTransformation.Shape shape = t.shape().get();
    if (shape instanceof CoordinateTransformation.Placement placement) {
      org.openmbee.opensysml.proto.FramePlacement.Builder wire =
          org.openmbee.opensysml.proto.FramePlacement.newBuilder()
              .setOrigin(proto(placement.origin()));
      placement.basisDirections().forEach(direction -> wire.addBasisDirections(proto(direction)));
      out.setPlacement(wire);
    } else if (shape instanceof CoordinateTransformation.Sequence sequence) {
      org.openmbee.opensysml.proto.TranslationRotationSequence.Builder wire =
          org.openmbee.opensysml.proto.TranslationRotationSequence.newBuilder();
      for (CoordinateTransformation.Step step : sequence.steps()) {
        org.openmbee.opensysml.proto.FrameStep.Builder entry =
            org.openmbee.opensysml.proto.FrameStep.newBuilder()
                .setInstanceId(step.instanceId().orElse(0L));
        if (step instanceof CoordinateTransformation.Translation shift) {
          entry.setTranslation(proto(shift.translation()));
        } else if (step instanceof CoordinateTransformation.Rotation turn) {
          entry.setRotation(
              org.openmbee.opensysml.proto.FrameRotation.newBuilder()
                  .setAxisDirection(proto(turn.axisDirection()))
                  .setAngle(proto(turn.angle()))
                  .setIsIntrinsic(turn.intrinsic()));
        }
        wire.addSteps(entry);
      }
      out.setSequence(wire);
    } else if (shape instanceof CoordinateTransformation.Affine affine) {
      out.setAffine(
          org.openmbee.opensysml.proto.AffineTransformation3d.newBuilder()
              .addAllRotation(affine.rotation())
              .addAllTranslation(affine.translation()));
    }
    return out.build();
  }

  /**
   * Values by name, as a request's map carries them.
   *
   * @param values the immutable values by name
   * @return the generated values by name
   */
  public static Map<String, org.openmbee.opensysml.proto.Value> protos(Map<String, Value> values) {
    Map<String, org.openmbee.opensysml.proto.Value> out = new LinkedHashMap<>();
    values.forEach((name, value) -> out.put(name, proto(value)));
    return out;
  }

  /**
   * Values in order, as a request's list carries them.
   *
   * @param values the immutable values
   * @return the generated values, in order
   */
  public static List<org.openmbee.opensysml.proto.Value> protos(List<Value> values) {
    return values.stream().map(Protos::proto).toList();
  }

  /**
   * Values by name, as a request to a service advertising {@code capabilities} carries them.
   *
   * @param values the immutable values by name
   * @param capabilities what the service reads
   * @return the generated values by name
   */
  public static Map<String, org.openmbee.opensysml.proto.Value> protos(
      Map<String, Value> values, Capabilities capabilities) {
    Map<String, org.openmbee.opensysml.proto.Value> out = new LinkedHashMap<>();
    values.forEach((name, value) -> out.put(name, fitted(proto(value), capabilities)));
    return out;
  }

  /**
   * Values in order, as a request to a service advertising {@code capabilities} carries them.
   *
   * @param values the immutable values
   * @param capabilities what the service reads
   * @return the generated values, in order
   */
  public static List<org.openmbee.opensysml.proto.Value> protos(
      List<Value> values, Capabilities capabilities) {
    return values.stream().map(value -> fitted(proto(value), capabilities)).toList();
  }

  private static org.openmbee.opensysml.proto.Value fitted(
      org.openmbee.opensysml.proto.Value value, Capabilities capabilities) {
    suppliable(value);
    return capabilities.has(Capabilities.RATIONAL_VALUES) ? value : rationalsAsReals(value);
  }

  /** Refuses a value holding, at any depth, a coordinate frame or transformation: answers only. */
  private static org.openmbee.opensysml.proto.Value suppliable(
      org.openmbee.opensysml.proto.Value value) {
    refuseCoordinates(value);
    return value;
  }

  private static void refuseCoordinates(com.google.protobuf.Message message) {
    if (message instanceof org.openmbee.opensysml.proto.Value value) {
      switch (value.getKindCase()) {
        case COORDINATE_FRAME ->
            throw new IllegalArgumentException(
                "a coordinate frame is not a value a caller can supply");
        case COORDINATE_TRANSFORMATION ->
            throw new IllegalArgumentException(
                "a coordinate transformation is not a value a caller can supply");
        default -> {}
      }
    }
    for (Object field : message.getAllFields().values()) {
      for (Object item : field instanceof List<?> items ? items : List.of(field)) {
        if (item instanceof com.google.protobuf.Message nested) {
          refuseCoordinates(nested);
        }
      }
    }
  }

  /**
   * The value with each Rational a {@code double} holds exactly as that {@code double}: the form a
   * service without {@code rational_values} reads.
   *
   * @param value the generated value
   * @return the value, rewritten
   */
  public static org.openmbee.opensysml.proto.Value rationalsAsReals(
      org.openmbee.opensysml.proto.Value value) {
    org.openmbee.opensysml.proto.Value.Builder builder = value.toBuilder();
    switch (value.getKindCase()) {
      case RATIONAL_VALUE -> {
        Rational rational = sent(value.getRationalValue());
        if (rational.isBinary64()) {
          builder.setRealValue(rational.doubleValue());
        }
      }
      case QUANTITY -> builder.setQuantity(quantityRationalAsReal(value.getQuantity()));
      case SEQUENCE -> {
        ValueSequence.Builder sequence = value.getSequence().toBuilder();
        for (int i = 0; i < sequence.getElementsCount(); i++) {
          sequence.setElements(i, rationalsAsReals(sequence.getElements(i)));
        }
        builder.setSequence(sequence);
      }
      case SET -> {
        ValueSet.Builder set = value.getSet().toBuilder();
        for (int i = 0; i < set.getElementsCount(); i++) {
          set.setElements(i, rationalsAsReals(set.getElements(i)));
        }
        builder.setSet(set);
      }
      case ARRAY -> {
        org.openmbee.opensysml.proto.Array.Builder array = value.getArray().toBuilder();
        for (int i = 0; i < array.getElementsCount(); i++) {
          array.setElements(i, rationalsAsReals(array.getElements(i)));
        }
        builder.setArray(array);
      }
      case VECTOR -> {
        org.openmbee.opensysml.proto.Vector.Builder vector = value.getVector().toBuilder();
        for (int i = 0; i < vector.getComponentsCount(); i++) {
          vector.setComponents(i, rationalsAsReals(vector.getComponents(i)));
        }
        builder.setVector(vector);
      }
      case VECTOR_QUANTITY -> {
        org.openmbee.opensysml.proto.VectorQuantity.Builder vector =
            value.getVectorQuantity().toBuilder();
        for (int i = 0; i < vector.getComponentsCount(); i++) {
          vector.setComponents(i, quantityRationalAsReal(vector.getComponents(i)));
        }
        builder.setVectorQuantity(vector);
      }
      case TENSOR_QUANTITY -> {
        TensorQuantity.Builder tensor = value.getTensorQuantity().toBuilder();
        for (int i = 0; i < tensor.getComponentsCount(); i++) {
          tensor.setComponents(i, quantityRationalAsReal(tensor.getComponents(i)));
        }
        builder.setTensorQuantity(tensor);
      }
      case ENUM_LITERAL -> {
        if (value.getEnumLiteral().hasValue()) {
          builder.setEnumLiteral(
              value.getEnumLiteral().toBuilder()
                  .setValue(rationalsAsReals(value.getEnumLiteral().getValue())));
        }
      }
      default -> {}
    }
    return builder.build();
  }

  /**
   * The binding with each Rational a {@code double} holds exactly as that {@code double}, for a
   * service without {@code rational_values}.
   *
   * @param binding the wire binding
   * @return the binding, rewritten
   */
  public static org.openmbee.opensysml.proto.DocumentQueryBinding rationalsAsReals(
      org.openmbee.opensysml.proto.DocumentQueryBinding binding) {
    org.openmbee.opensysml.proto.DocumentQueryBinding.Builder builder = binding.toBuilder();
    for (int i = 0; i < builder.getValuesCount(); i++) {
      org.openmbee.opensysml.proto.DocumentValue value = builder.getValues(i);
      if (value.hasRationalValue() && sent(value.getRationalValue()).isBinary64()) {
        builder.setValues(
            i, value.toBuilder().setRealValue(sent(value.getRationalValue()).doubleValue()));
      } else if (value.hasQuantity()) {
        builder.setValues(
            i, value.toBuilder().setQuantity(quantityRationalAsReal(value.getQuantity())));
      }
    }
    return builder.build();
  }

  private static org.openmbee.opensysml.proto.Quantity quantityRationalAsReal(
      org.openmbee.opensysml.proto.Quantity quantity) {
    if (quantity.hasRationalMagnitude() && sent(quantity.getRationalMagnitude()).isBinary64()) {
      return quantity.toBuilder()
          .setRealMagnitude(sent(quantity.getRationalMagnitude()).doubleValue())
          .build();
    }
    return quantity;
  }

  // The rational a request's own rational_value spells, which this client wrote in lowest terms.
  private static Rational sent(org.openmbee.opensysml.proto.Rational wire) {
    return Rational.of(
        new java.math.BigInteger(wire.getNumerator()),
        new java.math.BigInteger(wire.getDenominator()));
  }

  private static org.openmbee.opensysml.proto.Quantity proto(Quantity quantity) {
    org.openmbee.opensysml.proto.Quantity.Builder builder =
        org.openmbee.opensysml.proto.Quantity.newBuilder();
    if (quantity.magnitude() instanceof Long integral) {
      builder.setIntMagnitude(integral);
    } else if (quantity.magnitude() instanceof java.math.BigInteger integral) {
      builder.setBigIntMagnitude(integral.toString());
    } else if (quantity.magnitude() instanceof Rational rational) {
      builder.setRationalMagnitude(proto(rational));
    } else {
      builder.setRealMagnitude(quantity.magnitude().doubleValue());
    }
    quantity.unit().ifPresent(builder::setUnit);
    quantity.reduction().ifPresent(reduction -> builder.setUnitTerm(proto(reduction)));
    quantity.valueType().ifPresent(builder::setValueType);
    return builder.build();
  }

  private static UnitTerm proto(Quantity.UnitTerm reduction) {
    UnitTerm.Builder term =
        UnitTerm.newBuilder()
            .setScaleNum(reduction.scaleNumerator())
            .setScaleDen(reduction.scaleDenominator());
    for (Quantity.UnitFactor factor : reduction.factors()) {
      term.addFactors(
          UnitFactor.newBuilder().setUnitId(factor.unitId()).setExponent(factor.exponent()));
    }
    return term.build();
  }

  private static org.openmbee.opensysml.proto.EnumLiteral proto(EnumLiteral literal) {
    org.openmbee.opensysml.proto.EnumLiteral.Builder builder =
        org.openmbee.opensysml.proto.EnumLiteral.newBuilder()
            .setLiteralId(literal.literalId())
            .setEnumerationId(literal.enumerationId())
            .setName(literal.name());
    literal.value().ifPresent(value -> builder.setValue(proto(value)));
    return builder.build();
  }

  /**
   * A query as a request carries it.
   *
   * @param query the immutable query
   * @return the generated query
   */
  public static org.openmbee.opensysml.proto.Query proto(Query query) {
    org.openmbee.opensysml.proto.Query.Builder builder =
        org.openmbee.opensysml.proto.Query.newBuilder()
            .addAllScope(query.scope())
            .addAllSelect(query.select())
            .addAllOrderBy(query.orderBy());
    query.where().ifPresent(where -> builder.setWhere(proto(where)));
    return builder.build();
  }

  private static Constraint proto(Condition condition) {
    Constraint.Builder builder = Constraint.newBuilder();
    if (condition instanceof Condition.Comparison comparison) {
      builder.setPrimitive(
          PrimitiveConstraint.newBuilder()
              .setInverse(comparison.inverse())
              .setProperty(comparison.property())
              .setOperator(proto(comparison.operator()))
              .addAllValue(comparison.values()));
    } else if (condition instanceof Condition.Combination combination) {
      CompositeConstraint.Builder composite =
          CompositeConstraint.newBuilder().setOperator(proto(combination.operator()));
      combination.conditions().forEach(each -> composite.addConstraint(proto(each)));
      builder.setComposite(composite);
    }
    return builder.build();
  }

  private static PrimitiveOperator proto(Condition.Comparison.Operator operator) {
    return switch (operator) {
      case EQUAL -> PrimitiveOperator.PRIMITIVE_OPERATOR_EQUAL;
      case GREATER -> PrimitiveOperator.PRIMITIVE_OPERATOR_GREATER;
      case LESS -> PrimitiveOperator.PRIMITIVE_OPERATOR_LESS;
      case GREATER_OR_EQUAL -> PrimitiveOperator.PRIMITIVE_OPERATOR_GREATER_EQUAL;
      case LESS_OR_EQUAL -> PrimitiveOperator.PRIMITIVE_OPERATOR_LESS_EQUAL;
      case IN -> PrimitiveOperator.PRIMITIVE_OPERATOR_IN;
      case INSTANCE_OF -> PrimitiveOperator.PRIMITIVE_OPERATOR_INSTANCE_OF;
    };
  }

  private static CompositeOperator proto(Condition.Combination.Operator operator) {
    return switch (operator) {
      case AND -> CompositeOperator.COMPOSITE_OPERATOR_AND;
      case OR -> CompositeOperator.COMPOSITE_OPERATOR_OR;
    };
  }

  /**
   * The elements a query selected.
   *
   * @param elements the generated elements
   * @return immutable elements, in order
   */
  public static List<QueryElement> queryElements(List<QueryResultElement> elements) {
    return elements.stream()
        .map(
            element ->
                new QueryElement(element.getId(), element.getType(), element.getPropertiesMap()))
        .toList();
  }

  /**
   * A failure reason.
   *
   * @param reason the generated reason
   * @return the matching reason, {@link FailureReason#UNKNOWN} for one this release does not know
   */
  public static FailureReason failureReason(org.openmbee.opensysml.proto.FailureReason reason) {
    return switch (reason) {
      case FAILURE_REASON_UNSPECIFIED -> FailureReason.UNSPECIFIED;
      case FAILURE_REASON_EVALUATION -> FailureReason.EVALUATION;
      case FAILURE_REASON_WRONG_KIND -> FailureReason.WRONG_KIND;
      case FAILURE_REASON_UNDECIDED -> FailureReason.UNDECIDED;
      case FAILURE_REASON_AMBIGUOUS_SUBJECT -> FailureReason.AMBIGUOUS_SUBJECT;
      case UNRECOGNIZED -> FailureReason.UNKNOWN;
    };
  }

  /**
   * The standing of an answer.
   *
   * @param engine the engine field
   * @param strength the strength field
   * @param bounds the bounds
   * @return the immutable standing
   */
  /** The check result a {@code CheckBehaviorResponse} carries. */
  public static CheckResult checkResult(org.openmbee.opensysml.proto.CheckBehaviorResponse r) {
    return new CheckResult(
        r.getVerdict(),
        r.getLinesList(),
        r.hasSearch() ? Optional.of(checkSearch(r.getSearch())) : Optional.empty(),
        r.getViolationsList().stream().map(Protos::checkViolation).toList(),
        r.getDivergencesList().stream().map(Protos::checkDivergence).toList(),
        r.getFinalsList().stream().map(Protos::checkFinal).toList(),
        r.getClaim(),
        r.getFreeInputsList(),
        r.getAssumptionsList(),
        r.hasWitness() ? Optional.of(checkWitness(r.getWitness())) : Optional.empty(),
        r.hasContrast() ? Optional.of(checkWitness(r.getContrast())) : Optional.empty(),
        standing(r.getEngine(), r.getStrength(), r.getBoundsList()),
        r.getReason());
  }

  private static CheckResult.Search checkSearch(org.openmbee.opensysml.proto.CheckSearch s) {
    return new CheckResult.Search(
        s.getStates(),
        s.getMoves(),
        s.getMaxDepth(),
        s.getBoundsHitList(),
        s.getHorizon(),
        s.getHorizonSet(),
        s.getMassBounded(),
        s.getNotesList(),
        s.getScopeList(),
        s.getStatus(),
        s.hasCoverage() ? coverage(s.getCoverage()) : Coverage.NONE);
  }

  /**
   * The states entered and transitions taken across every run or schedule.
   *
   * @param c the generated coverage
   * @return the immutable coverage
   */
  public static Coverage coverage(org.openmbee.opensysml.proto.Coverage c) {
    return new Coverage(coverageEntries(c.getStatesList()), coverageEntries(c.getTransitionsList()));
  }

  private static List<Coverage.Entry> coverageEntries(
      List<org.openmbee.opensysml.proto.CoverageEntry> entries) {
    List<Coverage.Entry> out = new ArrayList<>(entries.size());
    for (org.openmbee.opensysml.proto.CoverageEntry e : entries) {
      out.add(new Coverage.Entry(e.getPath(), e.getDeclaration(), e.getRuns()));
    }
    return out;
  }

  private static CheckResult.Witness checkWitness(org.openmbee.opensysml.proto.CheckWitness w) {
    return new CheckResult.Witness(
        w.getSchedule(),
        w.getDrawsList(),
        w.getChoicesList(),
        w.getInputsList(),
        w.getFileName(),
        w.getFileContent());
  }

  private static CheckResult.Violation checkViolation(
      org.openmbee.opensysml.proto.CheckViolation v) {
    return new CheckResult.Violation(
        v.getKind(),
        v.getProperty(),
        v.getError(),
        v.getDepth(),
        v.getProbability(),
        v.hasWitness() ? Optional.of(checkWitness(v.getWitness())) : Optional.empty(),
        v.getText());
  }

  private static CheckResult.Divergence checkDivergence(
      org.openmbee.opensysml.proto.CheckDivergence d) {
    return new CheckResult.Divergence(
        d.getFeature(),
        d.getValuesList().stream()
            .map(
                v ->
                    new CheckResult.DivergentValue(
                        v.getValue(),
                        v.hasWitness()
                            ? Optional.of(checkWitness(v.getWitness()))
                            : Optional.empty()))
            .toList());
  }

  private static CheckResult.Final checkFinal(org.openmbee.opensysml.proto.CheckFinal f) {
    return new CheckResult.Final(
        f.getOutcome(),
        f.getValuesMap(),
        f.hasWitness() ? Optional.of(checkWitness(f.getWitness())) : Optional.empty());
  }

  public static Standing standing(String engine, String strength, List<Bound> bounds) {
    List<Standing.Bound> out = new ArrayList<>(bounds.size());
    for (Bound bound : bounds) {
      out.add(new Standing.Bound(bound.getName(), bound.getLimit(), bound.getReached()));
    }
    return new Standing(engine, strength, out);
  }

  /**
   * A verdict.
   *
   * @param verdict the generated verdict
   * @return the immutable verdict
   */
  public static Verdict verdict(org.openmbee.opensysml.proto.Verdict verdict) {
    return new Verdict(
        verdict.getKind(),
        present(verdict.getElementId()),
        verdict.getElement(),
        verdict.getHolds(),
        present(verdict.getCondition()),
        verdict.getInstanceId() == 0 ? Optional.empty() : Optional.of(verdict.getInstanceId()),
        present(verdict.getInstanceTypeId()),
        present(verdict.getError()),
        failureReason(verdict.getFailureReason()),
        present(verdict.getRequirementId()),
        present(verdict.getInstancePath()),
        present(verdict.getQuestion()),
        present(verdict.getStatus()),
        witnessAssignments(verdict.getWitnessList()),
        verdictNotes(verdict.getNotesList()),
        standing(verdict.getEngine(), verdict.getStrength(), verdict.getBoundsList()));
  }

  /**
   * Notes of one verdict.
   *
   * @param notes the generated notes
   * @return the immutable notes, in order
   */
  public static List<VerdictNote> verdictNotes(
      List<org.openmbee.opensysml.proto.VerdictNote> notes) {
    List<VerdictNote> out = new ArrayList<>(notes.size());
    for (org.openmbee.opensysml.proto.VerdictNote note : notes) {
      out.add(new VerdictNote(note.getKind(), note.getSubject(), note.getText()));
    }
    return List.copyOf(out);
  }

  /**
   * Witness assignments of one verdict.
   *
   * @param witness the generated assignments
   * @return the immutable assignments
   */
  public static List<WitnessAssignment> witnessAssignments(
      List<org.openmbee.opensysml.proto.WitnessAssignment> witness) {
    List<WitnessAssignment> out = new ArrayList<>(witness.size());
    for (org.openmbee.opensysml.proto.WitnessAssignment assignment : witness) {
      out.add(
          new WitnessAssignment(
              assignment.getFeature(),
              value(assignment.getValue()),
              assignment.getUnit(),
              assignment.getExact()));
    }
    return List.copyOf(out);
  }

  /**
   * Verdicts.
   *
   * @param verdicts the generated verdicts
   * @return immutable verdicts, in order
   */
  public static List<Verdict> verdicts(List<org.openmbee.opensysml.proto.Verdict> verdicts) {
    return verdicts.stream().map(Protos::verdict).toList();
  }

  /**
   * The body verdicts of verification cases.
   *
   * @param verdicts the generated verdicts
   * @return immutable verdicts, in order
   */
  public static List<VerificationVerdict> verificationVerdicts(
      List<org.openmbee.opensysml.proto.VerificationVerdict> verdicts) {
    return verdicts.stream()
        .map(
            verdict ->
                new VerificationVerdict(
                    verdict.getCaseId(),
                    verdict.getKind(),
                    present(verdict.getDetail()),
                    verdict.getSubcase(),
                    present(verdict.getRequirementId()),
                    verdict.getInstanceId() == 0 ? Optional.empty() : Optional.of(verdict.getInstanceId()),
                    present(verdict.getInstanceTypeId())))
        .toList();
  }

  /**
   * Instances.
   *
   * @param instances the generated instances
   * @return immutable instances, in order
   */
  public static List<Instance> instances(List<org.openmbee.opensysml.proto.Instance> instances) {
    return instances.stream().map(Protos::instance).toList();
  }

  /**
   * A constraint's verification.
   *
   * @param response the generated answer
   * @return the immutable verification
   */
  public static Verification verification(VerifyConstraintResponse response) {
    return new Verification(
        verdict(response.getVerdict()),
        List.of(),
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()));
  }

  /**
   * A requirement's verification.
   *
   * @param response the generated answer
   * @return the immutable verification
   */
  public static Verification verification(VerifyRequirementResponse response) {
    return new Verification(
        verdict(response.getVerdict()),
        verificationVerdicts(response.getVerificationVerdictsList()),
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()));
  }

  /**
   * The satisfaction assertions' verdicts.
   *
   * @param response the generated answer
   * @return the immutable satisfaction
   */
  public static Satisfaction satisfaction(VerifySatisfactionResponse response) {
    return new Satisfaction(
        verdicts(response.getVerdictsList()),
        verificationVerdicts(response.getVerificationVerdictsList()),
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()));
  }

  /**
   * An object's validation.
   *
   * @param response the generated answer
   * @return the immutable validation
   */
  public static Validation validation(ValidateInstanceResponse response) {
    return new Validation(
        verdict(response.getSummary()),
        verdicts(response.getVerdictsList()),
        verificationVerdicts(response.getVerificationVerdictsList()),
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()),
        response.getBounded());
  }

  /**
   * Values by name, read from a request's or an answer's map.
   *
   * @param values the generated values by name
   * @return immutable values by name
   */
  public static Map<String, Value> values(Map<String, org.openmbee.opensysml.proto.Value> values) {
    Map<String, Value> out = new LinkedHashMap<>();
    values.forEach((name, value) -> out.put(name, readable(value)));
    return out;
  }

  /**
   * Named outputs, in the order reported.
   *
   * @param outputs the generated outputs
   * @return immutable values by name
   */
  public static Map<String, Value> outputs(List<CalcOutput> outputs) {
    Map<String, Value> out = new LinkedHashMap<>();
    for (CalcOutput output : outputs) {
      out.put(output.getName(), readable(output.getValue()));
    }
    return out;
  }

  /**
   * What a calc computed.
   *
   * @param response the generated answer
   * @return the immutable calculation
   */
  public static Calculation calculation(
      org.openmbee.opensysml.proto.EvaluateCalcResponse response) {
    return new Calculation(
        response.hasResult() ? Optional.of(readable(response.getResult())) : Optional.empty(),
        outputs(response.getOutputsList()),
        diagnostics(response.getDiagnosticsList()),
        standing(response.getEngine(), response.getStrength(), response.getBoundsList()));
  }

  /**
   * What an analysis case's run produced.
   *
   * @param response the generated answer
   * @return the immutable analysis
   */
  public static Analysis analysis(RunAnalysisResponse response) {
    List<CaseEvaluation> evaluations = new ArrayList<>(response.getEvaluationsCount());
    for (org.openmbee.opensysml.proto.CaseEvaluation evaluation : response.getEvaluationsList()) {
      List<Value> arguments = new ArrayList<>(evaluation.getArgumentsCount());
      for (org.openmbee.opensysml.proto.Value argument : evaluation.getArgumentsList()) {
        arguments.add(readable(argument));
      }
      evaluations.add(
          new CaseEvaluation(
              evaluation.getFunctionId(),
              arguments,
              evaluation.hasResult() ? Optional.of(readable(evaluation.getResult())) : Optional.empty(),
              present(evaluation.getError()),
              evaluation.getSelected(),
              evaluation.getTied()));
    }
    return new Analysis(
        outputs(response.getOutputsList()),
        verdicts(response.getVerdictsList()),
        verificationVerdicts(response.getVerificationVerdictsList()),
        evaluations,
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()),
        standing(response.getEngine(), response.getStrength(), response.getBoundsList()),
        response.hasToolDryRun()
            ? Optional.of(toolDryRun(response.getToolDryRun()))
            : Optional.empty());
  }

  /**
   * The tool call a dry run previewed.
   *
   * @param preview the generated preview
   * @return the immutable preview
   */
  public static ToolDryRun toolDryRun(org.openmbee.opensysml.proto.ToolDryRun preview) {
    return new ToolDryRun(
        preview.getAction(),
        preview.getTool(),
        preview.getVersion(),
        preview.getManifest(),
        preview.getExecutable(),
        preview.getProtocol(),
        preview.getArgsList(),
        preview.getEnvList(),
        preview.getCwd(),
        preview.getStdin(),
        preview.getStdinData(),
        preview.hasInputFile()
            ? Optional.of(
                new ToolDryRun.InputFile(
                    preview.getInputFile().getName(),
                    preview.getInputFile().getFormat(),
                    preview.getInputFile().getData()))
            : Optional.empty(),
        preview.getOutputDir(),
        preview.getInputsList().stream()
            .map(
                input ->
                    new ToolDryRun.Input(
                        input.getVariable(), input.getParameter(), input.getValue(), input.getUnit()))
            .toList(),
        preview.getOutputsList().stream()
            .map(output -> new ToolDryRun.Output(output.getVariable(), output.getParameter()))
            .toList(),
        preview.getReplySource(),
        preview.getLinesList());
  }

  /**
   * What an action's run produced.
   *
   * @param response the generated answer
   * @param finalTimeReported whether the service reports a run's final time
   * @return the immutable run
   */
  public static ActionRun actionRun(ExecuteActionResponse response, boolean finalTimeReported) {
    return new ActionRun(
        values(response.getOutputsMap()),
        finalTimeReported ? OptionalDouble.of(response.getFinalTime()) : OptionalDouble.empty(),
        diagnostics(response.getDiagnosticsList()),
        values(response.getPerformerAttributesMap()),
        documentEvents(response.getTraceList()),
        response.getTraceDropped());
  }

  /**
   * What a state machine's run produced.
   *
   * @param response the generated answer
   * @param finalTimeReported whether the service reports a run's final time
   * @return the immutable run
   */
  public static StateRun stateRun(ExecuteStateResponse response, boolean finalTimeReported) {
    return new StateRun(
        response.getStatesVisitedList(),
        values(response.getFinalContextMap()),
        finalTimeReported ? OptionalDouble.of(response.getFinalTime()) : OptionalDouble.empty(),
        documentEvents(response.getTraceList()),
        response.getTraceDropped(),
        diagnostics(response.getDiagnosticsList()));
  }

  /** Decodes the typed records in a state-run trace. */
  public static List<DocumentValue.DocumentEvent> documentEvents(
      List<org.openmbee.opensysml.proto.DocumentEvent> events) {
    return events.stream().map(Protos::documentEvent).toList();
  }

  /**
   * What an exploration reached.
   *
   * @param outcomes the generated outcomes
   * @param status how the search ended
   * @return the immutable exploration
   */
  public static Exploration exploration(
      List<org.openmbee.opensysml.proto.Outcome> outcomes, ExplorationStatus status) {
    List<Outcome> out = new ArrayList<>(outcomes.size());
    for (org.openmbee.opensysml.proto.Outcome outcome : outcomes) {
      out.add(
          new Outcome(
              values(outcome.getOutputsMap()),
              present(outcome.getFinalState()),
              outcome.getStatesVisitedList(),
              present(outcome.getError()),
              outcome.getLinearizations(),
              outcome.getProbability(),
              outcome.hasProbabilityRange()
                  ? Optional.of(
                      new org.openmbee.opensysml.ProbabilityRange(
                          outcome.getProbabilityRange().getMin(),
                          outcome.getProbabilityRange().getMax()))
                  : Optional.empty(),
              outcome.getWitnessList(),
              diagnostics(outcome.getDiagnosticsList())));
    }
    return new Exploration(
        out,
        status.getComplete(),
        status.getRuns(),
        status.getBudgetsHitList(),
        status.getRunsBudget(),
        status.getDepthBudget(),
        status.getFailedLinearizations(),
        status.getProbabilitiesLowerBound(),
        status.hasCoverage() ? coverage(status.getCoverage()) : Coverage.NONE);
  }

  /**
   * The engines a service answers with.
   *
   * @param engines the generated descriptions
   * @return immutable descriptions, in order
   */
  public static List<EngineInfo> engines(List<org.openmbee.opensysml.proto.EngineInfo> engines) {
    return engines.stream()
        .map(
            engine ->
                new EngineInfo(
                    engine.getName(),
                    engine.getAuthority(),
                    engine.getAnswersList(),
                    engine.getBoundsList(),
                    engine.getProcess(),
                    engine.getProcessFound(),
                    engine.getReady(),
                    engine.getUnavailable(),
                    engine.getKind(),
                    engine.getProtocol(),
                    engine.getSource(),
                    engine.getCommand(),
                    engine.getVersion(),
                    engine.getServed()))
        .toList();
  }

  /**
   * A source document as a parse request carries it.
   *
   * @param document the immutable document
   * @return the generated document
   */
  public static org.openmbee.opensysml.proto.SourceDocument proto(SourceDocument document) {
    org.openmbee.opensysml.proto.SourceDocument.Builder builder =
        org.openmbee.opensysml.proto.SourceDocument.newBuilder();
    document.file().ifPresent(file -> builder.setFilePath(file.toString()));
    document.content().ifPresent(builder::setContent);
    document.name().ifPresent(builder::setName);
    document.language().ifPresent(language -> builder.setLanguage(language.wireName()));
    return builder.build();
  }

  /**
   * One edit as an apply-edits request carries it.
   *
   * @param edit the immutable edit
   * @return the generated operation
   */
  public static org.openmbee.opensysml.proto.EditOperation proto(Edit edit) {
    org.openmbee.opensysml.proto.EditOperation.Builder builder =
        org.openmbee.opensysml.proto.EditOperation.newBuilder();
    if (edit instanceof Edit.SetValue setValue) {
      builder.setSetValue(
          org.openmbee.opensysml.proto.SetValueEdit.newBuilder()
              .setTarget(setValue.target())
              .setValue(setValue.value()));
    } else if (edit instanceof Edit.Rename rename) {
      builder.setRename(
          org.openmbee.opensysml.proto.RenameEdit.newBuilder()
              .setTarget(rename.target())
              .setNewName(rename.newName()));
    } else if (edit instanceof Edit.AddMember addMember) {
      org.openmbee.opensysml.proto.AddMemberEdit.Builder add =
          org.openmbee.opensysml.proto.AddMemberEdit.newBuilder()
              .setOwner(addMember.owner())
              .setKind(addMember.kind())
              .setName(addMember.name());
      addMember.type().ifPresent(add::setType);
      addMember.multiplicity().ifPresent(add::setMultiplicity);
      addMember.value().ifPresent(add::setValue);
      add.addAllSpecializes(addMember.specializes());
      add.setIsAbstract(addMember.isAbstract());
      add.addAllRedefines(addMember.redefines());
      add.setIsDefault(addMember.isDefault());
      add.setDirection(addMember.direction());
      add.addAllMetadataPrefixes(addMember.metadataPrefixes());
      addMember.bodyExpression().ifPresent(add::setBodyExpression);
      add.setDoc(addMember.doc());
      builder.setAddMember(add);
    } else if (edit instanceof Edit.AddSatisfy addSatisfy) {
      org.openmbee.opensysml.proto.AddSatisfyEdit.Builder add =
          org.openmbee.opensysml.proto.AddSatisfyEdit.newBuilder()
              .setOwner(addSatisfy.owner())
              .setRequirement(addSatisfy.requirement())
              .setIsAsserted(addSatisfy.asserted())
              .setIsNegated(addSatisfy.negated());
      addSatisfy.satisfyingFeature().ifPresent(add::setSatisfyingFeature);
      builder.setAddSatisfy(add);
    } else if (edit instanceof Edit.AddRequirementConstraint addConstraint) {
      org.openmbee.opensysml.proto.AddRequirementConstraintEdit.Builder add =
          org.openmbee.opensysml.proto.AddRequirementConstraintEdit.newBuilder()
              .setOwner(addConstraint.owner())
              .setKind(addConstraint.kind())
              .setExpression(addConstraint.expression());
      addConstraint.name().ifPresent(add::setName);
      builder.setAddRequirementConstraint(add);
    } else if (edit instanceof Edit.AddTransition addTransition) {
      org.openmbee.opensysml.proto.AddTransitionEdit.Builder add =
          org.openmbee.opensysml.proto.AddTransitionEdit.newBuilder()
              .setOwner(addTransition.owner())
              .setTarget(addTransition.target())
              .setInitial(addTransition.initial());
      addTransition.name().ifPresent(add::setName);
      addTransition.source().ifPresent(add::setSource);
      addTransition.trigger().ifPresent(add::setTrigger);
      addTransition.guard().ifPresent(add::setGuard);
      addTransition.effect().ifPresent(add::setEffect);
      builder.setAddTransition(add);
    } else if (edit instanceof Edit.AddVerify addVerify) {
      builder.setAddVerify(
          org.openmbee.opensysml.proto.AddVerifyEdit.newBuilder()
              .setOwner(addVerify.owner())
              .setRequirement(addVerify.requirement()));
    } else if (edit instanceof Edit.AddMetadata addMetadata) {
      org.openmbee.opensysml.proto.AddMetadataEdit.Builder add =
          org.openmbee.opensysml.proto.AddMetadataEdit.newBuilder()
              .setOwner(addMetadata.owner())
              .setMetadataType(addMetadata.metadataType())
              .setShorthand(addMetadata.shorthand())
              .addAllAbout(addMetadata.about());
      addMetadata.name().ifPresent(add::setName);
      for (Edit.MetadataValue value : addMetadata.values()) {
        add.addValues(
            org.openmbee.opensysml.proto.MetadataFeatureValue.newBuilder()
                .setFeature(value.feature())
                .setValue(value.value()));
      }
      builder.setAddMetadata(add);
    } else if (edit instanceof Edit.AddMetadataPrefix addMetadataPrefix) {
      builder.setAddMetadataPrefix(
          org.openmbee.opensysml.proto.AddMetadataPrefixEdit.newBuilder()
              .setTarget(addMetadataPrefix.target())
              .setMetadataType(addMetadataPrefix.metadataType()));
    } else if (edit instanceof Edit.AddSequence addSequence) {
      builder.setAddSequence(sequenceProto(addSequence));
    } else if (edit instanceof Edit.AddImport addImport) {
      org.openmbee.opensysml.proto.AddImportEdit.Builder add =
          org.openmbee.opensysml.proto.AddImportEdit.newBuilder()
              .setOwner(addImport.owner())
              .setVisibility(addImport.visibility())
              .setTarget(addImport.target())
              .setIsRecursive(addImport.recursive())
              .setIsImportAll(addImport.all())
              .addAllFilters(addImport.filters());
      builder.setAddImport(add);
    } else if (edit instanceof Edit.AddDocumentation addDocumentation) {
      org.openmbee.opensysml.proto.AddDocumentationEdit.Builder add =
          org.openmbee.opensysml.proto.AddDocumentationEdit.newBuilder()
              .setTarget(addDocumentation.target())
              .setBody(addDocumentation.body())
              .setReplace(addDocumentation.replace());
      addDocumentation.name().ifPresent(add::setName);
      addDocumentation.locale().ifPresent(add::setLocale);
      builder.setAddDocumentation(add);
    } else if (edit instanceof Edit.AddComment addComment) {
      org.openmbee.opensysml.proto.AddCommentEdit.Builder add =
          org.openmbee.opensysml.proto.AddCommentEdit.newBuilder()
              .setOwner(addComment.owner())
              .setBody(addComment.body())
              .addAllAbout(addComment.about());
      addComment.name().ifPresent(add::setName);
      addComment.locale().ifPresent(add::setLocale);
      builder.setAddComment(add);
    } else if (edit instanceof Edit.AddNote addNote) {
      builder.setAddNote(
          org.openmbee.opensysml.proto.AddNoteEdit.newBuilder()
              .setTarget(addNote.target())
              .setText(addNote.text()));
    } else if (edit instanceof Edit.AddConnection addConnection) {
      org.openmbee.opensysml.proto.AddConnectionEdit.Builder add =
          org.openmbee.opensysml.proto.AddConnectionEdit.newBuilder()
              .setOwner(addConnection.owner())
              .setKind(addConnection.kind())
              .setFromEnd(addConnection.from())
              .setToEnd(addConnection.to());
      addConnection.name().ifPresent(add::setName);
      addConnection.type().ifPresent(add::setType);
      builder.setAddConnection(add);
    } else if (edit instanceof Edit.Delete delete) {
      builder.setDelete(
          org.openmbee.opensysml.proto.DeleteEdit.newBuilder()
              .setTarget(delete.target())
              .setCascade(delete.cascade()));
    } else if (edit instanceof Edit.Move move) {
      builder.setMove(
          org.openmbee.opensysml.proto.MoveEdit.newBuilder()
              .setTarget(move.target())
              .setOwner(move.owner()));
    }
    return builder.build();
  }

  private static org.openmbee.opensysml.proto.AddSequenceEdit sequenceProto(
      Edit.AddSequence sequence) {
    org.openmbee.opensysml.proto.AddSequenceEdit.Builder add =
        org.openmbee.opensysml.proto.AddSequenceEdit.newBuilder()
            .setOwner(sequence.owner())
            .setKeyword(sequence.keyword());
    sequence.ref().ifPresent(add::setRef);
    sequence.memberKind().ifPresent(add::setMemberKind);
    sequence.memberName().ifPresent(add::setMemberName);
    sequence.type().ifPresent(add::setType);
    sequence.after().ifPresent(add::setAfter);
    sequence.condition().ifPresent(add::setCondition);
    sequence.value().ifPresent(add::setValue);
    sequence.target().ifPresent(add::setTarget);
    sequence.via().ifPresent(add::setVia);
    sequence.until().ifPresent(add::setUntil);
    sequence.body().stream().map(Protos::sequenceProto).forEach(add::addBody);
    sequence.elseBody().stream().map(Protos::sequenceProto).forEach(add::addElseBody);
    sequence.multiplicity().ifPresent(add::setMultiplicity);
    sequence.parameter().ifPresent(add::setParameter);
    return add.build();
  }

  /**
   * Edits as an apply-edits request carries them.
   *
   * @param edits the immutable edits
   * @return the generated operations, in order
   */
  public static List<org.openmbee.opensysml.proto.EditOperation> edits(List<Edit> edits) {
    return edits.stream().map(Protos::proto).toList();
  }

  /**
   * Whether an answer is experimental: the status the service states decides, and the mark alone
   * where the service is too old to state one or states one this client does not know.
   *
   * @param stability the status stated
   * @param marked the older mark
   * @return whether the answer is experimental
   */
  static boolean experimental(
      org.openmbee.opensysml.proto.StabilityStatus stability, boolean marked) {
    return switch (stability) {
      case STABILITY_STATUS_STABLE -> false;
      case STABILITY_STATUS_EXPERIMENTAL -> true;
      default -> marked;
    };
  }

  /**
   * A conversion's answer.
   *
   * @param response the generated answer
   * @return the immutable conversion
   */
  public static Conversion conversion(ConvertResponse response) {
    return new Conversion(
        response.getContent(),
        response.getFromFormat(),
        response.getToFormat(),
        diagnostics(response.getDiagnosticsList()),
        experimental(response.getStability(), response.getExperimental()),
        response.getExperimentalNotice(),
        response.getLibraryReferencesList().stream()
            .map(ref -> new LibraryReference(ref.getId(), ref.getQualifiedName(), ref.getType()))
            .toList());
  }

  /**
   * A migration's answer.
   *
   * @param response the generated answer
   * @return the public migration
   */
  public static Migration migration(MigrateResponse response) {
    Map<String, byte[]> files = new LinkedHashMap<>();
    for (MigrationFile file : response.getFilesList()) {
      files.put(file.getPath(), file.getContent().toByteArray());
    }
    return new Migration(
        response.getContent(),
        response.getFromFormat(),
        response.getToFormat(),
        experimental(response.getStability(), response.getExperimental()),
        response.getExperimentalNotice(),
        migrationReport(response.getReport()),
        response.getResults(),
        files);
  }

  private static MigrationReport migrationReport(
      org.openmbee.opensysml.proto.MigrationReport report) {
    List<MigrationEntry> entries = new ArrayList<>();
    for (org.openmbee.opensysml.proto.MigrationEntry entry : report.getEntriesList()) {
      entries.add(
          new MigrationEntry(
              entry.getId(),
              entry.getKind(),
              entry.getName(),
              entry.getTarget(),
              entry.getVerdict(),
              entry.getNote()));
    }
    return new MigrationReport(
        report.getSource(),
        report.getExporter(),
        report.getSummary(),
        report.getMapped(),
        report.getApproximated(),
        report.getUnmapped(),
        report.getSkipped(),
        entries,
        report.getText());
  }

  /**
   * An edit batch's answer.
   *
   * @param response the generated answer
   * @return the immutable result
   */
  public static EditResult editResult(ApplyEditsResponse response) {
    List<AppliedEdit> applied = new ArrayList<>(response.getAppliedCount());
    for (org.openmbee.opensysml.proto.AppliedEdit edit : response.getAppliedList()) {
      applied.add(
          new AppliedEdit(
              edit.getOperationIndex(),
              edit.getTarget(),
              edit.getOffset(),
              edit.getLength(),
              edit.getOldText(),
              edit.getNewText(),
              edit.getDocument()));
    }
    List<EditedDocument> documents = new ArrayList<>(response.getDocumentsCount());
    for (org.openmbee.opensysml.proto.EditedDocument document : response.getDocumentsList()) {
      documents.add(new EditedDocument(document.getName(), document.getContent()));
    }
    return new EditResult(
        response.getContent(),
        applied,
        documents,
        diagnostics(response.getDiagnosticsList()));
  }

  /**
   * An edit refusal's kind.
   *
   * @param failure the generated kind
   * @return the matching kind, {@link EditFailure#UNRECOGNIZED} for one this release does not know
   */
  public static EditFailure editFailure(org.openmbee.opensysml.proto.EditFailure failure) {
    return switch (failure) {
      case EDIT_FAILURE_UNSPECIFIED -> EditFailure.UNSPECIFIED;
      case EDIT_FAILURE_NO_OPERATIONS -> EditFailure.NO_OPERATIONS;
      case EDIT_FAILURE_UNKNOWN_TARGET -> EditFailure.UNKNOWN_TARGET;
      case EDIT_FAILURE_AMBIGUOUS_TARGET -> EditFailure.AMBIGUOUS_TARGET;
      case EDIT_FAILURE_NOT_VALUED -> EditFailure.NOT_VALUED;
      case EDIT_FAILURE_INVALID_VALUE -> EditFailure.INVALID_VALUE;
      case EDIT_FAILURE_INVALID_NAME -> EditFailure.INVALID_NAME;
      case EDIT_FAILURE_NOT_NAMED -> EditFailure.NOT_NAMED;
      case EDIT_FAILURE_RENAME_REFERENCED -> EditFailure.RENAME_REFERENCED;
      case EDIT_FAILURE_OVERLAPPING_EDITS -> EditFailure.OVERLAPPING_EDITS;
      case EDIT_FAILURE_RESULT_INVALID -> EditFailure.RESULT_INVALID;
      case EDIT_FAILURE_OWNER_UNKNOWN -> EditFailure.OWNER_UNKNOWN;
      case EDIT_FAILURE_OWNER_NOT_NAMESPACE -> EditFailure.OWNER_NOT_NAMESPACE;
      case EDIT_FAILURE_ILLEGAL_KIND -> EditFailure.ILLEGAL_KIND;
      case EDIT_FAILURE_MEMBER_NAME_TAKEN -> EditFailure.MEMBER_NAME_TAKEN;
      case EDIT_FAILURE_DELETE_REFERENCED -> EditFailure.DELETE_REFERENCED;
      case EDIT_FAILURE_OWNER_INSIDE_TARGET -> EditFailure.OWNER_INSIDE_TARGET;
      case EDIT_FAILURE_MOVE_REFERENCED -> EditFailure.MOVE_REFERENCED;
      case EDIT_FAILURE_REFERENCED_ELSEWHERE -> EditFailure.REFERENCED_ELSEWHERE;
      case UNRECOGNIZED -> EditFailure.UNRECOGNIZED;
    };
  }

  /**
   * An edit refusal's wire name: the enum's for a known kind, {@code EDIT_FAILURE_<n>} for a number
   * this build has no name for.
   *
   * @param failure the generated kind
   * @param value its number, as {@code getFailureValue()} reports it — {@link
   *     org.openmbee.opensysml.proto.EditFailure#UNRECOGNIZED} itself carries none
   * @return its name on the wire
   */
  public static String editFailureName(
      org.openmbee.opensysml.proto.EditFailure failure, int value) {
    return failure == org.openmbee.opensysml.proto.EditFailure.UNRECOGNIZED
        ? "EDIT_FAILURE_" + value
        : failure.name();
  }

  /**
   * The referrers of a refused edit.
   *
   * @param referrers the generated referrers
   * @return immutable referrers, in order
   */
  public static List<Referrer> referrers(
      List<org.openmbee.opensysml.proto.Referrer> referrers) {
    return referrers.stream()
        .map(referrer -> new Referrer(referrer.getName(), referrer.getDocument()))
        .toList();
  }

  /**
   * A sweep range as a request carries it.
   *
   * @param range the immutable range
   * @return the generated range
   */
  public static org.openmbee.opensysml.proto.SweepRange proto(SweepRange range) {
    org.openmbee.opensysml.proto.SweepRange.Builder builder =
        org.openmbee.opensysml.proto.SweepRange.newBuilder()
            .setParameter(range.parameter())
            .setStart(suppliable(proto(range.start())))
            .setEnd(suppliable(proto(range.end())));
    range.step().ifPresent(step -> builder.setStep(suppliable(proto(step))));
    return builder.build();
  }

  /**
   * Rows of a sweep or of repeated runs, with their values made readable.
   *
   * @param rows the generated rows
   * @return immutable rows, in order
   */
  public static List<SweepRow> sweepRows(List<org.openmbee.opensysml.proto.SweepRow> rows) {
    List<SweepRow> converted = new ArrayList<>(rows.size());
    for (org.openmbee.opensysml.proto.SweepRow row : rows) {
      List<CaseEvaluation> evaluations = new ArrayList<>(row.getEvaluationsCount());
      for (org.openmbee.opensysml.proto.CaseEvaluation evaluation : row.getEvaluationsList()) {
        List<Value> arguments = new ArrayList<>(evaluation.getArgumentsCount());
        for (org.openmbee.opensysml.proto.Value argument : evaluation.getArgumentsList()) {
          arguments.add(readable(argument));
        }
        evaluations.add(
            new CaseEvaluation(
                evaluation.getFunctionId(),
                arguments,
                evaluation.hasResult()
                    ? Optional.of(readable(evaluation.getResult()))
                    : Optional.empty(),
                present(evaluation.getError()),
                evaluation.getSelected(),
                evaluation.getTied()));
      }
      converted.add(
          new SweepRow(
              outputs(row.getInputsList()),
              outputs(row.getOutputsList()),
              verdicts(row.getVerdictsList()),
              evaluations,
              Duration.of(row.getElapsedMicros(), ChronoUnit.MICROS),
              row.getError(),
              failureReason(row.getFailureReason())));
    }
    return List.copyOf(converted);
  }

  /**
   * What an import set, with the edited model.
   *
   * @param response the generated response
   * @return the import result
   */
  public static ImportResult importResult(ImportDataResponse response) {
    List<ImportedFile> files = new ArrayList<>(response.getFilesCount());
    for (org.openmbee.opensysml.proto.ImportedFile file : response.getFilesList()) {
      List<ImportedValue> assignments = new ArrayList<>(file.getAssignmentsCount());
      for (org.openmbee.opensysml.proto.ImportedValue value : file.getAssignmentsList()) {
        assignments.add(
            new ImportedValue(
                value.getElement(),
                value.getFeature(),
                value.getValue(),
                value.getRedefines(),
                value.getWhere(),
                value.getDescription()));
      }
      files.add(new ImportedFile(file.getName(), file.getValues(), file.getElements(), assignments));
    }
    List<EditedDocument> documents = new ArrayList<>(response.getDocumentsCount());
    for (org.openmbee.opensysml.proto.EditedDocument document : response.getDocumentsList()) {
      documents.add(new EditedDocument(document.getName(), document.getContent()));
    }
    return new ImportResult(
        files,
        documents,
        response.getContent(),
        present(response.getModelHash()),
        diagnostics(response.getDiagnosticsList()),
        response);
  }

  /**
   * What a draw.io import made, with the edited model.
   *
   * @param response the generated response
   * @return the import result
   */
  public static DiagramImportResult diagramImportResult(ImportDiagramResponse response) {
    List<DiagramEdit> edits = new ArrayList<>(response.getEditsCount());
    for (org.openmbee.opensysml.proto.DiagramEdit edit : response.getEditsList()) {
      edits.add(
          new DiagramEdit(
              edit.getKind(),
              edit.getTarget(),
              present(edit.getNewName()),
              edit.getLabel(),
              edit.getCell()));
    }
    List<EditedDocument> documents = new ArrayList<>(response.getDocumentsCount());
    for (org.openmbee.opensysml.proto.EditedDocument document : response.getDocumentsList()) {
      documents.add(new EditedDocument(document.getName(), document.getContent()));
    }
    return new DiagramImportResult(
        response.getView(),
        edits,
        response.getUnmatchedList(),
        response.getUnknownList(),
        response.getDeletedList(),
        response.getNoticesList(),
        documents,
        response.getContent(),
        present(response.getModelHash()),
        response);
  }

  /**
   * A tool's results compared with runs, configuration by configuration.
   *
   * @param response the generated response
   * @return the comparison
   */
  public static Comparison comparison(CompareResultsResponse response) {
    List<ConfigurationComparison> configurations =
        new ArrayList<>(response.getConfigurationsCount());
    for (org.openmbee.opensysml.proto.ConfigurationComparison configuration :
        response.getConfigurationsList()) {
      List<ObservableComparison> observables =
          new ArrayList<>(configuration.getObservablesCount());
      for (org.openmbee.opensysml.proto.ObservableComparison observable :
          configuration.getObservablesList()) {
        observables.add(
            new ObservableComparison(
                observable.getStored(),
                observable.getFeature(),
                observable.getUnit(),
                observable.hasTool()
                    ? Optional.of(distribution(observable.getTool()))
                    : Optional.empty(),
                observable.getPooled(),
                observable.getUnstored(),
                observable.hasRun()
                    ? Optional.of(distribution(observable.getRun()))
                    : Optional.empty(),
                observable.getProduced(),
                observable.getCompared(),
                observable.hasDifference()
                    ? Optional.of(
                        new StatisticDifference(
                            observable.getDifference().getMin(),
                            observable.getDifference().getMean(),
                            observable.getDifference().getP50(),
                            observable.getDifference().getP90(),
                            observable.getDifference().getMax()))
                    : Optional.empty(),
                observable.hasDeclared()
                    ? Optional.of(caseStatistics(observable.getDeclared()))
                    : Optional.empty(),
                observable.getNotesList()));
      }
      configurations.add(
          new ConfigurationComparison(
              configuration.getId(),
              configuration.getName(),
              configuration.getBehavior(),
              configuration.getTarget(),
              configuration.getResultLocation(),
              configuration.getStatus(),
              configuration.getUnresolved(),
              configuration.getStoredRuns(),
              configuration.getStoredSnapshots(),
              configuration.getRuns(),
              configuration.getCompleted(),
              configuration.getDraws(),
              configuration.hasSeed()
                  ? OptionalLong.of(configuration.getSeed())
                  : OptionalLong.empty(),
              configuration.getClockStep(),
              sweepRows(configuration.getRowsList()),
              instances(configuration.getInstancesList()),
              observables,
              configuration.getErrorsList(),
              configuration.getNotesList(),
              configuration.getLinesList()));
    }
    return new Comparison(
        response.getSource(),
        configurations,
        standing(response.getEngine(), response.getStrength(), response.getBoundsList()),
        diagnostics(response.getDiagnosticsList()),
        response);
  }

  private static ComparedDistribution distribution(
      org.openmbee.opensysml.proto.ComparedDistribution distribution) {
    return new ComparedDistribution(
        distribution.getCount(),
        distribution.getMin(),
        distribution.getMean(),
        distribution.getP50(),
        distribution.getP90(),
        distribution.getMax(),
        distribution.getDeviation());
  }

  private static CaseStatistics caseStatistics(
      org.openmbee.opensysml.proto.CaseStatistics declared) {
    List<CaseStatistic> rows = new ArrayList<>(declared.getRowsCount());
    for (org.openmbee.opensysml.proto.CaseStatistic row : declared.getRowsList()) {
      rows.add(
          new CaseStatistic(
              row.getStatistic(), row.getOf(), row.getTool(), row.getRun(), row.getDifference()));
    }
    return new CaseStatistics(declared.getAnalysis(), rows, declared.getNotesList());
  }

  /**
   * What a sweep ran.
   *
   * @param response the generated answer
   * @return the immutable table
   */
  public static Sweep sweep(RunSweepResponse response) {
    List<SweepRow> rows = sweepRows(response.getRowsList());
    return new Sweep(
        rows,
        response.getParametersList(),
        response.getSampled(),
        response.getSeed(),
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()),
        standing(response.getEngine(), response.getStrength(), response.getBoundsList()));
  }

  /**
   * The table a {@code RunRunsResponse} carries.
   *
   * @param response the generated answer
   * @return the immutable table
   */
  public static Runs runs(RunRunsResponse response) {
    List<Runs.Distribution> distributions = new ArrayList<>(response.getDistributionsCount());
    for (org.openmbee.opensysml.proto.RunDistribution d : response.getDistributionsList()) {
      distributions.add(
          new Runs.Distribution(
              d.getName(),
              d.getUnit(),
              d.getCount(),
              d.getNumeric(),
              d.hasMin() ? Optional.of(readable(d.getMin())) : Optional.empty(),
              d.hasMax() ? Optional.of(readable(d.getMax())) : Optional.empty(),
              d.hasMean() ? Optional.of(readable(d.getMean())) : Optional.empty(),
              d.getDeviation(),
              d.getPercentilesList().stream()
                  .map(p -> new Runs.Percentile(p.getPercentile(), readable(p.getValue())))
                  .toList(),
              d.getHistogramList().stream()
                  .map(
                      b ->
                          new Runs.HistogramBin(
                              readable(b.getLow()), readable(b.getHigh()), b.getCount()))
                  .toList(),
              d.getValuesList().stream()
                  .map(v -> new Runs.CountedValue(readable(v.getValue()), v.getCount()))
                  .toList()));
    }
    return new Runs(
        sweepRows(response.getRowsList()),
        response.getObservablesList(),
        distributions,
        outputs(response.getOutputsList()),
        verdicts(response.getVerdictsList()),
        response.getUnconcluded(),
        response.hasSeed() ? Optional.of(response.getSeed()) : Optional.empty(),
        instances(response.getInstancesList()),
        diagnostics(response.getDiagnosticsList()),
        standing(response.getEngine(), response.getStrength(), response.getBoundsList()));
  }

  /**
   * The findings a {@code SelfCheckResponse} carries.
   *
   * @param response the generated answer
   * @return the immutable report
   */
  public static SelfCheck selfCheck(SelfCheckResponse response) {
    Map<String, Long> applications = new LinkedHashMap<>();
    for (org.openmbee.opensysml.proto.SelfCheckApplication a : response.getApplicationsList()) {
      applications.put(a.getConstraint(), a.getCount());
    }
    return new SelfCheck(
        response.getStatus(),
        response.getFindingsList().stream()
            .map(
                f ->
                    new SelfCheck.Finding(
                        f.getStatus(),
                        f.getSubject(),
                        f.getLocation(),
                        f.getConstraint(),
                        f.getElement(),
                        f.getMessage(),
                        f.getLine()))
            .toList(),
        response.getElements(),
        response.getChecks(),
        response.getViolations(),
        response.getUnevaluated(),
        response.getEvaluationErrors(),
        applications,
        response.getSummary(),
        diagnostics(response.getDiagnosticsList()));
  }

  /**
   * The recording a {@code RecordRunResponse} carries.
   *
   * @param response the generated answer
   * @return the immutable recording
   */
  public static Recording recording(RecordRunResponse response) {
    List<EditedDocument> documents = new ArrayList<>(response.getDocumentsCount());
    for (org.openmbee.opensysml.proto.EditedDocument document : response.getDocumentsList()) {
      documents.add(new EditedDocument(document.getName(), document.getContent()));
    }
    return new Recording(
        response.hasRun() ? Optional.of(analysis(response.getRun())) : Optional.empty(),
        response.hasSweep() ? Optional.of(sweep(response.getSweep())) : Optional.empty(),
        response.hasSample() ? Optional.of(runs(response.getSample())) : Optional.empty(),
        response.getPackage(),
        response.getDefinition(),
        response.getRecordsList(),
        response.getSource(),
        response.getContent(),
        documents,
        response.getSkipped(),
        response.getReasonsList(),
        diagnostics(response.getDiagnosticsList()),
        response.getModelHash());
  }

  /**
   * A document-query value.
   *
   * @param value the generated value
   * @return the immutable value; an {@link DocumentValue.ElementRef} for one naming no kind, which
   *     is how an anonymous element's bare {@code element_type} reads
   */
  public static DocumentValue documentValue(org.openmbee.opensysml.proto.DocumentValue value) {
    DocumentValue read =
        switch (value.getKindCase()) {
          case ELEMENT_ID -> new DocumentValue.ElementRef(value.getElementId(), "");
          case STRING_VALUE -> new DocumentValue.StringValue(value.getStringValue());
          case INT_VALUE -> new DocumentValue.IntegerValue(value.getIntValue());
          case BIG_INT_VALUE ->
              new DocumentValue.BigIntegerValue(bigInteger(value.getBigIntValue()));
          case RATIONAL_VALUE -> new DocumentValue.RationalValue(rational(value.getRationalValue()));
          case REAL_VALUE -> new DocumentValue.RealValue(value.getRealValue());
          case BOOL_VALUE -> new DocumentValue.BooleanValue(value.getBoolValue());
          case INFINITY -> new DocumentValue.InfinityValue();
          case QUANTITY -> new DocumentValue.QuantityValue(quantity(value.getQuantity()));
          case VERDICT -> documentVerdict(value.getVerdict());
          case OBJECT -> objectRef(value.getObject());
          case STATE -> documentState(value.getState());
          case EVENT -> documentEvent(value.getEvent());
          case KIND_NOT_SET ->
              new DocumentValue.ElementRef("", "");
        };
    if (read instanceof DocumentValue.ElementRef element && !value.getElementType().isEmpty()) {
      return new DocumentValue.ElementRef(element.id(), value.getElementType());
    }
    return read;
  }

  private static DocumentValue.ObjectRef objectRef(
      org.openmbee.opensysml.proto.DocumentObject object) {
    return new DocumentValue.ObjectRef(
        object.getInstanceId(),
        object.getPath(),
        object.hasElement()
            ? Optional.of(elementRef(object.getElement()))
            : Optional.empty(),
        object.getGeneration());
  }

  /** An element value as the reference it names, including an anonymous one's bare type. */
  private static DocumentValue.ElementRef elementRef(
      org.openmbee.opensysml.proto.DocumentValue value) {
    if (value.getKindCase()
        == org.openmbee.opensysml.proto.DocumentValue.KindCase.ELEMENT_ID) {
      return new DocumentValue.ElementRef(value.getElementId(), value.getElementType());
    }
    return new DocumentValue.ElementRef("", value.getElementType());
  }

  private static DocumentValue.DocumentVerdict documentVerdict(
      org.openmbee.opensysml.proto.DocumentVerdict verdict) {
    return new DocumentValue.DocumentVerdict(
        verdict.hasAssertion()
            ? elementRef(verdict.getAssertion())
            : new DocumentValue.ElementRef("", ""),
        verdict.getKind(),
        verdict.getText(),
        verdict.getPath(),
        verdict.getVerdict(),
        verdict.getCondition(),
        verdict.getReason(),
        verdict.getVerificationList());
  }

  private static DocumentValue.DocumentState documentState(
      org.openmbee.opensysml.proto.DocumentState state) {
    return new DocumentValue.DocumentState(
        objectRef(state.getObject()),
        state.getMachine(),
        state.getName(),
        state.getStatePath(),
        state.hasState() ? Optional.of(elementRef(state.getState())) : Optional.empty(),
        state.getRegion(),
        state.getEnclosingList());
  }

  private static DocumentValue.DocumentEvent documentEvent(
      org.openmbee.opensysml.proto.DocumentEvent event) {
    return new DocumentValue.DocumentEvent(
        event.getKind(),
        documentValue(event.getTime()),
        event.getText(),
        event.hasObject() ? Optional.of(objectRef(event.getObject())) : Optional.empty(),
        event.getMachine(),
        event.getState(),
        event.getFrom(),
        event.getTo(),
        event.hasTarget() ? Optional.of(objectRef(event.getTarget())) : Optional.empty(),
        event.getEvent(),
        event.getPayloadList(),
        event.getAlternativesList(),
        event.getTaken(),
        event.getToken(),
        event.getStep(),
        event.getFeature(),
        event.hasValue() ? Optional.of(readable(event.getValue())) : Optional.empty());
  }

  /**
   * Whether a document-query binding sends an Integer beyond int64, which a service reads only
   * when it advertises {@code big_int_values}.
   *
   * @param binding the wire binding
   * @return whether a value or a quantity magnitude is a {@code big_int_value}
   */
  public static boolean holdsBigInt(org.openmbee.opensysml.proto.DocumentQueryBinding binding) {
    return binding.getValuesList().stream()
        .anyMatch(
            value ->
                value.hasBigIntValue()
                    || (value.hasQuantity() && value.getQuantity().hasBigIntMagnitude()));
  }

  /**
   * Whether a document-query binding sends an exact Rational, which a service reads only when it
   * advertises {@code rational_values}.
   *
   * @param binding the wire binding
   * @return whether a value or a quantity magnitude is a {@code rational_value}
   */
  public static boolean holdsRational(org.openmbee.opensysml.proto.DocumentQueryBinding binding) {
    return binding.getValuesList().stream()
        .anyMatch(
            value ->
                value.hasRationalValue()
                    || (value.hasQuantity() && value.getQuantity().hasRationalMagnitude()));
  }

  /**
   * A document-query value as a request's binding carries it.
   *
   * @param value the immutable value
   * @return the generated value
   */
  public static org.openmbee.opensysml.proto.DocumentValue proto(DocumentValue value) {
    org.openmbee.opensysml.proto.DocumentValue.Builder builder =
        org.openmbee.opensysml.proto.DocumentValue.newBuilder();
    if (value instanceof DocumentValue.ElementRef element) {
      if (!element.id().isEmpty()) {
        builder.setElementId(element.id());
      }
      if (!element.type().isEmpty()) {
        builder.setElementType(element.type());
      }
    } else if (value instanceof DocumentValue.ObjectRef object) {
      org.openmbee.opensysml.proto.DocumentObject.Builder reference =
          org.openmbee.opensysml.proto.DocumentObject.newBuilder()
              .setInstanceId(object.id())
              .setPath(object.path())
              .setGeneration(object.generation());
      object.element().ifPresent(element -> reference.setElement(proto(element)));
      builder.setObject(reference);
    } else if (value instanceof DocumentValue.StringValue text) {
      builder.setStringValue(text.value());
    } else if (value instanceof DocumentValue.IntegerValue integer) {
      builder.setIntValue(integer.value());
    } else if (value instanceof DocumentValue.BigIntegerValue integer) {
      builder.setBigIntValue(integer.value().toString());
    } else if (value instanceof DocumentValue.RationalValue rational) {
      builder.setRationalValue(proto(rational.value()));
    } else if (value instanceof DocumentValue.RealValue real) {
      builder.setRealValue(real.value());
    } else if (value instanceof DocumentValue.BooleanValue flag) {
      builder.setBoolValue(flag.value());
    } else if (value instanceof DocumentValue.InfinityValue) {
      builder.setInfinity(true);
    } else if (value instanceof DocumentValue.QuantityValue quantity) {
      builder.setQuantity(proto(quantity.quantity()));
    } else if (value instanceof DocumentValue.DocumentVerdict verdict) {
      builder.setVerdict(
          org.openmbee.opensysml.proto.DocumentVerdict.newBuilder()
              .setAssertion(proto(verdict.assertion()))
              .setKind(verdict.kind())
              .setText(verdict.text())
              .setPath(verdict.path())
              .setVerdict(verdict.status())
              .setCondition(verdict.condition())
              .setReason(verdict.reason())
              .addAllVerification(verdict.verification()));
    } else if (value instanceof DocumentValue.DocumentState state) {
      org.openmbee.opensysml.proto.DocumentState.Builder row =
          org.openmbee.opensysml.proto.DocumentState.newBuilder()
              .setObject(protoObject(state.object()))
              .setMachine(state.machine())
              .setName(state.name())
              .setStatePath(state.path())
              .setRegion(state.region())
              .addAllEnclosing(state.enclosing());
      state.state().ifPresent(element -> row.setState(proto(element)));
      builder.setState(row);
    } else if (value instanceof DocumentValue.DocumentEvent event) {
      org.openmbee.opensysml.proto.DocumentEvent.Builder record =
          org.openmbee.opensysml.proto.DocumentEvent.newBuilder()
              .setKind(event.kind())
              .setTime(proto(event.time()))
              .setText(event.text())
              .setMachine(event.machine())
              .setState(event.state())
              .setFrom(event.from())
              .setTo(event.to())
              .setEvent(event.event())
              .addAllPayload(event.payload())
              .addAllAlternatives(event.alternatives())
              .setTaken(event.taken());
      event.object().ifPresent(object -> record.setObject(protoObject(object)));
      event.target().ifPresent(target -> record.setTarget(protoObject(target)));
      builder.setEvent(record);
    }
    return builder.build();
  }

  private static org.openmbee.opensysml.proto.DocumentObject protoObject(
      DocumentValue.ObjectRef object) {
    org.openmbee.opensysml.proto.DocumentObject.Builder builder =
        org.openmbee.opensysml.proto.DocumentObject.newBuilder()
            .setInstanceId(object.id())
            .setPath(object.path());
    object.element().ifPresent(element -> builder.setElement(proto(element)));
    return builder.build();
  }

  /**
   * A document query's answer: its columns, and each row's element read the way the query's kind
   * reports it.
   *
   * @param response the generated answer
   * @return the immutable result
   */
  /**
   * The public form of a failed query's outcome.
   *
   * @param outcome the wire message
   * @return the outcome
   */
  public static QueryOutcome queryOutcome(org.openmbee.opensysml.proto.QueryOutcome outcome) {
    List<QueryOutcome.Finding> findings = new ArrayList<>(outcome.getFindingsCount());
    for (org.openmbee.opensysml.proto.QueryFinding finding : outcome.getFindingsList()) {
      findings.add(
          new QueryOutcome.Finding(
              finding.getStep(),
              finding.getElement(),
              finding.getConstraint(),
              finding.getObserved()));
    }
    return new QueryOutcome(
        outcome.getKind(),
        outcome.getStep(),
        queryFailures(outcome.getFailuresList()),
        findings,
        queryFailures(outcome.getPathFailuresList()),
        outcome.getFailuresTotal(),
        outcome.getFindingsTotal(),
        outcome.getPathFailuresTotal());
  }

  private static List<QueryOutcome.Failure> queryFailures(
      List<org.openmbee.opensysml.proto.QueryFailure> failures) {
    List<QueryOutcome.Failure> out = new ArrayList<>(failures.size());
    for (org.openmbee.opensysml.proto.QueryFailure failure : failures) {
      org.openmbee.opensysml.proto.QueryFrontier frontier = failure.getFrontier();
      List<QueryOutcome.Frontier.Member> members = new ArrayList<>(frontier.getMembersCount());
      for (org.openmbee.opensysml.proto.QueryFrontierMember member : frontier.getMembersList()) {
        members.add(new QueryOutcome.Frontier.Member(member.getName(), member.getMetaclass()));
      }
      List<QueryOutcome.Frontier.Feature> features = new ArrayList<>(frontier.getFeaturesCount());
      for (org.openmbee.opensysml.proto.QueryFrontierFeature feature : frontier.getFeaturesList()) {
        features.add(new QueryOutcome.Frontier.Feature(feature.getName(), feature.getType()));
      }
      out.add(
          new QueryOutcome.Failure(
              failure.getStep(),
              failure.getExpected(),
              new QueryOutcome.Frontier(
                  frontier.getAt(),
                  members,
                  features,
                  frontier.getKindsList(),
                  frontier.getNearest(),
                  frontier.getMembersTotal(),
                  frontier.getFeaturesTotal(),
                  frontier.getKindsTotal())));
    }
    return out;
  }

  public static DocumentQueryResult documentQueryResult(RunDocumentQueryResponse response) {
    List<String> columns = new ArrayList<>(response.getColumnsCount());
    for (org.openmbee.opensysml.proto.DocumentQueryColumn column : response.getColumnsList()) {
      columns.add(column.getName());
    }
    List<DocumentRow> rows = new ArrayList<>(response.getRowsCount());
    for (org.openmbee.opensysml.proto.DocumentQueryRow row : response.getRowsList()) {
      List<List<DocumentValue>> cells = new ArrayList<>(row.getCellsCount());
      for (org.openmbee.opensysml.proto.DocumentQueryCell cell : row.getCellsList()) {
        List<DocumentValue> values = new ArrayList<>(cell.getValuesCount());
        for (org.openmbee.opensysml.proto.DocumentValue value : cell.getValuesList()) {
          values.add(documentValue(value));
        }
        cells.add(values);
      }
      rows.add(documentRow(row.getElement(), cells));
    }
    return new DocumentQueryResult(columns, rows, response.getResultView());
  }

  private static DocumentRow documentRow(
      org.openmbee.opensysml.proto.DocumentValue element, List<List<DocumentValue>> cells) {
    DocumentValue value = documentValue(element);
    if (value instanceof DocumentValue.DocumentVerdict verdict) {
      return new DocumentRow(
          verdict.assertion(), cells, Optional.of(verdict), Optional.empty(),
          Optional.empty(), Optional.empty());
    }
    if (value instanceof DocumentValue.ObjectRef object) {
      return new DocumentRow(
          object.element().orElse(new DocumentValue.ElementRef("", "")), cells, Optional.empty(),
          Optional.of(object), Optional.empty(), Optional.empty());
    }
    if (value instanceof DocumentValue.DocumentState state) {
      return new DocumentRow(
          state.object().element().orElse(new DocumentValue.ElementRef("", "")), cells,
          Optional.empty(), Optional.of(state.object()), Optional.of(state), Optional.empty());
    }
    if (value instanceof DocumentValue.DocumentEvent event) {
      return new DocumentRow(
          event.object()
              .flatMap(DocumentValue.ObjectRef::element)
              .orElse(new DocumentValue.ElementRef("", "")),
          cells, Optional.empty(), event.object(), Optional.empty(), Optional.of(event));
    }
    if (value instanceof DocumentValue.ElementRef ref) {
      return new DocumentRow(
          ref, cells, Optional.empty(), Optional.empty(), Optional.empty(), Optional.empty());
    }
    return new DocumentRow(
        new DocumentValue.ElementRef("", element.getElementType()),
        cells, Optional.empty(), Optional.empty(), Optional.empty(), Optional.empty());
  }
}
