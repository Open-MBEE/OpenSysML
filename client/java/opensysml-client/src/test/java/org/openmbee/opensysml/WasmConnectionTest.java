package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.junit.jupiter.api.Assumptions.assumeTrue;

import java.io.IOException;
import java.net.http.HttpClient;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeoutException;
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
    }
  }

  @Test
  @Timeout(20)
  void refusesOptionsTheWasiFrontendCannotHonor(@TempDir Path directory) throws IOException {
    try (var connection = openHeaderOnlyGuest(directory, '9', Duration.ofSeconds(5))) {
      var model = connection.model("test");
      var defaults = ExecutionOptions.defaults();
      var executions = Map.of("clock_step", defaults.withClockStep(4),
          "draws", defaults.withDraws("min"), "seed", defaults.withSeed(0));
      for (var entry : executions.entrySet()) {
        assertUnsupportedOption(entry.getKey(),
            () -> model.executeAction("Demo::Action", Map.of(), entry.getValue()));
        assertUnsupportedOption(entry.getKey(),
            () -> model.executeState("Demo::State", List.of(), entry.getValue()));
      }
      assertUnsupportedOption("disable_lint",
          () -> model.diagnostics(DiagnosticsOptions.defaults().disabling("undeclared-signal")));
      assertUnsupportedOption("enable_lint",
          () -> model.diagnostics(DiagnosticsOptions.defaults().enabling("rounded-real-literal")));
    }
  }

  private static void assertUnsupportedOption(
      String option, org.junit.jupiter.api.function.Executable call) {
    var failure = assertThrows(ServiceException.class, call);
    assertEquals(StatusCode.UNIMPLEMENTED, failure.status());
    assertTrue(failure.serviceMessage().contains(option), failure::getMessage);
  }

  @Test
  @Timeout(20)
  void rejectsAResponseAboveTheConfiguredLimitBeforeReadingItsBody(@TempDir Path directory)
      throws IOException {
    try (var connection = openHeaderOnlyGuest(directory, '8', Duration.ofSeconds(5), 64)) {
      var failure = assertThrows(TransportException.class, () -> connection.parse("test"));
      assertEquals(StatusCode.RESOURCE_EXHAUSTED, failure.status());
      assertTrue(failure.serviceMessage().contains("64"));
    }
  }

  private static Connection openHeaderOnlyGuest(Path directory, char lastDigit, Duration timeout)
      throws IOException {
    return openHeaderOnlyGuest(directory, lastDigit, timeout,
        ConnectionOptions.DEFAULT_MAX_RESPONSE_BYTES);
  }

  private static Connection openHeaderOnlyGuest(
      Path directory, char lastDigit, Duration timeout, int maxResponseBytes) throws IOException {
    // The WASI guest reads each of two requests through the closing braces of params and envelope.
    // It answers GetServerInfo normally, writes only the next header, then waits on stdin.
    var module = directory.resolve("header-only.wasm");
    Files.write(module, HexFormat.of().parseHex("""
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
        """.replace("\n", "") + Integer.toHexString(lastDigit) + "0d0a0d0a"));
    var connection = Connection.open(ConnectionOptions.builder().inProcess(module)
        .startupTimeout(Duration.ofSeconds(10)).requestTimeout(timeout)
        .maxResponseBytes(maxResponseBytes).build());
    assertEquals("test", connection.capabilities().serviceVersion());
    return connection;
  }
}
