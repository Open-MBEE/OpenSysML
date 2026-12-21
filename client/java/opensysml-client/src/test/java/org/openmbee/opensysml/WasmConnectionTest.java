package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.junit.jupiter.api.Assumptions.assumeTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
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
      var error = assertThrows(ServiceException.class,
          () -> connection.load(Path.of("missing-wasm-test.sysml")));
      assertEquals(StatusCode.NOT_FOUND, error.status());
    }
    assertThrows(IllegalStateException.class, () -> connection.parse(""));
  }

  @Test
  void rejectsAnExplicitServiceAlongsideTheEngine() {
    assertThrows(IllegalArgumentException.class, () -> ConnectionOptions.builder()
        .service("localhost", 1).inProcess(Path.of("engine.wasm")).build());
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
}
