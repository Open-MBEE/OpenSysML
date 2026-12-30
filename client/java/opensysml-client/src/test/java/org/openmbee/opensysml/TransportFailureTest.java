package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpHandler;
import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.Authenticator;
import java.net.InetSocketAddress;
import java.net.Proxy;
import java.net.ProxySelector;
import java.net.ServerSocket;
import java.net.SocketAddress;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpConnectTimeoutException;
import java.net.http.HttpTimeoutException;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.Base64;
import java.util.List;
import java.util.Optional;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.Test;

/** What a caller is told when the answer is not the service's: a stall, a refusal, or a body. */
class TransportFailureTest {

  @Test
  void refusesBearerAuthenticationOverProxiedLoopbackHttp() throws Exception {
    var requests = new AtomicInteger();
    try (Stub proxy = Stub.serving(exchange -> {
      requests.incrementAndGet();
      drain(exchange);
      respond(exchange, 200, "application/json", "{\"version\":\"proxy\"}");
    })) {
      var client = HttpClient.newBuilder()
          .proxy(ProxySelector.of(new InetSocketAddress("127.0.0.1", proxy.port()))).build();
      var options = ConnectionOptions.builder().service("127.0.0.1", 1)
          .encoding(Encoding.JSON).token("test-only").httpClient(client);
      var guarded = options.build();
      var refused = assertThrows(ServiceException.class, () -> Connection.open(guarded));
      assertEquals(StatusCode.INVALID_ARGUMENT, refused.status());
      assertEquals(0, requests.get());
      try (Connection allowed = Connection.open(options.allowInsecureTokenTransport(true).build())) {
        assertEquals("proxy", allowed.capabilities().serviceVersion());
      }
      try (Connection direct = Connection.open(options.allowInsecureTokenTransport(false)
          .service("127.0.0.1", proxy.port())
          .httpClient(HttpClient.newBuilder().proxy(HttpClient.Builder.NO_PROXY).build()).build())) {
        assertEquals("proxy", direct.capabilities().serviceVersion());
      }
    }
  }

  @Test
  void rejectsAProxyForBearerAuthenticationOnAnAutoStartedService() {
    var client = HttpClient.newBuilder().proxy(ProxySelector.of(
        new InetSocketAddress("127.0.0.1", 1))).build();
    var options = ServiceBinary.options().token("test-only").httpClient(client).build();
    var refused = assertThrows(ServiceException.class, () -> Connection.open(options));
    assertEquals(StatusCode.INVALID_ARGUMENT, refused.status(), refused.getMessage());
  }

  @Test
  void rejectsAnInjectedAuthenticatorThatWouldSuppressTheBearerHeader() throws Exception {
    try (Stub stub = Stub.serving(exchange -> {
      drain(exchange);
      if ("Bearer test-only".equals(exchange.getRequestHeaders().getFirst("Authorization"))) {
        respond(exchange, 200, "application/json", "{\"version\":\"test\"}");
      } else {
        respond(exchange, 401, "application/json", "{\"code\":\"unauthenticated\",\"message\":\"missing bearer header\"}");
      }
    })) {
      var client = HttpClient.newBuilder().proxy(HttpClient.Builder.NO_PROXY)
          .authenticator(new Authenticator() {}).build();
      var options = ConnectionOptions.builder().service("127.0.0.1", stub.port())
          .encoding(Encoding.JSON).httpClient(client).token("test-only").build();
      var refused = assertThrows(ServiceException.class, () -> Connection.open(options));
      assertEquals(StatusCode.INVALID_ARGUMENT, refused.status(), refused.getMessage());
      assertTrue(refused.getMessage().contains("Authenticator"));
    }
  }

