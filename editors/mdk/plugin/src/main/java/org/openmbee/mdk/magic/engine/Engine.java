package org.openmbee.mdk.magic.engine;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Optional;
import java.util.Set;
import java.util.function.Predicate;
import java.util.function.Supplier;
import org.openmbee.opensysml.Connection;
import org.openmbee.opensysml.Conversion;
import org.openmbee.opensysml.ConversionOptions;
import org.openmbee.opensysml.ConnectionOptions;
import org.openmbee.opensysml.Diagnostic;
import org.openmbee.opensysml.DocumentValue;
import org.openmbee.opensysml.DocumentForm;
import org.openmbee.opensysml.Model;
import org.openmbee.opensysml.RenderedView;
import org.openmbee.opensysml.ServiceException;
import org.openmbee.opensysml.SourceDocument;
import org.openmbee.opensysml.StatusCode;
import org.openmbee.opensysml.Symbol;
import org.openmbee.mdk.magic.bin.HostBinary;
import org.openmbee.mdk.magic.export.ModelExport;
import org.openmbee.opensysml.repository.Publisher;
import org.openmbee.opensysml.repository.Puller;
import org.openmbee.mdk.magic.results.QueryAnswer;
import org.openmbee.mdk.magic.results.ResultViews;
import org.openmbee.mdk.magic.results.ResultsMapper;
import org.openmbee.mdk.magic.results.RunResult;
import org.openmbee.mdk.magic.source.ModelSource;

/** Runs one operation at a time over a lazily opened, reused connection to sysml-grpc. */
public final class Engine implements AutoCloseable {
  private static final Duration CANCEL_POLL = Duration.ofMillis(250);

  private final Supplier<ConnectionOptions> options;
  private Connection connection;

  public Engine(Supplier<ConnectionOptions> options) {
    this.options = Objects.requireNonNull(options);
  }

  public Engine(Path pluginDirectory) {
    this(() -> optionsFor(pluginDirectory));
  }

  static ConnectionOptions optionsFor(Path pluginDirectory) {
    Path binary = HostBinary.locate(pluginDirectory);
    ConnectionOptions.Builder builder =
        ConnectionOptions.builder().binaryPath(binary).requestTimeout(Duration.ofHours(1));
    Path digests = pluginDirectory.resolve("bin").resolve(HostBinary.DIGESTS_FILE);
    if (Files.isRegularFile(digests)) {
      try {
        String asset = binary.getFileName().toString();
        Files.readAllLines(digests).stream()
            .filter(line -> line.endsWith("  " + asset))
            .findFirst()
            .map(line -> line.substring(0, line.indexOf("  ")))
            .ifPresent(builder::expectedBinarySha256);
      } catch (IOException exception) {
        throw new IllegalStateException("cannot read service digest manifest", exception);
      }
    }
    return builder.build();
  }

  private synchronized Connection connection() {
    if (connection == null) connection = Connection.open(options.get());
    return connection;
  }

  private synchronized void dropConnection() {
    if (connection != null) {
      connection.close();
      connection = null;
    }
  }

  public RunResult run(RunRequest request, Cancellation cancellation) {
    Objects.requireNonNull(request);
    Objects.requireNonNull(cancellation);
    if (cancellation.requested()) return RunResult.cancelled(request);
    long started = System.nanoTime();
    Thread watcher = null;
    Connection current = null;
    try {
      current = connection();
      watcher = watcher(cancellation, current);
      Model model = current.parseSources(request.source().sources(current));
      List<Diagnostic> setup = new ArrayList<>(request.source().exportDiagnostics());
      setup.addAll(model.parseDiagnostics());
      RunResult result = dispatch(request, model)
          .withOutcomeNames(request.source()::elementName)
          .withLeadingDiagnostics(setup);
      return cancellation.requested() ? RunResult.cancelled(request) : result.withElapsed(elapsed(started));
    } catch (RuntimeException exception) {
      if (cancellation.requested()) return RunResult.cancelled(request);
      if (current != null && isUnavailable(exception)) dropConnection(current);
      return RunResult.error(request, exception, elapsed(started));
    } finally {
      stop(watcher);
    }
  }

  /** The queries a "Run query" of {@code request} runs and their parameters, so the bindings can be asked for first; empty when cancelled. */
  public Optional<QueryPlan> plan(RunRequest request, Cancellation cancellation) {
    Objects.requireNonNull(request);
    Objects.requireNonNull(cancellation);
    if (cancellation.requested()) return Optional.empty();
    Thread watcher = null;
    Connection current = null;
    try {
      current = connection();
      watcher = watcher(cancellation, current);
      Model model = current.parseSources(request.source().sources(current));
      if (cancellation.requested()) return Optional.empty();
      return Optional.of(QueryResolver.plan(request, model));
    } catch (RuntimeException exception) {
      if (cancellation.requested()) return Optional.empty();
      if (current != null && isUnavailable(exception)) dropConnection(current);
      throw exception;
    } finally {
      stop(watcher);
    }
  }

