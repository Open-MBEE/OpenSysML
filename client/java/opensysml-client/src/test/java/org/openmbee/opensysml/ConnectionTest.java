package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import com.sun.net.httpserver.HttpsConfigurator;
import com.sun.net.httpserver.HttpsServer;
import java.net.InetSocketAddress;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.KeyStore;
import java.time.Duration;
import java.util.Optional;
import java.util.concurrent.TimeUnit;
import javax.net.ssl.KeyManagerFactory;
import javax.net.ssl.SSLContext;
import javax.net.ssl.TrustManagerFactory;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.openmbee.opensysml.proto.ServerInfoResponse;

class ConnectionTest {

  @Test
  void anExplicitHttpsEndpointTakesPrecedenceOverTheEnvironment() {
    URI url = URI.create("https://sysml.example.com:9443");
    assertEquals(
        Optional.of(url.toString()),
        Connection.externalAddress(
            ConnectionOptions.builder().service(url).build(), name -> "localhost:1234"));
    assertEquals(
        Optional.of(url.toString()),
        Connection.externalAddress(ConnectionOptions.defaults(), name -> url.toString()));
  }

  @Test
  void anEndpointCannotContainCredentialsOrRequestComponents() {
    for (String url :
        new String[] {
          "ftp://sysml.example.com", "https://user@sysml.example.com",
          "https://sysml.example.com/path", "https://sysml.example.com?query",
          "https://sysml.example.com#fragment", "https://sysml.example.com:65536"
        }) {
      URI origin = URI.create(url);
      var builder = ConnectionOptions.builder();
      assertThrows(IllegalArgumentException.class, () -> builder.service(origin));
    }
  }

  @Test
  void connectsToATrustedHttpsService(@TempDir Path directory) throws Exception {
    Path storeFile = directory.resolve("test.p12");
    String keytool = Path.of(System.getProperty("java.home"), "bin", "keytool").toString();
    Path output = directory.resolve("keytool.log");
    Process generator =
        new ProcessBuilder(
                keytool, "-genkeypair", "-keyalg", "RSA", "-dname", "CN=localhost",
                "-ext", "SAN=dns:localhost", "-alias", "server", "-storetype", "PKCS12",
                "-keystore", storeFile.toString(), "-storepass", "test-only", "-validity", "1")
            .redirectErrorStream(true)
            .redirectOutput(output.toFile())
            .start();
    try {
      if (!generator.waitFor(30, TimeUnit.SECONDS)) {
        throw new AssertionError("keytool did not finish");
      }
      assertEquals(0, generator.exitValue(), Files.readString(output));
    } finally {
      generator.destroyForcibly();
    }
    char[] password = "test-only".toCharArray();
    KeyStore store = KeyStore.getInstance(storeFile.toFile(), password);
    KeyManagerFactory keys = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm());
    keys.init(store, password);
    TrustManagerFactory trust =
        TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
    trust.init(store);
    SSLContext serverContext = SSLContext.getInstance("TLS");
    serverContext.init(keys.getKeyManagers(), null, null);
    SSLContext clientContext = SSLContext.getInstance("TLS");
    clientContext.init(null, trust.getTrustManagers(), null);
    SSLContext oldDefault = SSLContext.getDefault();
    HttpsServer server = HttpsServer.create(new InetSocketAddress("localhost", 0), 0);
    try {
      server.setHttpsConfigurator(new HttpsConfigurator(serverContext));
      server.createContext(
          "/sysml.SysMLService/GetServerInfo",
          exchange -> {
            try (exchange) {
              exchange.getRequestBody().readAllBytes();
              byte[] body = ServerInfoResponse.newBuilder().setVersion("tls-test").build().toByteArray();
              exchange.getResponseHeaders().set("Content-Type", "application/proto");
              exchange.sendResponseHeaders(200, body.length);
              exchange.getResponseBody().write(body);
            }
          });
      server.start();
      SSLContext.setDefault(clientContext);
      ConnectionOptions options =
          ConnectionOptions.builder()
              .service(URI.create("https://localhost:" + server.getAddress().getPort()))
              .requestTimeout(Duration.ofSeconds(5))
              .build();
      try (Connection connection = Connection.open(options)) {
        assertEquals("tls-test", connection.capabilities().serviceVersion());
      }
    } finally {
      SSLContext.setDefault(oldDefault);
      server.stop(0);
    }
  }

  @Test
  void builtAgainstDefaultDoesNotRequireAServiceVersion() {
    assertEquals(
        Optional.empty(),
        Connection.requiredRelease(ConnectionOptions.defaults(), name -> null));
  }

  @Test
  void anEnvironmentReleaseIsStillRequired() {
    assertEquals(
        Optional.of("v0.3.0"),
        Connection.requiredRelease(
            ConnectionOptions.defaults(),
            name -> ConnectionOptions.VERSION_ENV.equals(name) ? " v0.3.0 " : null));
  }
}
