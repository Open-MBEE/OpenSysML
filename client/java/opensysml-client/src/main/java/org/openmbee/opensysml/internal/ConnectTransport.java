package org.openmbee.opensysml.internal;

import com.google.protobuf.InvalidProtocolBufferException;
import com.google.protobuf.Message;
import org.openmbee.opensysml.ConnectionOptions;
import org.openmbee.opensysml.Encoding;
import org.openmbee.opensysml.ModelFileNotFoundException;
import org.openmbee.opensysml.ModelNotFoundException;
import org.openmbee.opensysml.QueryOutcome;
import org.openmbee.opensysml.QueryOutcomeException;
import org.openmbee.opensysml.StatusCode;
import org.openmbee.opensysml.ServiceException;
import org.openmbee.opensysml.StaleInstanceException;
import org.openmbee.opensysml.TransportException;
import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpConnectTimeoutException;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.net.http.HttpTimeoutException;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.Base64;
import java.util.List;
import java.util.Locale;
import java.util.Objects;
import java.util.Optional;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CompletionException;
import java.util.concurrent.CompletionStage;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Flow;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Unary calls over the Connect protocol: a POST to {@code /sysml.SysMLService/<Method>} carrying a
 * protobuf (or JSON) body.
 *
 * <p>Built on {@code java.net.http}, so the client needs no HTTP stack of its own and no Netty:
 * nothing here can conflict with a host application's own transitive gRPC or Netty version.
 */
public final class ConnectTransport implements RpcTransport {

  private static final String SERVICE = "sysml.SysMLService";
  private static final String HTTP_SCHEME = "http://";
  private static final ExecutorService DISPATCH =
      Executors.newCachedThreadPool(
          runnable -> {
            Thread thread = new Thread(runnable, "opensysml-http-dispatch");
            thread.setDaemon(true);
            return thread;
          });

  private final String baseUrl;
  private final Encoding encoding;
  private final Duration requestTimeout;
  private final Optional<String> token;
  private final int maxResponseBytes;
  private final ExecutorService executor;
  private final HttpClient http;

  /**
   * Opens a transport against a listening service.
   *
   * @param address the service's {@code host:port} or HTTP(S) origin
   * @param encoding body encoding to send and accept
   * @param requestTimeout how long one call may take
   * @param token the bearer token every call carries, if the service requires one
   */
  public ConnectTransport(
      String address, Encoding encoding, Duration requestTimeout, Optional<String> token) {
    this(address, ConnectionOptions.builder().encoding(encoding).requestTimeout(requestTimeout).build(),
        token);
  }

  /** Opens a transport using the connection's HTTP configuration. */
  public ConnectTransport(String address, ConnectionOptions options, Optional<String> token) {
    this.baseUrl = baseUrl(address);
    this.encoding = options.encoding();
    this.requestTimeout = options.requestTimeout();
    this.token = Objects.requireNonNull(token, "token");
    this.maxResponseBytes = options.maxResponseBytes();
    if (encoding == Encoding.JSON) {
      JsonBodies.requireOnClasspath();
    }
    if (options.httpClient().isPresent()) {
      this.http = options.httpClient().orElseThrow();
      this.executor = null;
      return;
    }
    // Daemon threads of our own, so an unloaded classloader leaves nothing running
    // and a JVM shutdown is never held up by the client.
    this.executor =
        Executors.newCachedThreadPool(
            runnable -> {
              Thread thread = new Thread(runnable, "opensysml-http");
              thread.setDaemon(true);
              return thread;
            });
    HttpClient.Builder builder =
        HttpClient.newBuilder()
            .executor(executor)
            .connectTimeout(requestTimeout)
            .version(HttpClient.Version.HTTP_1_1);
    if (token.isPresent() && !options.allowInsecureTokenTransport() && baseUrl.startsWith(HTTP_SCHEME)) {
      builder.proxy(HttpClient.Builder.NO_PROXY);
    }
    this.http = builder.build();
  }

  /** Returns the HTTP base URL for an origin or a bare service address. */
  public static String baseUrl(String address) {
    Objects.requireNonNull(address, "address");
    return address.startsWith("https://") || address.startsWith(HTTP_SCHEME)
        ? address
        : HTTP_SCHEME + address;
  }

