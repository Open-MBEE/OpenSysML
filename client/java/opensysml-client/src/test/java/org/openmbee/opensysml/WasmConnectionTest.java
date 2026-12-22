package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertAll;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.junit.jupiter.api.Assumptions.assumeTrue;

import com.google.protobuf.ByteString;
import com.google.protobuf.BytesValue;
import java.io.IOException;
import java.lang.ref.WeakReference;
import java.net.URI;
import java.net.http.HttpClient;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.FutureTask;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.ToDoubleFunction;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.Timeout;
import org.junit.jupiter.api.io.TempDir;

class WasmConnectionTest {
  @Test
  void theRealEngineParsesAndInspectsAModelWithoutAService(@TempDir Path directory)
      throws IOException {
    String wasm = System.getenv(ConnectionOptions.WASM_ENV);
    assumeTrue(wasm != null && !wasm.isBlank(), "set OPENSYSML_WASM_WASIP1 to test the real engine");
    Files.writeString(directory.resolve("vehicle.sysml"), "package Demo { part def Vehicle; }");
    var options = ConnectionOptions.builder().inProcess().wasmDirectory(directory)
        .autoStart(false).requireCapabilities("parse_sources").build();
    var connection = Connection.open(options);
    try (connection) {
      assertTrue(connection.ownsService());
      assertFalse(connection.capabilities().serviceVersion().isBlank());
      var model = connection.parse("package Demo { part def Vehicle; }");
      assertEquals("Vehicle", model.symbol("Demo::Vehicle").name());
      assertEquals("Vehicle", connection.load(Path.of("vehicle.sysml")).symbol("Demo::Vehicle").name());
      var error = assertThrows(ModelFileNotFoundException.class,
          () -> connection.load(Path.of("missing-wasm-test.sysml")));
      assertEquals(StatusCode.NOT_FOUND, error.status());
      var missingModel = assertThrows(ModelNotFoundException.class,
          () -> connection.model("missing-wasm-test-model").diagnostics());
      assertEquals(StatusCode.NOT_FOUND, missingModel.status());
    }
    assertThrows(IllegalStateException.class, () -> connection.parse(""));
  }

  @Test
  void rejectsAnExplicitServiceAlongsideTheEngine() {
    assertThrows(IllegalArgumentException.class, () -> ConnectionOptions.builder()
        .service("localhost", 1).inProcess(Path.of("engine.wasm")).build());
  }

  @Test
  void rejectsAnExplicitServiceOriginAlongsideTheEngine() {
    var failure = assertThrows(IllegalArgumentException.class, () -> ConnectionOptions.builder()
        .inProcess().service(URI.create("https://sysml.example.com")).build());
    assertEquals("inProcess cannot be combined with service options", failure.getMessage());
  }

  @Test
  void rejectsHttpTransportOptionsAlongsideTheEngine() {
    assertThrows(IllegalArgumentException.class, () -> ConnectionOptions.builder()
        .inProcess().httpClient(HttpClient.newHttpClient()).build());
    assertThrows(IllegalArgumentException.class, () -> ConnectionOptions.builder()
        .inProcess().allowInsecureTokenTransport(true).build());
  }

  @Test
  void namesTheMissingModule(@TempDir Path directory) {
    var module = directory.resolve("missing.wasm");
    var failure = assertThrows(ServiceStartException.class,
        () -> Connection.open(ConnectionOptions.builder().inProcess(module).build()));
    assertTrue(failure.getMessage().contains(module.toString()));
  }

  @Test
  void rejectsAModuleWithoutWasiImports(@TempDir Path directory) throws IOException {
    var module = directory.resolve("not-wasi.wasm");
    Files.write(module, new byte[] {0, 'a', 's', 'm', 1, 0, 0, 0});
    assertThrows(ServiceStartException.class,
        () -> Connection.open(ConnectionOptions.builder().inProcess(module).build()));
  }

