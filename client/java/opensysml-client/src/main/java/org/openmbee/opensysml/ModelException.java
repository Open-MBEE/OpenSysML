package org.openmbee.opensysml;

import java.io.EOFException;
import java.io.IOException;
import java.io.InvalidObjectException;
import java.io.ObjectInputStream;
import java.io.ObjectOutputStream;
import java.io.Serial;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.Optional;
import org.openmbee.opensysml.internal.Protos;

/**
 * A failure the service reported inside an answer it did give: an expression that would not
 * evaluate, a symbol that is not there, a source that would not parse.
 *
 * <p>The call itself succeeded, so this is never a {@link ServiceException}: the difference matters
 * to anything that treats a refused call as a service problem and a rejected model as a user
 * problem.
 */
public class ModelException extends OpenSysMLException {

  private static final long serialVersionUID = 2L;
  private static final int MAX_SERIALIZED_DIAGNOSTICS = 100_000;
  private static final int MAX_SERIALIZED_TRACE = 100_000;
  private static final int MAX_SERIALIZED_TRACE_EVENT_BYTES = 16 * 1024 * 1024;
  private static final int MAX_SERIALIZED_DIAGNOSTIC_FIX_BYTES = 16 * 1024 * 1024;

  private final FailureReason failureReason;
  private transient List<Diagnostic> diagnostics;
  private transient List<DocumentValue.DocumentEvent> trace;
  private final int traceDropped;
  private final double finalTime;

  /**
   * Creates a model exception.
   *
   * @param message the failure, as the service worded it
   * @param diagnostics diagnostics the answer carried
   */
  public ModelException(String message, List<Diagnostic> diagnostics) {
    this(message, FailureReason.UNSPECIFIED, diagnostics);
  }

  /**
   * Creates a model exception the service classified.
   *
   * @param message the failure, as the service worded it
   * @param failureReason what kind of failure it is
   * @param diagnostics diagnostics the answer carried
   */
  public ModelException(String message, FailureReason failureReason, List<Diagnostic> diagnostics) {
    this(message, failureReason, diagnostics, List.of(), 0);
  }

  /**
   * Creates a state-run failure with its partial execution trace.
   *
   * @param message the failure, as the service worded it
   * @param failureReason what kind of failure it is
   * @param diagnostics diagnostics the answer carried
   * @param trace records made before the run failed
   * @param traceDropped oldest records the service discarded
   */
  public ModelException(
      String message,
      FailureReason failureReason,
      List<Diagnostic> diagnostics,
      List<DocumentValue.DocumentEvent> trace,
      int traceDropped) {
    this(message, failureReason, diagnostics, trace, traceDropped, 0);
  }

  /**
   * Creates a run failure that reports the simulated time the run stopped at.
   *
   * @param message the failure, as the service worded it
   * @param failureReason what kind of failure it is
   * @param diagnostics diagnostics the answer carried
   * @param trace records made before the run failed
   * @param traceDropped oldest records the service discarded
   * @param finalTime the simulated time, in seconds, the run stopped at; 0 when unreported
   */
  public ModelException(
      String message,
      FailureReason failureReason,
      List<Diagnostic> diagnostics,
      List<DocumentValue.DocumentEvent> trace,
      int traceDropped,
      double finalTime) {
    super(message);
    this.failureReason = Objects.requireNonNull(failureReason, "failureReason");
    this.diagnostics = List.copyOf(Objects.requireNonNull(diagnostics, "diagnostics"));
    this.trace = List.copyOf(Objects.requireNonNull(trace, "trace"));
    this.traceDropped = traceDropped;
    this.finalTime = finalTime;
  }

  /**
   * What kind of failure this is, so a caller acts on the kind rather than on the message text.
   *
   * @return the reason; {@link FailureReason#UNSPECIFIED} when the service did not classify it
   */
  public FailureReason failureReason() {
    return failureReason;
  }

  /**
   * The diagnostics the answer carried.
   *
   * @return the diagnostics, possibly empty
   */
  public List<Diagnostic> diagnostics() {
    return diagnostics;
  }

  /** The typed partial trace carried by a failed traced state run. */
  public List<DocumentValue.DocumentEvent> trace() {
    return trace;
  }

  /** The oldest trace records the service discarded. */
  public int traceDropped() {
    return traceDropped;
  }

  /**
   * The simulated time the failed run stopped at, as {@code sysml -advance} reports a run still
   * waiting when its time is up.
   *
   * @return the time in seconds; 0 when the service reported none
   */
  public double finalTime() {
    return finalTime;
  }