  /**
   * Calls one method of the service.
   *
   * @param <T> the response message type
   * @param method bare method name ({@code "Evaluate"})
   * @param request the request message
   * @param responseDefault default instance of the response message
   * @return the answer
   * @throws ServiceException if the call was refused
   * @throws TransportException if the service could not be reached, the call outlived its timeout,
   *     or the answer was unreadable
   */
  public <T extends Message> T call(String method, Message request, T responseDefault) {
    Objects.requireNonNull(method, "method");
    Objects.requireNonNull(request, "request");
    Objects.requireNonNull(responseDefault, "responseDefault");

    byte[] body =
        encoding == Encoding.JSON
            ? JsonBodies.serialize(request).getBytes(StandardCharsets.UTF_8)
            : request.toByteArray();
    HttpRequest.Builder builder =
        HttpRequest.newBuilder(URI.create(baseUrl + "/" + SERVICE + "/" + method));
    token.ifPresent(value -> builder.header("Authorization", "Bearer " + value));
    HttpRequest httpRequest =
        builder
            .timeout(requestTimeout)
            .header("Content-Type", encoding.contentType())
            .header("Connect-Protocol-Version", "1")
            .POST(HttpRequest.BodyPublishers.ofByteArray(body))
            .build();

    long timeoutNanos = requestTimeout.compareTo(Duration.ofNanos(Long.MAX_VALUE)) > 0
        ? Long.MAX_VALUE
        : requestTimeout.toNanos();
    if (Thread.currentThread().isInterrupted()) {
      throw interrupted(method, new InterruptedException());
    }
    long started = System.nanoTime();
    ExecutorService dispatcher = executor != null ? executor : DISPATCH;
    AtomicBoolean abandoned = new AtomicBoolean();
    AtomicReference<CompletableFuture<HttpResponse<byte[]>>> exchange = new AtomicReference<>();
    Future<CompletableFuture<HttpResponse<byte[]>>> dispatch = dispatcher.submit(() -> {
      CompletableFuture<HttpResponse<byte[]>> pending =
          http.sendAsync(httpRequest, info -> new BoundedBody(maxResponseBytes));
      exchange.set(pending);
      if (abandoned.get()) {
        pending.cancel(true);
      }
      return pending;
    });
    HttpResponse<byte[]> response;
    try {
      var pending = dispatch.get(remainingNanos(started, timeoutNanos), TimeUnit.NANOSECONDS);
      response = pending.get(remainingNanos(started, timeoutNanos), TimeUnit.NANOSECONDS);
    } catch (TimeoutException | InterruptedException e) {
      abandoned.set(true);
      dispatch.cancel(true);
      var pending = exchange.get();
      if (pending != null) {
        pending.cancel(true);
      }
      if (e instanceof InterruptedException interruption) {
        Thread.currentThread().interrupt();
        throw interrupted(method, interruption);
      }
      throw deadline(method, new HttpTimeoutException("response did not complete in time"));
    } catch (ExecutionException e) {
      Throwable cause = e.getCause();
      if (cause instanceof CompletionException && cause.getCause() != null) {
        cause = cause.getCause();
      }
      if (cause instanceof ResponseTooLarge
          || (cause != null && cause.getCause() instanceof ResponseTooLarge)) {
        throw new TransportException(
            StatusCode.RESOURCE_EXHAUSTED,
            method + " response exceeds " + maxResponseBytes + " bytes", cause);
      }
      if (cause instanceof HttpTimeoutException && !(cause instanceof HttpConnectTimeoutException)) {
        throw deadline(method, cause);
      }
      throw new TransportException(method + " could not be called at " + baseUrl, cause);
    }

    if (response.statusCode() / 100 != 2) {
      throw refusal(method, response);
    }
    return decode(method, response.body(), responseDefault);
  }

  private static long remainingNanos(long started, long timeoutNanos) {
    return Math.max(0L, timeoutNanos - (System.nanoTime() - started));
  }

  private TransportException deadline(String method, Throwable cause) {
    return new TransportException(
        StatusCode.DEADLINE_EXCEEDED,
        method + " did not answer within " + requestTimeout + " at " + baseUrl,
        cause);
  }

  private TransportException interrupted(String method, InterruptedException cause) {
    return new TransportException(method + " was interrupted", cause);
  }

  private static final class ResponseTooLarge extends IOException {
    private static final long serialVersionUID = 1L;
  }

  private static final class BoundedBody implements HttpResponse.BodySubscriber<byte[]> {
    private final HttpResponse.BodySubscriber<byte[]> body = HttpResponse.BodySubscribers.ofByteArray();
    private Flow.Subscription subscription;
    private int remaining;

    BoundedBody(int limit) {
      remaining = limit;
    }

    @Override
    public CompletionStage<byte[]> getBody() {
      return body.getBody();
    }

    @Override
    public void onSubscribe(Flow.Subscription subscription) {
      this.subscription = subscription;
      body.onSubscribe(subscription);
    }

    @Override
    public void onNext(List<ByteBuffer> buffers) {
      for (ByteBuffer buffer : buffers) {
        if (buffer.remaining() > remaining) {
          body.onError(new ResponseTooLarge());
          subscription.cancel();
          return;
        }
        remaining -= buffer.remaining();
      }
      body.onNext(buffers);
    }