  /**
   * Exports the model text of {@code source} to {@code destination} — a v1 archive is migrated,
   * a v2 project's text is written as the tool exported it — with its files and migration report
   * beside it, and parses the text so the result carries the service's diagnostics on it. Files
   * the export would replace are put to {@code replaceExisting} before anything is written.
   *
   * @return the export, or empty when cancelled or {@code replaceExisting} declined
   * @throws RuntimeException when the service or the file system fails; the caller reports it
   */
  public Optional<ModelExport.Result> export(
      ModelSource source, Path destination, Predicate<List<Path>> replaceExisting, Cancellation cancellation) {
    Objects.requireNonNull(source);
    Objects.requireNonNull(destination);
    Objects.requireNonNull(replaceExisting);
    Objects.requireNonNull(cancellation);
    if (cancellation.requested()) return Optional.empty();
    Thread watcher = null;
    Connection current = null;
    try {
      current = connection();
      watcher = watcher(cancellation, current);
      List<SourceDocument> documents = named(source.sources(current), destination);
      Model model = current.parseSources(documents);
      if (cancellation.requested()) return Optional.empty();
      List<Diagnostic> diagnostics = new ArrayList<>(source.exportDiagnostics());
      diagnostics.addAll(model.parseDiagnostics());
      return ModelExport.write(
          destination, documents, source.files(), source.reportText(), diagnostics, replaceExisting);
    } catch (RuntimeException exception) {
      if (cancellation.requested()) return Optional.empty();
      if (current != null && isUnavailable(exception)) dropConnection(current);
      throw exception;
    } finally {
      stop(watcher);
    }
  }

  /**
   * Lays out the views of {@code result} as {@code RenderView} does, over the model of {@code
   * source} with each view's text beside it; unchanged when it has none or was cancelled.
   */
  public RunResult renderViews(ModelSource source, RunResult result, Cancellation cancellation) {
    Objects.requireNonNull(source);
    Objects.requireNonNull(result);
    Objects.requireNonNull(cancellation);
    if (result.views().isEmpty() || cancellation.requested()) return result;
    return withModel(cancellation, current -> {
      List<SourceDocument> sources = source.sources(current);
      List<RunResult.View> rendered = new ArrayList<>(result.views());
      for (List<Integer> group : distinctlyNamed(result.views())) {
        List<SourceDocument> documents = new ArrayList<>(sources);
        for (int index : group) {
          RunResult.View view = result.views().get(index);
          documents.add(SourceDocument.inline(ResultViews.fileName("view", view.query()), view.text()));
        }
        Model model = current.parseSources(documents);
        for (int index : group) {
          RunResult.View view = result.views().get(index);
          RenderedView laid = model.renderView(view.name(), DocumentForm.MARKDOWN);
          rendered.set(index, new RunResult.View(
              view.query(), view.name(), view.text(),
              laid.header().stream().map(field -> new RunResult.Field(field.name(), field.value())).toList(),
              laid.columns(),
              laid.rows().stream().map(RenderedView.Row::cells).toList()));
        }
      }
      return result.withViews(rendered);
    }).orElse(result);
  }

  /** The indexes of {@code views} in the fewest groups holding no two views of one name, each loadable into one model. */
  private static List<List<Integer>> distinctlyNamed(List<RunResult.View> views) {
    List<List<Integer>> groups = new ArrayList<>();
    List<Set<String>> names = new ArrayList<>();
    for (int index = 0; index < views.size(); index++) {
      int group = 0;
      while (group < groups.size() && names.get(group).contains(views.get(index).name())) group++;
      if (group == groups.size()) {
        groups.add(new ArrayList<>());
        names.add(new HashSet<>());
      }
      groups.get(group).add(index);
      names.get(group).add(views.get(index).name());
    }
    return groups;
  }

  /**
   * Renders the documents or the {@code QVTSView::QueryResult} view {@code subjectQualifiedName} names
   * into {@code directory} as Markdown and HTML; empty when cancelled, refused for any other subject.
   */
  public Optional<List<Path>> render(
      ModelSource source, String subjectQualifiedName, Path directory, Cancellation cancellation) {
    Objects.requireNonNull(source);
    Objects.requireNonNull(subjectQualifiedName);
    Objects.requireNonNull(directory);
    Objects.requireNonNull(cancellation);
    if (cancellation.requested()) return Optional.empty();
    return withModel(cancellation, current -> {
      Model model = current.parseSources(source.sources(current));
      return DocumentRenderer.render(source, model, subjectQualifiedName, directory);
    });
  }