  @Test
  void aConnectionSetupTimeoutIsUnavailableRatherThanADeadline() throws Exception {
    try (var listener = new ServerSocket()) {
      listener.bind(new InetSocketAddress("127.0.0.1", 0));
      var client = HttpClient.newBuilder().proxy(HttpClient.Builder.NO_PROXY)
          .connectTimeout(Duration.ofMillis(250)).build();
      var options = ConnectionOptions.builder()
          .service(URI.create("https://127.0.0.1:" + listener.getLocalPort()))
          .httpClient(client).requestTimeout(Duration.ofSeconds(3)).build();
      var failure = assertThrows(TransportException.class, () -> Connection.open(options));
      assertEquals(StatusCode.UNAVAILABLE, failure.status(), failure.getMessage());
      assertInstanceOf(HttpConnectTimeoutException.class, failure.getCause());
      assertFalse(failure.getMessage().contains("did not answer within"), failure.getMessage());
    }
  }

  @Test
  void aSlowProxySelectorRespectsTheCallDeadline() throws Exception {
    try (Stub stub = Stub.serving(exchange -> {
      drain(exchange);
      respond(exchange, 200, "application/json", "{\"version\":\"test\"}");
    })) {
      var slowProxy = new ProxySelector() {
        @Override
        public List<Proxy> select(URI uri) {
          stall(Duration.ofMillis(1500));
          return List.of(Proxy.NO_PROXY);
        }

        @Override
        public void connectFailed(URI uri, SocketAddress address, IOException failure) {
          // The test reads the failure from the call, not from the selector.
        }
      };
      var client = HttpClient.newBuilder().proxy(slowProxy).build();
      var options = ConnectionOptions.builder().service("127.0.0.1", stub.port())
          .encoding(Encoding.JSON).httpClient(client)
          .requestTimeout(Duration.ofMillis(200)).build();
      long started = System.nanoTime();
      var failure = assertThrows(TransportException.class, () -> Connection.open(options));
      long elapsedMillis = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - started);
      assertEquals(StatusCode.DEADLINE_EXCEEDED, failure.status(), failure.getMessage());
      assertTrue(elapsedMillis < 1000, "expected deadline near 200ms, took " + elapsedMillis + "ms");
    }
  }

  @Test
  void theCallDeadlineIncludesWaitingForTheHttpExecutor() throws Exception {
    try (Stub stub = Stub.serving(exchange -> {
      drain(exchange);
      respond(exchange, 200, "application/json", "{\"version\":\"test\"}");
    })) {
      var executor = Executors.newSingleThreadExecutor();
      try {
        var client = HttpClient.newBuilder().executor(executor).build();
        var options = ConnectionOptions.builder().service("127.0.0.1", stub.port())
            .encoding(Encoding.JSON).httpClient(client)
            .requestTimeout(Duration.ofMillis(250)).build();
        var opening = executor.submit(
            () -> assertThrows(TransportException.class, () -> Connection.open(options)));
        var failure = opening.get(3, TimeUnit.SECONDS);
        assertEquals(StatusCode.DEADLINE_EXCEEDED, failure.status(), failure.getMessage());
        assertInstanceOf(HttpTimeoutException.class, failure.getCause());
      } finally {
        executor.shutdownNow();
      }
    }
  }

  @Test
  void anAlreadyInterruptedCallDoesNotDispatch() {
    var selections = new AtomicInteger();
    var proxy = new ProxySelector() {
      @Override
      public List<Proxy> select(URI uri) {
        selections.incrementAndGet();
        return List.of(Proxy.NO_PROXY);
      }

      @Override
      public void connectFailed(URI uri, SocketAddress address, IOException failure) {
          // The test reads the failure from the call, not from the selector.
        }
    };
    var client = HttpClient.newBuilder().proxy(proxy).build();
    var options = ConnectionOptions.builder().service("127.0.0.1", 1).httpClient(client).build();
    Thread.currentThread().interrupt();
    try {
      var failure = assertThrows(TransportException.class, () -> Connection.open(options));
      assertInstanceOf(InterruptedException.class, failure.getCause());
      assertTrue(Thread.currentThread().isInterrupted());
      assertEquals(0, selections.get());
    } finally {
      Thread.interrupted();
    }
  }

  @Test
  void theCallDeadlineIncludesTheResponseBody() throws Exception {
    String body = "{\"version\":\"slow\"}";
    try (Stub stub = Stub.serving(exchange -> {
      drain(exchange);
      exchange.getResponseHeaders().set("Content-Type", "application/json");
      exchange.sendResponseHeaders(200, 0);
      try (OutputStream stream = exchange.getResponseBody()) {
        stream.write('{');
        stream.flush();
        stall(Duration.ofSeconds(2));
        stream.write(body.substring(1).getBytes(StandardCharsets.UTF_8));
      }
    })) {
      var options = ConnectionOptions.builder().service("127.0.0.1", stub.port())
          .encoding(Encoding.JSON).requestTimeout(Duration.ofSeconds(1)).build();
      var refused = assertThrows(TransportException.class, () -> Connection.open(options));
      assertEquals(StatusCode.DEADLINE_EXCEEDED, refused.status());
    }
  }

  @Test
  void boundsFixedAndChunkedResponsesWithoutRejectingTheExactLimit() throws Exception {
    String body = "{\"version\":\"test\"}";
    for (long length : new long[] {body.length(), 0}) {
      try (Stub stub = Stub.serving(exchange -> {
        drain(exchange);
        exchange.getResponseHeaders().set("Content-Type", "application/json");
        exchange.sendResponseHeaders(200, length);
        try (var stream = exchange.getResponseBody()) {
          stream.write(body.getBytes(StandardCharsets.UTF_8));
        }
      })) {
        var options = ConnectionOptions.builder()
            .service("127.0.0.1", stub.port()).encoding(Encoding.JSON);
        var tooSmall = options.maxResponseBytes(body.length() - 1).build();
        var failed = assertThrows(TransportException.class, () -> Connection.open(tooSmall));
        assertEquals(StatusCode.RESOURCE_EXHAUSTED, failed.status());
        try (Connection exact = Connection.open(options.maxResponseBytes(body.length()).build());
            Connection defaults = Connection.open(options.maxResponseBytes(0).build())) {
          assertEquals("test", exact.capabilities().serviceVersion());
          assertEquals("test", defaults.capabilities().serviceVersion());
        }
      }
    }
  }

  @Test
  void usesTheInjectedHttpClientAndLeavesItsExecutorRunning() throws Exception {
    var calls = new AtomicInteger();
    var executor = Executors.newSingleThreadExecutor();
    var client = HttpClient.newBuilder().executor(task -> {
      calls.incrementAndGet();
      executor.execute(task);
    }).build();
    try (Stub stub = Stub.serving(exchange -> {
      drain(exchange);
      respond(exchange, 200, "application/json", "{\"version\":\"test\"}");
    })) {
      var options = ConnectionOptions.builder().service("127.0.0.1", stub.port())
          .encoding(Encoding.JSON).httpClient(client).build();
      try (Connection connection = Connection.open(options)) {
        assertEquals("test", connection.capabilities().serviceVersion());
        assertTrue(calls.get() > 0);
      }
      assertEquals(42, executor.submit(() -> 42).get(5, TimeUnit.SECONDS));
    } finally {
      executor.shutdownNow();
    }
  }

  @Test
  void refusesARedirectingClientWhenTheTokenGuardIsEnabled() {
    var options = ConnectionOptions.builder().service("localhost", 1).token("test-only")
        .httpClient(HttpClient.newBuilder().followRedirects(HttpClient.Redirect.NORMAL).build())
        .build();
    var refused = assertThrows(ServiceException.class, () -> Connection.open(options));
    assertEquals(StatusCode.INVALID_ARGUMENT, refused.status());
    assertTrue(refused.getMessage().contains("Redirect.NEVER"));
  }

  @Test
  void refusesRemoteCleartextTokensBeforeDispatchUnlessExplicitlyAllowed() {
    var options = ConnectionOptions.builder().service("192.0.2.1", 80).token("test-only");
    var remote = options.build();
    var refused = assertThrows(ServiceException.class, () -> Connection.open(remote));
    assertEquals(StatusCode.INVALID_ARGUMENT, refused.status());
    assertTrue(refused.getMessage().contains("allowInsecureTokenTransport"));
    for (String address : new String[] {
        "http://LOCALHOST:80", "http://127.0.0.2:80", "http://[::1]:80",
        "http://[::ffff:127.0.0.1]:80", "https://192.0.2.1"}) {
      assertDoesNotThrow(
          () -> Connection.requireSafeTokenTransport(address, options.build(), Optional.of("test-only")));
    }
    assertDoesNotThrow(() -> Connection.requireSafeTokenTransport(
        "http://192.0.2.1", options.allowInsecureTokenTransport(true).build(), Optional.of("test-only")));
    assertDoesNotThrow(() -> Connection.requireSafeTokenTransport(
        "http://192.0.2.1", options.allowInsecureTokenTransport(false).build(), Optional.empty()));
  }

  @Test
  void aCallThatOutlivesItsTimeoutIsADeadlineRatherThanAnUnreachableService() throws Exception {
    // A service that is reached and answers nothing must not look like one that is down: a caller
    // retrying UNAVAILABLE would repeat a call the service may still be running.
    try (Stub stalling =
        Stub.serving(
            exchange -> {
              drain(exchange);
              stall(Duration.ofSeconds(30));
            })) {
      ConnectionOptions options =
          ConnectionOptions.builder()
              .service("127.0.0.1", stalling.port())
              .requestTimeout(Duration.ofMillis(300))
              .build();
      TransportException failed =
          assertThrows(TransportException.class, () -> Connection.open(options));
      assertEquals(StatusCode.DEADLINE_EXCEEDED, failed.status());
      assertInstanceOf(HttpTimeoutException.class, failed.getCause());
      assertTrue(failed.getMessage().contains("did not answer"), failed.getMessage());
    }
  }

  @Test
  void aConnectErrorBodyNamesTheStatusTheCallerSees() throws Exception {
    try (Stub refusing =
        Stub.serving(
            exchange -> {
              drain(exchange);
              respond(
                  exchange,
                  404,
                  "application/json",
                  "{\"code\":\"not_found\",\"message\":\"no such model\"}");
            })) {
      ConnectionOptions options =
          ConnectionOptions.builder().service("127.0.0.1", refusing.port()).build();
      ServiceException refused = assertThrows(ServiceException.class, () -> Connection.open(options));
      assertEquals(StatusCode.NOT_FOUND, refused.status(), "the body's code outranks the HTTP status");
      assertTrue(refused.getMessage().contains("no such model"), refused.getMessage());
    }
  }

  @Test
  void anAnswerThatIsNotTheServicesIsATransportFailureRatherThanACorruptModel() throws Exception {
    try (Stub babbling =
        Stub.serving(
            exchange -> {
              drain(exchange);
              respond(exchange, 200, "text/html", "<html>a proxy answered</html>");
            })) {
      ConnectionOptions options =
          ConnectionOptions.builder().service("127.0.0.1", babbling.port()).build();
      TransportException failed =
          assertThrows(TransportException.class, () -> Connection.open(options));
      assertEquals(StatusCode.UNAVAILABLE, failed.status());
      assertTrue(failed.getMessage().contains("could not be decoded"), failed.getMessage());
    }
  }

  @Test
  void aQueryOutcomeDetailBecomesATypedException() throws Exception {
    // The detail is the wire message in base64, which Connect writes without padding; a null, a
    // detail of another type or one that will not decode beside it is not the outcome.
    org.openmbee.opensysml.proto.QueryOutcome outcome =
        org.openmbee.opensysml.proto.QueryOutcome.newBuilder()
            .setKind("pathError")
            .setStep("Feature(mass)")
            .addFailures(
                org.openmbee.opensysml.proto.QueryFailure.newBuilder()
                    .setStep("Feature(mass)")
                    .setExpected("a feature named mass on the element")
                    .setFrontier(
                        org.openmbee.opensysml.proto.QueryFrontier.newBuilder()
                            .setAt("Lander::lander::cabinEngine")
                            .addFeatures(
                                org.openmbee.opensysml.proto.QueryFrontierFeature.newBuilder()
                                    .setName("length")
                                    .setType("LengthValue"))
                            .addKinds("connect")
                            .setNearest("length")))
            .build();
    String value = Base64.getEncoder().withoutPadding().encodeToString(outcome.toByteArray());
    String body =
        "{\"code\":\"failed_precondition\",\"message\":\"query reads feature mass\","
            + "\"details\":[null,{\"type\":\"google.protobuf.Empty\",\"value\":\"\"},"
            + "{\"type\":\"sysml.QueryOutcome\",\"value\":\"!!\"},"
            + "{\"type\":\"sysml.QueryOutcome\",\"value\":\""
            + value
            + "\"}]}";
    try (Stub refusing =
        Stub.serving(
            exchange -> {
              drain(exchange);
              respond(exchange, 412, "application/json", body);
            })) {
      ConnectionOptions options =
          ConnectionOptions.builder().service("127.0.0.1", refusing.port()).build();
      QueryOutcomeException refused =
          assertThrows(QueryOutcomeException.class, () -> Connection.open(options));
      assertEquals(StatusCode.FAILED_PRECONDITION, refused.status());
      assertTrue(refused.serviceMessage().endsWith("query reads feature mass"), refused.getMessage());
      assertEquals(
          new QueryOutcome(
              "pathError",
              "Feature(mass)",
              List.of(
                  new QueryOutcome.Failure(
                      "Feature(mass)",
                      "a feature named mass on the element",
                      new QueryOutcome.Frontier(
                          "Lander::lander::cabinEngine",
                          List.of(),
                          List.of(new QueryOutcome.Frontier.Feature("length", "LengthValue")),
                          List.of("connect"),
                          "length"))),
              List.of(),
              List.of()),
          refused.outcome());
      QueryOutcome.Frontier frontier = refused.outcome().failures().get(0).frontier();
      assertEquals(
          1, refused.outcome().failuresTotal(), "a detail without totals holds whole lists");
      assertEquals(
          List.of(0, 1, 1),
          List.of(frontier.membersTotal(), frontier.featuresTotal(), frontier.kindsTotal()));
    }
  }

  @Test
  void aBoundedOutcomeDetailCarriesTheTotalsBesideItsLists() throws Exception {
    // The service cuts each list to fit a status trailer and counts what it cut from.
    org.openmbee.opensysml.proto.QueryOutcome outcome =
        org.openmbee.opensysml.proto.QueryOutcome.newBuilder()
            .setKind("modelError")
            .setStep("Named(Fleet::truck)")
            .addFindings(
                org.openmbee.opensysml.proto.QueryFinding.newBuilder()
                    .setStep("Named(Fleet::truck)")
                    .setElement("Fleet")
                    .setConstraint("ambiguousName")
                    .setObserved("Fleet::truck (declared 12 times)"))
            .setFindingsTotal(12)
            .addPathFailures(
                org.openmbee.opensysml.proto.QueryFailure.newBuilder()
                    .setStep("Related(haul)")
                    .setExpected("a relationship kind of the metamodel")
                    .setFrontier(
                        org.openmbee.opensysml.proto.QueryFrontier.newBuilder()
                            .setAt("Fleet::truck")
                            .addMembers(
                                org.openmbee.opensysml.proto.QueryFrontierMember.newBuilder()
                                    .setName("cab")
                                    .setMetaclass("PartUsage"))
                            .setMembersTotal(23)
                            .addFeatures(
                                org.openmbee.opensysml.proto.QueryFrontierFeature.newBuilder()
                                    .setName("mass")
                                    .setType("MassValue"))
                            .setFeaturesTotal(301)
                            .addKinds("connect")
                            .addKinds("satisfy")
                            .setKindsTotal(9)))
            .setPathFailuresTotal(40)
            .build();
    String value = Base64.getEncoder().withoutPadding().encodeToString(outcome.toByteArray());
    String body =
        "{\"code\":\"failed_precondition\",\"message\":\"query names 12 elements\","
            + "\"details\":[{\"type\":\"sysml.QueryOutcome\",\"value\":\""
            + value
            + "\"}]}";
    try (Stub refusing =
        Stub.serving(
            exchange -> {
              drain(exchange);
              respond(exchange, 412, "application/json", body);
            })) {
      ConnectionOptions options =
          ConnectionOptions.builder().service("127.0.0.1", refusing.port()).build();
      QueryOutcome decoded =
          assertThrows(QueryOutcomeException.class, () -> Connection.open(options)).outcome();
      assertEquals(0, decoded.failuresTotal());
      assertEquals(12, decoded.findingsTotal());
      assertEquals(1, decoded.findings().size());
      assertEquals(40, decoded.pathFailuresTotal());
      assertEquals(
          List.of(
              new QueryOutcome.Failure(
                  "Related(haul)",
                  "a relationship kind of the metamodel",
                  new QueryOutcome.Frontier(
                      "Fleet::truck",
                      List.of(new QueryOutcome.Frontier.Member("cab", "PartUsage")),
                      List.of(new QueryOutcome.Frontier.Feature("mass", "MassValue")),
                      List.of("connect", "satisfy"),
                      "",
                      23,
                      301,
                      9))),
          decoded.pathFailures());
    }
  }

  @Test
  void anOutcomeDetailThatWillNotDecodeLeavesTheStatusToTheCaller() throws Exception {
    // The status is the service's answer; a detail this client cannot read does not hide it, and
    // an empty one is not an outcome either: it has no kind.
    String body =
        "{\"code\":\"failed_precondition\",\"message\":\"query reads feature mass\","
            + "\"details\":[{\"type\":\"sysml.QueryOutcome\",\"value\":\"\"},"
            + "{\"type\":\"sysml.QueryOutcome\",\"value\":\"!!\"}]}";
    try (Stub refusing =
        Stub.serving(
            exchange -> {
              drain(exchange);
              respond(exchange, 412, "application/json", body);
            })) {
      ConnectionOptions options =
          ConnectionOptions.builder().service("127.0.0.1", refusing.port()).build();
      ServiceException refused = assertThrows(ServiceException.class, () -> Connection.open(options));
      assertEquals(ServiceException.class, refused.getClass());
      assertEquals(StatusCode.FAILED_PRECONDITION, refused.status());
      assertTrue(refused.getMessage().contains("query reads feature mass"), refused.getMessage());
    }
  }

  private static void drain(HttpExchange exchange) throws IOException {
    try (InputStream body = exchange.getRequestBody()) {
      body.readAllBytes();
    }
  }

  private static void respond(HttpExchange exchange, int status, String contentType, String body)
      throws IOException {
    byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
    exchange.getResponseHeaders().add("Content-Type", contentType);
    exchange.sendResponseHeaders(status, bytes.length);
    try (OutputStream out = exchange.getResponseBody()) {
      out.write(bytes);
    }
  }

  /** Holds the exchange open without answering, as a hung service does. */
  private static void stall(Duration duration) {
    try {
      new CountDownLatch(1).await(duration.toMillis(), TimeUnit.MILLISECONDS);
    } catch (InterruptedException e) {
      Thread.currentThread().interrupt();
    }
  }

  /** An HTTP server standing in for the service, answering whatever a test needs it to. */
  private static final class Stub implements AutoCloseable {

    private final HttpServer server;

    private Stub(HttpServer server) {
      this.server = server;
    }

    static Stub serving(HttpHandler handler) throws IOException {
      HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
      server.createContext("/", handler);
      server.start();
      return new Stub(server);
    }

    int port() {
      return server.getAddress().getPort();
    }

    @Override
    public void close() {
      server.stop(0);
    }
  }
}