  @Test
  @Timeout(20)
  void aCallTimesOutWhileWaitingForTheBodyOfALimitSizedFrame(@TempDir Path directory)
      throws IOException {
    try (var connection = openHeaderOnlyGuest(directory, '8', Duration.ofSeconds(2))) {
      var failure = assertThrows(TransportException.class, () -> connection.parse("test"));
      assertEquals(StatusCode.DEADLINE_EXCEEDED, failure.status());
      assertInstanceOf(TimeoutException.class, failure.getCause());
      var next = assertThrows(TransportException.class, () -> connection.parse("next"));
      assertEquals(StatusCode.UNAVAILABLE, next.status());
      assertTrue(next.getMessage().contains("closed"));
    }
  }

  @Test
  @Timeout(20)
  void rejectsAnOversizedResponseBeforeReadingItsBody(@TempDir Path directory)
      throws IOException {
    try (var connection = openHeaderOnlyGuest(directory, '9', Duration.ofSeconds(5))) {
      var failure = assertThrows(TransportException.class, () -> connection.parse("test"));
      IOException cause = assertInstanceOf(IOException.class, failure.getCause());
      assertEquals("invalid sysml-wasm Content-Length: 134217729", cause.getMessage());
      var next = assertThrows(TransportException.class, () -> connection.parse("next"));
      assertEquals(StatusCode.UNAVAILABLE, next.status());
      assertTrue(next.getMessage().contains("closed"));
    }
  }

  @Test
  void appliesExecutionOptionsToActionsAndStates() {
    try (var connection = openRealEngine()) {
      var model = connection.parse("""
          package Timed {
            private import SI::*;
            private import RandomFunctions::*;
            action delayed {
              first start;
              then action wait accept after uniform(5, 9) [s];
              then done;
            }
            state def Watch {
              entry; then waiting;
              state waiting;
              transition first waiting accept after uniform(5, 9) [s] then finished;
              state finished;
            }
          }
          """);
      assertAll(
          () -> assertExecutionOptions(options ->
              model.executeAction("Timed::delayed", Map.of(), options).finalTime().orElseThrow()),
          () -> assertExecutionOptions(options ->
              model.executeState("Timed::Watch", List.of(), options).finalTime().orElseThrow()));
    }
  }

  private static void assertExecutionOptions(ToDoubleFunction<ExecutionOptions> run) {
    var defaults = ExecutionOptions.defaults().withSchedule("seed:1");
    var min = defaults.withDraws("min");
    assertAll(
        () -> {
          double seeded = run.applyAsDouble(defaults.withSeed(0));
          assertEquals(seeded, run.applyAsDouble(defaults.withSeed(0)));
          assertNotEquals(run.applyAsDouble(defaults), seeded);
          assertNotEquals(run.applyAsDouble(defaults.withSeed(-1L)), seeded);
        },
        () -> {
          assertEquals(5.0, run.applyAsDouble(min));
          assertEquals(9.0, run.applyAsDouble(defaults.withDraws("max")));
        },
        () -> assertEquals(8.0, run.applyAsDouble(min.withClockStep(4))));
  }

  @Test
  void appliesLintSelectionToDiagnostics() {
    try (var connection = openRealEngine()) {
      var model = connection.parse("""
          package Lints {
            private import ScalarValues::*;
            attribute x : Real = 0.1;
            state def M { entry; then a; state a; state b; transition first a when Pnig then b; }
          }
          """);
      var defaults = DiagnosticsOptions.defaults();
      assertEquals(List.of("undeclared-signal"),
          model.diagnostics().stream().map(Diagnostic::code).toList());
      assertAll(
          () -> assertTrue(model.diagnostics(defaults.disabling("undeclared-signal")).isEmpty()),
          () -> assertEquals(List.of("rounded-real-literal", "undeclared-signal"),
              model.diagnostics(defaults.enabling("rounded-real-literal")).stream()
                  .map(Diagnostic::code).sorted().toList()));
    }
  }