  @Serial
  private void writeObject(ObjectOutputStream stream) throws IOException {
    stream.defaultWriteObject();
    if (diagnostics.size() > MAX_SERIALIZED_DIAGNOSTICS) {
      throw new InvalidObjectException("too many diagnostics");
    }
    stream.writeInt(diagnostics.size());
    for (Diagnostic diagnostic : diagnostics) {
      stream.writeObject(diagnostic.severity());
      stream.writeObject(diagnostic.message());
      stream.writeObject(diagnostic.code());
      stream.writeBoolean(diagnostic.span().isPresent());
      if (diagnostic.span().isPresent()) {
        Diagnostic.Span span = diagnostic.span().orElseThrow();
        stream.writeObject(span.file());
        stream.writeInt(span.startLine());
        stream.writeInt(span.startColumn());
        stream.writeInt(span.endLine());
        stream.writeInt(span.endColumn());
      }
    }
    if (trace.size() > MAX_SERIALIZED_TRACE) {
      throw new InvalidObjectException("too many trace records");
    }
    stream.writeInt(trace.size());
    for (DocumentValue.DocumentEvent event : trace) {
      byte[] bytes = Protos.proto(event).getEvent().toByteArray();
      if (bytes.length > MAX_SERIALIZED_TRACE_EVENT_BYTES) {
        throw new InvalidObjectException("trace record is too large");
      }
      stream.writeInt(bytes.length);
      stream.write(bytes);
    }
    if (diagnostics.stream().anyMatch(diagnostic -> !diagnostic.fixes().isEmpty())) {
      for (Diagnostic diagnostic : diagnostics) {
        byte[] bytes = org.openmbee.opensysml.proto.Diagnostic.newBuilder()
            .addAllFixes(diagnostic.fixes().stream().map(Protos::proto).toList())
            .build().toByteArray();
        if (bytes.length > MAX_SERIALIZED_DIAGNOSTIC_FIX_BYTES) {
          throw new InvalidObjectException("diagnostic fixes are too large");
        }
        stream.writeInt(bytes.length);
        stream.write(bytes);
      }
    }
  }

  @Serial
  private void readObject(ObjectInputStream stream) throws IOException, ClassNotFoundException {
    stream.defaultReadObject();
    int count = stream.readInt();
    if (count < 0) {
      throw new InvalidObjectException("negative diagnostic count");
    }
    if (count > MAX_SERIALIZED_DIAGNOSTICS) {
      throw new InvalidObjectException("too many diagnostics");
    }
    List<Diagnostic> restored = new ArrayList<>(count);
    for (int index = 0; index < count; index++) {
      Object severity = stream.readObject();
      Object message = stream.readObject();
      Object code = stream.readObject();
      if (!(severity instanceof Diagnostic.Severity diagnosticSeverity)
          || !(message instanceof String diagnosticMessage)
          || !(code instanceof String diagnosticCode)) {
        throw new InvalidObjectException("invalid diagnostic");
      }
      Optional<Diagnostic.Span> span = Optional.empty();
      if (stream.readBoolean()) {
        Object file = stream.readObject();
        if (!(file instanceof String spanFile)) {
          throw new InvalidObjectException("invalid diagnostic span");
        }
        span =
            Optional.of(
                new Diagnostic.Span(
                    spanFile,
                    stream.readInt(),
                    stream.readInt(),
                    stream.readInt(),
                    stream.readInt()));
      }
      restored.add(new Diagnostic(diagnosticSeverity, diagnosticMessage, diagnosticCode, span));
    }
    diagnostics = List.copyOf(restored);
    List<DocumentValue.DocumentEvent> restoredTrace = List.of();
    int traceCount;
    try {
      traceCount = stream.readInt();
    } catch (EOFException legacy) {
      trace = restoredTrace;
      return;
    }
    if (traceCount < 0) {
      throw new InvalidObjectException("negative trace count");
    }
    if (traceCount > MAX_SERIALIZED_TRACE) {
      throw new InvalidObjectException("too many trace records");
    }
    List<org.openmbee.opensysml.proto.DocumentEvent> events = new ArrayList<>(traceCount);
    for (int index = 0; index < traceCount; index++) {
      int length = stream.readInt();
      if (length < 0 || length > MAX_SERIALIZED_TRACE_EVENT_BYTES) {
        throw new InvalidObjectException("invalid trace record size");
      }
      byte[] bytes = new byte[length];
      stream.readFully(bytes);
      events.add(org.openmbee.opensysml.proto.DocumentEvent.parseFrom(bytes));
    }
    trace = Protos.documentEvents(events);
    if (count == 0) {
      return;
    }
    int length;
    try {
      length = stream.readInt();
    } catch (EOFException legacy) {
      return;
    }
    for (int index = 0; index < count; index++) {
      if (index > 0) {
        length = stream.readInt();
      }
      if (length < 0 || length > MAX_SERIALIZED_DIAGNOSTIC_FIX_BYTES) {
        throw new InvalidObjectException("invalid diagnostic fix size");
      }
      if (length == 0) {
        continue;
      }
      byte[] bytes = new byte[length];
      stream.readFully(bytes);
      var fixes = Protos.diagnostics(
          List.of(org.openmbee.opensysml.proto.Diagnostic.parseFrom(bytes))).get(0).fixes();
      Diagnostic diagnostic = restored.get(index);
      restored.set(index, new Diagnostic(
          diagnostic.severity(), diagnostic.message(), diagnostic.code(), diagnostic.span(), fixes));
    }
    diagnostics = List.copyOf(restored);
  }
}