  /** Runs {@code work} on the connection under the cancellation watcher; empty when cancelled. */
  private <T> Optional<T> withModel(Cancellation cancellation, java.util.function.Function<Connection, T> work) {
    Thread watcher = null;
    Connection current = null;
    try {
      current = connection();
      watcher = watcher(cancellation, current);
      T value = work.apply(current);
      return cancellation.requested() ? Optional.empty() : Optional.of(value);
    } catch (RuntimeException exception) {
      if (cancellation.requested()) return Optional.empty();
      if (current != null && isUnavailable(exception)) dropConnection(current);
      throw exception;
    } finally {
      stop(watcher);
    }
  }

  /**
   * What a pull read, as SysML v2 text.
   *
   * @param branch the branch read and the commit it was at
   * @param text the model the commit holds, in the textual notation
   * @param diagnostics what the conversion reported, then what the text reads back with
   */
  public record Pulled(Puller.Result branch, String text, List<Diagnostic> diagnostics) {
    public Pulled {
      Objects.requireNonNull(branch);
      Objects.requireNonNull(text);
      diagnostics = List.copyOf(diagnostics);
    }

    /** The errors among the diagnostics; a model with any is not one to import as the branch's. */
    public List<Diagnostic> errors() {
      return diagnostics.stream().filter(diagnostic -> diagnostic.severity() == Diagnostic.Severity.ERROR).toList();
    }
  }

  /**
   * Pulls the model a project branch of a SysML v2 API server holds: the puller reads the
   * branch's elements, and the service converts them from the API's JSON to the textual notation
   * and reads that text back, so the result says whether it stands as a model. Nothing on the
   * server is written. Empty when cancelled.
   *
   * @throws RuntimeException when the server refuses, or the service cannot convert what the
   *     branch holds; the caller reports it
   */
  public Optional<Pulled> pull(Puller puller, Puller.Source source, Cancellation cancellation) {
    Objects.requireNonNull(puller);
    Objects.requireNonNull(source);
    Objects.requireNonNull(cancellation);
    Optional<Puller.Result> read = puller.pull(source, cancellation::requested);
    if (read.isEmpty()) return Optional.empty();
    return withModel(cancellation, current -> {
      Conversion converted =
          current.convert(read.get().apiJson(), "sysml", ConversionOptions.defaults().withFromFormat("api-json"));
      List<Diagnostic> diagnostics = new ArrayList<>(converted.diagnostics());
      Model model = current.parseSources(List.of(SourceDocument.inline("model.sysml", converted.content())));
      diagnostics.addAll(model.parseDiagnostics());
      return new Pulled(read.get(), converted.content(), diagnostics);
    });
  }

  /**
   * Publishes the model to a project branch of a SysML v2 API server: the service converts it to
   * the API's JSON, and the publisher commits what the branch lacks or holds differently. A model
   * with parse errors is refused, since it would publish a partial model as the whole. Empty when
   * cancelled before the commit was sent, unless the publication had created its project by
   * then: that result says so.
   */
  public Optional<Publisher.Result> publish(
      ModelSource source, Publisher publisher, Publisher.Target target, Cancellation cancellation) {
    Objects.requireNonNull(source);
    Objects.requireNonNull(publisher);
    Objects.requireNonNull(target);
    Objects.requireNonNull(cancellation);
    if (cancellation.requested()) return Optional.empty();
    Thread watcher = null;
    Connection current = null;
    String converted;
    try {
      current = connection();
      watcher = watcher(cancellation, current);
      Model model = current.parseSources(source.sources(current));
      if (cancellation.requested()) return Optional.empty();
      List<Diagnostic> errors = new ArrayList<>();
      for (Diagnostic diagnostic : source.exportDiagnostics()) {
        if (diagnostic.severity() == Diagnostic.Severity.ERROR) errors.add(diagnostic);
      }
      errors.addAll(model.errors());
      if (!errors.isEmpty()) {
        throw new IllegalStateException("the model has " + errors.size()
            + " error(s) and was not published; the first: " + errors.get(0).message());
      }
      converted = model.convert("api-json").content();
    } catch (RuntimeException exception) {
      if (cancellation.requested()) return Optional.empty();
      if (current != null && isUnavailable(exception)) dropConnection(current);
      throw exception;
    } finally {
      stop(watcher);
    }
    return publisher.publish(converted, target, cancellation::requested);
  }

  /** The first document under the destination's file name, so the diagnostics name the file the user saved. */
  private static List<SourceDocument> named(List<SourceDocument> documents, Path destination) {
    if (documents.isEmpty()) return documents;
    List<SourceDocument> named = new ArrayList<>(documents);
    named.set(0, documents.get(0).withName(destination.getFileName().toString()));
    return List.copyOf(named);
  }