  private static Connection openRealEngine() {
    String wasm = System.getenv(ConnectionOptions.WASM_ENV);
    assumeTrue(wasm != null && !wasm.isBlank(), "set OPENSYSML_WASM_WASIP1 to test the real engine");
    return Connection.open(ConnectionOptions.builder().inProcess().build());
  }

  @Test
  @Timeout(20)
  void interruptedQueuedCallReleasesItsSlotAndRequest(@TempDir Path directory) throws Exception {
    try (var connection = openHeaderOnlyGuest(directory, '8', Duration.ofSeconds(30))) {
      var worker = rpcWorker(connection);
      var release = holdWorker(worker);
      var bytes = new AtomicReference<WeakReference<ByteString>>();
      var pending = new FutureTask<>(() -> {
        var payload = ByteString.copyFrom(new byte[1 << 20]);
        bytes.set(new WeakReference<>(payload));
        return assertThrows(TransportException.class, () -> connection.call("ParseFile",
            BytesValue.of(payload), BytesValue.getDefaultInstance()));
      });
      var caller = new Thread(pending);
      try {
        caller.start();
        awaitQueuedCall(worker);
        caller.interrupt();
        assertTrue(pending.get(5, TimeUnit.SECONDS).getMessage().contains("interrupted"));
        assertTrue(worker.getQueue().isEmpty(), "cancelled call still queued");
        assertFalse(worker.isShutdown(), "an undispatched call must not close the engine");
        long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5);
        while (bytes.get().get() != null && System.nanoTime() < deadline) {
          System.gc();
          Thread.sleep(10);
        }
        assertNull(bytes.get().get(), "the cancelled request still retains its bytes");
      } finally {
        caller.interrupt();
        release.countDown();
      }
    }
  }

  @Test
  @Timeout(20)
  void timedOutQueuedCallReleasesItsSlotWithoutClosing(@TempDir Path directory) throws Exception {
    try (var connection = openHeaderOnlyGuest(directory, '8', Duration.ofMillis(100))) {
      var worker = rpcWorker(connection);
      var release = holdWorker(worker);
      try {
        var failure = assertThrows(TransportException.class, () -> connection.parse("queued"));
        assertEquals(StatusCode.DEADLINE_EXCEEDED, failure.status());
        assertTrue(worker.getQueue().isEmpty(), "timed-out call still queued");
        assertFalse(worker.isShutdown(), "an undispatched call must not close the engine");
      } finally {
        release.countDown();
      }
    }
  }

  @Test
  @Timeout(20)
  void fullQueueRejectsWithResourceExhausted(@TempDir Path directory) throws Exception {
    try (var connection = openHeaderOnlyGuest(directory, '8', Duration.ofSeconds(30))) {
      var worker = rpcWorker(connection);
      var release = holdWorker(worker);
      var waiting = new FutureTask<>(() -> connection.parse("package Waiting {}"));
      var overflow = new FutureTask<>(() -> assertThrows(TransportException.class,
          () -> connection.parse("package Overflow {}")));
      var first = new Thread(waiting);
      var second = new Thread(overflow);
      try {
        first.start();
        awaitQueuedCall(worker);
        second.start();
        var failure = overflow.get(2, TimeUnit.SECONDS);
        assertEquals(StatusCode.RESOURCE_EXHAUSTED, failure.status());
        assertTrue(failure.serviceMessage().contains("queue is full"), failure::getMessage);
        assertEquals(1, worker.getQueue().size());
      } finally {
        second.interrupt();
        first.interrupt();
        release.countDown();
      }
    }
  }

  private static ThreadPoolExecutor rpcWorker(Connection connection)
      throws ReflectiveOperationException {
    var transportField = Connection.class.getDeclaredField("transport");
    transportField.setAccessible(true);
    var transport = transportField.get(connection);
    var callsField = transport.getClass().getDeclaredField("calls");
    callsField.setAccessible(true);
    return (ThreadPoolExecutor) callsField.get(transport);
  }

  private static CountDownLatch holdWorker(ThreadPoolExecutor worker) throws InterruptedException {
    var entered = new CountDownLatch(1);
    var release = new CountDownLatch(1);
    worker.execute(() -> {
      entered.countDown();
      try {
        release.await();
      } catch (InterruptedException e) {
        Thread.currentThread().interrupt();
      }
    });
    if (!entered.await(5, TimeUnit.SECONDS)) {
      release.countDown();
      throw new AssertionError("RPC worker did not start");
    }
    return release;
  }

  private static void awaitQueuedCall(ThreadPoolExecutor worker) throws InterruptedException {
    long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5);
    while (worker.getQueue().isEmpty() && System.nanoTime() < deadline) {
      Thread.sleep(10);
    }
    assertEquals(1, worker.getQueue().size());
  }

  @Test
  void oldWasiReleaseRefusesExplicitExecutionAndLintOptions(@TempDir Path directory)
      throws IOException {
    try (var connection = openVersionedGuest(directory, "v0.14.1")) {
      assertLegacyOptionsRefused(connection);
      assertEquals(List.of(), connection.model("test").diagnostics());
    }
  }

  @Test
  void releasedWasiModuleRefusesExplicitExecutionAndLintOptions() {
    String wasm = System.getenv("OPENSYSML_LEGACY_WASM_WASIP1");
    assumeTrue(wasm != null && !wasm.isBlank(), "set OPENSYSML_LEGACY_WASM_WASIP1");
    try (var connection = Connection.open(
        ConnectionOptions.builder().inProcess(Path.of(wasm)).build())) {
      assertEquals("v0.14.1", connection.capabilities().serviceVersion());
      assertLegacyOptionsRefused(connection);
    }
  }

  private static void assertLegacyOptionsRefused(Connection connection) {
    var model = connection.model("test");
    var defaults = ExecutionOptions.defaults();
    var options = Map.of("seed", defaults.withSeed(0), "draws", defaults.withDraws("min"),
        "clockStep", defaults.withClockStep(4));
    assertAll(
        () -> assertAll(options.entrySet().stream().map(entry -> () ->
            assertUnsupportedOption(entry.getKey(),
                () -> model.executeAction("Test::Action", Map.of(), entry.getValue())))),
        () -> assertAll(options.entrySet().stream().map(entry -> () ->
            assertUnsupportedOption(entry.getKey(),
                () -> model.executeState("Test::State", List.of(), entry.getValue())))),
        () -> assertUnsupportedOption("enableLint",
            () -> model.diagnostics(DiagnosticsOptions.defaults().enabling("rounded-real-literal"))),
        () -> assertUnsupportedOption("disableLint",
            () -> model.diagnostics(DiagnosticsOptions.defaults().disabling("undeclared-signal"))));
    var combined = assertThrows(ServiceException.class, () -> model.executeAction(
        "Test::Action", Map.of(), defaults.withSeed(0).withDraws("min").withClockStep(4)));
    assertEquals(StatusCode.UNIMPLEMENTED, combined.status());
    assertEquals("sysml-wasm ExecuteAction does not support field(s): clockStep, draws, seed",
        combined.serviceMessage());
  }

  @Test
  void oldWasiVersionsRefuseExtendedOptions(@TempDir Path directory)
      throws IOException {
    for (String version : List.of("0.13.9", "v0.9", "v0.14", " v0.14.0-0-gabc ",
        "v0.14.1-rc1", "v0.14.1+build")) {
      try (var connection = openVersionedGuest(directory, version)) {
        assertUnsupportedOption("enableLint", () -> connection.model("test")
            .diagnostics(DiagnosticsOptions.defaults().enabling("rounded-real-literal")));
      }
    }
  }

  @Test
  void devNewerAndPostTagWasiModulesAcceptExplicitOptions(@TempDir Path directory) throws IOException {
    for (String version : List.of("", "dev", "v0.14.2", " V0.15 ", "custom",
        "v0.14.1-514-g898ce04cb9", "v0.13.0-5-gAbC-dirty")) {
      try (var connection = openVersionedGuest(directory, version)) {
        var model = connection.model("test");
        assertEquals(List.of(),
            model.diagnostics(DiagnosticsOptions.defaults().enabling("rounded-real-literal")));
      }
    }
  }

  private static void assertUnsupportedOption(
      String option, org.junit.jupiter.api.function.Executable call) {
    var failure = assertThrows(ServiceException.class, call);
    assertEquals(StatusCode.UNIMPLEMENTED, failure.status());
    assertTrue(failure.serviceMessage().contains(option), failure::getMessage);
  }

  private static Connection openVersionedGuest(Path directory, String version) throws IOException {
    return openHeaderOnlyGuest(directory, '8', Duration.ofSeconds(5), version);
  }

  @Test
  @Timeout(20)
  void discardsAResponseAboveTheConfiguredLimitAndReadsTheNextOne(@TempDir Path directory)
      throws IOException {
    // The guest answers GetServerInfo and two diagnostics calls, padding the first diagnostics reply.
    var module = directory.resolve("one-oversized-reply.wasm");
    Files.write(module, HexFormat.of().parseHex("""
        0061736d01000000010c0260047f7f7f7f017f60000002440216776173695f736e617073686f745f7072657669657731
        0766645f72656164000016776173695f736e617073686f745f70726576696577310866645f7772697465000003030201
        010503010001071302066d656d6f72790200065f737461727400030a51021b000340410041004101412810001a41302d
        000041fd00470d000b0b330010021002410141084101412810011a10021002410141104101412810011a100210024101
        41184101412810011a100210020b0bb302020041000b283000000001000000400000004a0000008a0000006a000000f40000004a00000000
        000000000000000041c0000bfe01436f6e74656e742d4c656e6774683a2035320d0a0d0a7b226a736f6e727063223a22
        322e30222c226964223a312c22726573756c74223a7b2276657273696f6e223a2274657374227d7d436f6e74656e742d
        4c656e6774683a2038340d0a0d0a7b226a736f6e727063223a22322e30222c226964223a322c22726573756c74223a7b
        22646961676e6f7374696373223a5b5d7d7d202020202020202020202020202020202020202020202020202020202020
        2020436f6e74656e742d4c656e6774683a2035320d0a0d0a7b226a736f6e727063223a22322e30222c226964223a332c
        22726573756c74223a7b22646961676e6f7374696373223a5b5d7d7d
        """.replace("\n", "")));
    var options = ConnectionOptions.builder().inProcess(module).maxResponseBytes(64)
        .startupTimeout(Duration.ofSeconds(10)).requestTimeout(Duration.ofSeconds(5)).build();
    try (var connection = Connection.open(options)) {
      var model = connection.model("test");
      var failure = assertThrows(TransportException.class, model::diagnostics);
      assertEquals(StatusCode.RESOURCE_EXHAUSTED, failure.status());
      assertTrue(failure.serviceMessage().contains("64"));
      assertEquals(List.of(), model.diagnostics());
    }
  }

  @Test
  @Timeout(20)
  void surfacesResourceExhaustedOnAnOversizedStartupReply(@TempDir Path directory)
      throws IOException {
    var module = directory.resolve("oversized-startup.wasm");
    Files.write(module, HexFormat.of().parseHex("""
        0061736d01000000010c0260047f7f7f7f017f60000002440216776173695f736e617073686f745f7072657669657731
        0766645f72656164000016776173695f736e617073686f745f70726576696577310866645f7772697465000003030201
        010503010001071302066d656d6f72790200065f737461727400030a51021b000340410041004101412810001a41302d
        000041fd00470d000b0b330010021002410141084101412810011a10021002410141104101412810011a100210024101
        41184101412810011a100210020b0bb302020041000b283000000001000000400000004a0000008a0000006a000000f40000004a00000000
        000000000000000041c0000bfe01436f6e74656e742d4c656e6774683a2035320d0a0d0a7b226a736f6e727063223a22
        322e30222c226964223a312c22726573756c74223a7b2276657273696f6e223a2274657374227d7d436f6e74656e742d
        4c656e6774683a2038340d0a0d0a7b226a736f6e727063223a22322e30222c226964223a322c22726573756c74223a7b
        22646961676e6f7374696373223a5b5d7d7d202020202020202020202020202020202020202020202020202020202020
        2020436f6e74656e742d4c656e6774683a2035320d0a0d0a7b226a736f6e727063223a22322e30222c226964223a332c
        22726573756c74223a7b22646961676e6f7374696373223a5b5d7d7d
        """.replace("\n", "")));
    var options = ConnectionOptions.builder().inProcess(module).maxResponseBytes(1)
        .startupTimeout(Duration.ofSeconds(10)).requestTimeout(Duration.ofSeconds(5)).build();
    var failure = assertThrows(TransportException.class, () -> Connection.open(options));
    assertEquals(StatusCode.RESOURCE_EXHAUSTED, failure.status());
    assertTrue(failure.serviceMessage().contains("1"));
  }

  private static Connection openHeaderOnlyGuest(Path directory, char lastDigit, Duration timeout)
      throws IOException {
    return openHeaderOnlyGuest(directory, lastDigit, timeout, null);
  }

  private static Connection openHeaderOnlyGuest(
      Path directory, char lastDigit, Duration timeout, String version) throws IOException {
    // The WASI guest reads each of two requests through the closing braces of params and envelope.
    // It answers GetServerInfo normally, writes only the next header, then waits on stdin.
    var module = directory.resolve("header-only.wasm");
    String hex = """
        0061736d01000000
        010c0260047f7f7f7f017f600000
        02440216776173695f736e617073686f745f70726576696577310766645f726561640000
        16776173695f736e617073686f745f70726576696577310866645f77726974650000
        03030201010503010001071302066d656d6f72790200065f73746172740003
        0a49021b000340410041004101411810001a41202d000041fd00470d000b0b
        2b0010021002410141084101411810011a10021002410141104101411810011a410041004101411810001a0b
        0b9101030041000b182000000001000000400000004a0000008a0000001d000000
        0041c0000b4a436f6e74656e742d4c656e6774683a2035320d0a0d0a7b226a736f6e727063223a22322e30222c
        226964223a312c22726573756c74223a7b2276657273696f6e223a2274657374227d7d
        00418a010b1d436f6e74656e742d4c656e6774683a203133343231373732
        """.replace("\n", "") + Integer.toHexString(lastDigit) + "0d0a0d0a";
    if (version != null) {
      String info = "{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"version\":\"" + version + "\"}}";
      String start = rpcFrame(info);
      String next = rpcFrame("{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{}}");
      var format = HexFormat.of();
      hex = hex.substring(0, hex.indexOf("0b910103")) + "0b"
          + format.toHexDigits((byte) ((42 + start.length() + next.length()) | 128))
          + "01030041000b18200000000100000040000000"
          + format.toHexDigits((byte) start.length()) + "00000000010000"
          + format.toHexDigits((byte) next.length()) + "0000000041c0000b"
          + format.toHexDigits((byte) start.length())
          + format.formatHex(start.getBytes(StandardCharsets.US_ASCII)) + "004180020b"
          + format.toHexDigits((byte) next.length())
          + format.formatHex(next.getBytes(StandardCharsets.US_ASCII));
    }
    Files.write(module, HexFormat.of().parseHex(hex));
    var connection = Connection.open(ConnectionOptions.builder().inProcess(module)
        .startupTimeout(Duration.ofSeconds(10)).requestTimeout(timeout)
        .maxQueuedWasmCalls(1).build());
    assertEquals(version == null ? "test" : version, connection.capabilities().serviceVersion());
    return connection;
  }

  private static String rpcFrame(String body) {
    return "Content-Length: " + body.length() + "\r\n\r\n" + body;
  }
}