    @Override
    public void onError(Throwable error) {
      body.onError(error);
    }

    @Override
    public void onComplete() {
      body.onComplete();
    }
  }

  private <T extends Message> T decode(String method, byte[] body, T responseDefault) {
    try {
      if (encoding == Encoding.JSON) {
        return JsonBodies.parse(new String(body, StandardCharsets.UTF_8), responseDefault);
      }
      // The parser of a message's own default instance answers that message type.
      @SuppressWarnings("unchecked")
      T response = (T) responseDefault.getParserForType().parseFrom(body);
      return response;
    } catch (InvalidProtocolBufferException e) {
      throw new TransportException(method + " answered a body that could not be decoded", e);
    }
  }

  private ServiceException refusal(String method, HttpResponse<byte[]> response) {
    String text = new String(response.body(), StandardCharsets.UTF_8);
    StatusCode status = StatusCode.fromHttpStatus(response.statusCode());
    String message = text;
    Optional<QueryOutcome> outcome = Optional.empty();
    String resultView = "";
    try {
      Object error = Json.parse(text);
      String code = Json.stringMember(error, "code");
      if (!code.isEmpty()) {
        status = StatusCode.fromConnectCode(code);
      }
      String reported = Json.stringMember(error, "message");
      if (!reported.isEmpty()) {
        message = reported;
      }
      outcome = queryOutcome(Json.listMember(error, "details"));
      resultView = queryResultView(Json.listMember(error, "details"));
    } catch (IllegalArgumentException e) {
      // Not a Connect error body; the HTTP status and the text are the whole answer.
    }
    if (outcome.isPresent()) {
      return new QueryOutcomeException(status, method + ": " + message, outcome.get(), resultView);
    }
    return serviceException(status, method + ": " + message);
  }

  /**
   * The {@code QueryOutcome} among a Connect error's details, if one is there. A detail is the
   * message's type name and its bytes in base64; one whose type is not the outcome's is another
   * detail, and one whose bytes are not an outcome with a kind is not one this client can read.
   */
  private static Optional<QueryOutcome> queryOutcome(List<Object> details) {
    String type = org.openmbee.opensysml.proto.QueryOutcome.getDescriptor().getFullName();
    for (Object detail : details) {
      if (!type.equals(Json.stringMember(detail, "type"))) {
        continue;
      }
      try {
        byte[] bytes = Base64.getDecoder().decode(padded(Json.stringMember(detail, "value")));
        org.openmbee.opensysml.proto.QueryOutcome decoded =
            org.openmbee.opensysml.proto.QueryOutcome.parseFrom(bytes);
        if (!decoded.getKind().isEmpty()) {
          return Optional.of(Protos.queryOutcome(decoded));
        }
      } catch (IllegalArgumentException | InvalidProtocolBufferException e) {
        // Not an outcome; a later detail may be one.
      }
    }
    return Optional.empty();
  }

  /** The text of the {@code QueryResultView} among a Connect error's details, or empty. */
  private static String queryResultView(List<Object> details) {
    String type = org.openmbee.opensysml.proto.QueryResultView.getDescriptor().getFullName();
    for (Object detail : details) {
      if (!type.equals(Json.stringMember(detail, "type"))) {
        continue;
      }
      try {
        byte[] bytes = Base64.getDecoder().decode(padded(Json.stringMember(detail, "value")));
        return org.openmbee.opensysml.proto.QueryResultView.parseFrom(bytes).getText();
      } catch (IllegalArgumentException | InvalidProtocolBufferException e) {
        // Not a view; a later detail may be one.
      }
    }
    return "";
  }

  private static String padded(String base64) {
    int remainder = base64.length() % 4;
    return remainder == 0 ? base64 : base64 + "====".substring(remainder);
  }

  static ServiceException serviceException(StatusCode status, String message) {
    if (status == StatusCode.NOT_FOUND) {
      String lowered = message.toLowerCase(Locale.ROOT);
      if (lowered.contains("file not found") || lowered.contains("no such file")) {
        return new ModelFileNotFoundException(message);
      }
      if (lowered.contains("model not found") || lowered.contains("is no longer cached")) {
        return new ModelNotFoundException(message);
      }
    }
    if (status == StatusCode.FAILED_PRECONDITION && message.contains("stale object reference")) {
      return new StaleInstanceException(message);
    }
    return new ServiceException(status, message);
  }

  /** Releases the threads this transport owns. The service, if any, is not touched. */
  @Override
  public void close() {
    if (executor != null) {
      executor.shutdownNow();
    }
  }
}