  private Thread watcher(Cancellation cancellation, Connection current) {
    Thread watcher = new Thread(() -> watch(cancellation, current), "opensysml-cancel-watcher");
    watcher.setDaemon(true);
    watcher.start();
    return watcher;
  }

  private static void stop(Thread watcher) {
    if (watcher == null) return;
    watcher.interrupt();
    try {
      watcher.join();
    } catch (InterruptedException interrupted) {
      Thread.currentThread().interrupt();
    }
  }

  private static boolean isUnavailable(Throwable failure) {
    for (Throwable cause = failure; cause != null; cause = cause.getCause()) {
      if (cause instanceof ServiceException service
          && service.status() == StatusCode.UNAVAILABLE) {
        return true;
      }
    }
    return false;
  }

  private synchronized void dropConnection(Connection expected) {
    if (connection == expected) {
      expected.close();
      connection = null;
    }
  }

  private void watch(Cancellation cancellation, Connection expected) {
    while (!cancellation.requested()) {
      try {
        Thread.sleep(CANCEL_POLL.toMillis());
      } catch (InterruptedException interrupted) {
        Thread.currentThread().interrupt();
        return;
      }
    }
    dropConnection(expected);
  }

  private static RunResult dispatch(RunRequest request, Model model) {
    Duration elapsed = Duration.ZERO;
    String subject = request.source().subjectName(request.subjectQualifiedName());
    return switch (request.operation()) {
      case INSTANTIATE -> ResultsMapper.map(request, model.instantiate(subject), elapsed);
      case EXECUTE_ACTION -> ResultsMapper.map(request, model.executeAction(subject), elapsed);
      case EXECUTE_STATE -> ResultsMapper.map(request, model.executeState(subject, List.of()), elapsed);
      case EVALUATE_CALC ->
          ResultsMapper.map(request, model.evaluateCalc(subject, request.calcArgs()), elapsed);
      case RUN_ANALYSIS -> ResultsMapper.map(request, model.runAnalysis(subject), elapsed);
      case VERIFY -> verify(request, model);
      case RUN_QUERY -> runQuery(request, model);
    };
  }

  /** Runs every query the subject stands for; a query's own failure is an outcome, so the others still answer. */
  private static RunResult runQuery(RunRequest request, Model model) {
    QueryPlan plan = QueryResolver.plan(request, model);
    Map<String, Map<String, List<DocumentValue>>> bindings = new LinkedHashMap<>();
    for (String query : plan.queries()) bindings.put(query, new LinkedHashMap<>());
    request.queryBindings().forEach((key, values) -> {
      QueryParameter parameter = plan.parameter(key).orElseThrow(() -> new IllegalArgumentException(
          "no parameter named " + key + " on " + String.join(", ", plan.queries())));
      bindings.get(parameter.query()).put(
          parameter.name(), values.stream().map(value -> serviceName(request.source(), value)).toList());
    });
    List<QueryAnswer> answers = new ArrayList<>();
    for (String query : plan.queries()) {
      try {
        answers.add(QueryAnswer.rows(query, model.runDocumentQueryAsView(query, bindings.get(query))));
      } catch (ServiceException failure) {
        if (failure.status() == StatusCode.UNAVAILABLE || failure.status() == StatusCode.CANCELLED) throw failure;
        answers.add(QueryAnswer.failed(query, failure));
      }
    }
    return ResultsMapper.map(request, answers, Duration.ZERO);
  }

  /** An element the host named is bound by the name the service knows it under. */
  private static DocumentValue serviceName(ModelSource source, DocumentValue value) {
    if (value instanceof DocumentValue.ElementRef ref) {
      return new DocumentValue.ElementRef(source.subjectName(ref.id()), ref.type());
    }
    return value;
  }

  /** Picks the verification RPC from the symbol's kind so the user need not know it. */
  private static RunResult verify(RunRequest request, Model model) {
    Duration elapsed = Duration.ZERO;
    String subject = request.source().subjectName(request.subjectQualifiedName());
    Optional<Symbol> symbol = model.findSymbol(subject);
    String kind = symbol.map(Symbol::kind).orElse("");
    if (kind.startsWith("satisfyRequirement")) {
      return ResultsMapper.map(request, model.verifySatisfaction(subject), elapsed);
    }
    if (kind.startsWith("requirement")) {
      return ResultsMapper.map(request, model.verifyRequirement(subject), elapsed);
    }
    return ResultsMapper.map(request, model.verifyConstraint(subject), elapsed);
  }

  private static Duration elapsed(long started) {
    return Duration.ofNanos(System.nanoTime() - started);
  }

  @Override
  public void close() {
    dropConnection();
  }
}
