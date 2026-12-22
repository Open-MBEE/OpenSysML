package org.openmbee.opensysml.internal;

import com.dylibso.chicory.compiler.MachineFactoryCompiler;
import com.dylibso.chicory.runtime.ImportValues;
import com.dylibso.chicory.runtime.Instance;
import com.dylibso.chicory.wasi.WasiExitException;
import com.dylibso.chicory.wasi.WasiOptions;
import com.dylibso.chicory.wasi.WasiPreview1;
import com.dylibso.chicory.wasm.Parser;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import com.google.protobuf.Message;
import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.EOFException;
import java.io.IOException;
import java.io.OutputStream;
import java.io.PipedInputStream;
import java.io.PipedOutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.List;
import java.util.Optional;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicBoolean;
import org.openmbee.opensysml.ServiceException;
import org.openmbee.opensysml.ServiceStartException;
import org.openmbee.opensysml.StatusCode;
import org.openmbee.opensysml.TransportException;
import org.openmbee.opensysml.proto.DiagnosticsRequest;
import org.openmbee.opensysml.proto.ExecuteActionRequest;
import org.openmbee.opensysml.proto.ExecuteStateRequest;

/** Content-Length-framed JSON-RPC over a WASI module's standard streams. */
public final class WasmTransport implements RpcTransport {
  private static final int MAX_FRAME_BYTES = 128 << 20;
  private static final int MAX_HEADER_BYTES = 8192;

  private final Duration timeout;
  private final Duration startupTimeout;
  private final int maxResponseBytes;
  private final AtomicBoolean starting = new AtomicBoolean(true);
  private final PipedInputStream guestStdin = new PipedInputStream(65536);
  private final PipedInputStream hostInput = new PipedInputStream(65536);
  private final BufferedInputStream replies = new BufferedInputStream(hostInput);
  private final PipedOutputStream requests = new PipedOutputStream(guestStdin);
  private final PipedOutputStream guestStdout = new PipedOutputStream(hostInput);
  private final ExecutorService calls =
      Executors.newSingleThreadExecutor(task -> daemon(task, "opensysml-wasm-rpc"));
  private final AtomicBoolean closed = new AtomicBoolean();
  private final Thread engine;
  private volatile Throwable engineFailure;
  private long nextId;

  public static WasmTransport open(Path module, Optional<Path> directory, Duration startupTimeout,
      Duration timeout, int maxResponseBytes) {
    if (!Files.isRegularFile(module)) {
      throw new ServiceStartException("no wasip1 module at " + module);
    }
    JsonBodies.requireOnClasspath();
    try {
      return new WasmTransport(module, directory, startupTimeout, timeout, maxResponseBytes);
    } catch (IOException e) {
      throw new ServiceStartException("could not open streams for " + module, e);
    }
  }

  private WasmTransport(Path module, Optional<Path> directory, Duration startupTimeout,
      Duration timeout, int maxResponseBytes) throws IOException {
    this.startupTimeout = startupTimeout;
    this.timeout = timeout;
    this.maxResponseBytes = maxResponseBytes;
    engine = daemon(() -> run(module, directory), "opensysml-wasm-engine");
    engine.start();
  }

  private static Thread daemon(Runnable run, String name) {
    Thread thread = new Thread(run, name);
    thread.setDaemon(true);
    return thread;
  }

  private void run(Path module, Optional<Path> directory) {
    try {
      var parsed = Parser.parse(module);
      if (parsed.importSection().stream().noneMatch(entry -> entry.module().equals("wasi_snapshot_preview1"))
          || parsed.importSection().stream()
          .anyMatch(entry -> !entry.module().equals("wasi_snapshot_preview1"))) {
        throw new ServiceStartException("expected a wasip1 sysml-wasm module: " + module);
      }
      var settings = WasiOptions.builder().withArguments(List.of("sysml-wasm"))
          .withStdin(guestStdin).withStdout(new OutputStream() {
            @Override
            public void write(int value) throws IOException {
              guestStdout.write(value);
              guestStdout.flush();
            }

            @Override
            public void write(byte[] data, int offset, int length) throws IOException {
              guestStdout.write(data, offset, length);
              guestStdout.flush();
            }
          }).withStderr(OutputStream.nullOutputStream());
      directory.ifPresent(path -> settings.withDirectory("/", path).withEnvironment("PWD", "/"));
      try (var wasi = WasiPreview1.builder().withOptions(settings.build()).build()) {
        var instance = Instance.builder(parsed).withStart(false)
            .withMachineFactory(MachineFactoryCompiler.compile(parsed))
            .withImportValues(ImportValues.builder().addFunction(wasi.toHostFunctions()).build())
            .withUnsafeExecutionListener((instruction, stack) -> {
              if (closed.get()) {
                throw new IllegalStateException("the WebAssembly connection is closed");
              }
            })
            .build();
        instance.export("_start").apply();
      }
    } catch (WasiExitException e) {
      if (e.exitCode() != 0) {
        engineFailure = e;
      }
    } catch (RuntimeException | LinkageError | StackOverflowError e) {
      engineFailure = e;
    } finally {
      closeStream(guestStdout);
      closeStream(guestStdin);
    }
  }

  @Override
  public <T extends Message> T call(String method, Message request, T responseDefault) {
    if (Thread.currentThread().isInterrupted()) {
      throw new TransportException(method + " was interrupted", new InterruptedException());
    }
    boolean first = starting.getAndSet(false);
    Duration deadline = first ? startupTimeout : timeout;
    try {
      var pending = calls.submit(() -> exchange(method, request, responseDefault));
      try {
        long millis = deadline.compareTo(Duration.ofMillis(Long.MAX_VALUE)) >= 0
            ? Long.MAX_VALUE : deadline.toMillis();
        return pending.get(Math.max(1, millis), TimeUnit.MILLISECONDS);
      } catch (TimeoutException e) {
        pending.cancel(true);
        close();
        throw new TransportException(StatusCode.DEADLINE_EXCEEDED,
            method + " did not answer within " + deadline + " in sysml-wasm", e);
      } catch (InterruptedException e) {
        pending.cancel(true);
        close();
        Thread.currentThread().interrupt();
        throw new TransportException(method + " was interrupted", e);
      } catch (ExecutionException e) {
        if (first && e.getCause() instanceof TransportException failure
            && failure.status() != StatusCode.RESOURCE_EXHAUSTED) {
          throw new ServiceStartException("could not start sysml-wasm: " + failure.getMessage(),
              failure);
        }
        if (e.getCause() instanceof ServiceException failure) {
          throw failure;
        }
        throw new TransportException(method + " failed in sysml-wasm", e.getCause());
      }
    } catch (RejectedExecutionException e) {
      throw new TransportException("the WebAssembly connection is closed", e);
    }
  }

  private <T extends Message> T exchange(String method, Message request, T responseDefault) {
    if (closed.get()) {
      throw new TransportException("the WebAssembly connection is closed; reconnect to call again",
          null);
    }
    checkOptions(method, request);
    long id = ++nextId;
    byte[] body = ("{\"jsonrpc\":\"2.0\",\"id\":" + id + ",\"method\":\"" + method
        + "\",\"params\":" + JsonBodies.serialize(request) + "}").getBytes(StandardCharsets.UTF_8);
    if (body.length > MAX_FRAME_BYTES) {
      throw new TransportException(StatusCode.RESOURCE_EXHAUSTED,
          method + " request exceeds the sysml-wasm frame limit", null);
    }
    try {
      requests.write(("Content-Length: " + body.length + "\r\n\r\n")
          .getBytes(StandardCharsets.US_ASCII));
      requests.write(body);
      requests.flush();
      JsonObject reply = JsonParser.parseString(readFrame()).getAsJsonObject();
      if (!"2.0".equals(reply.get("jsonrpc").getAsString()) || reply.get("id").getAsLong() != id) {
        throw new IOException("unexpected JSON-RPC response");
      }
      if (reply.has("error")) {
        JsonObject error = reply.getAsJsonObject("error");
        int number = error.get("code").getAsInt();
        StatusCode[] statuses = StatusCode.values();
        StatusCode status = number > 0 && number < statuses.length
            ? statuses[number] : StatusCode.UNKNOWN;
        throw ConnectTransport.serviceException(status, error.get("message").getAsString());
      }
      return JsonBodies.parse(reply.getAsJsonObject("result").toString(), responseDefault);
    } catch (ServiceException e) {
      throw e;
    } catch (IOException | RuntimeException e) {
      close();
      Throwable failure = engineFailure;
      throw new TransportException(method + " could not be completed in sysml-wasm",
          failure == null ? e : failure);
    }
  }

  private static void checkOptions(String method, Message request) {
    if (request instanceof ExecuteActionRequest action) {
      checkExecutionOptions(method, action.hasSeed(), action.getDraws(), action.getClockStep());
    } else if (request instanceof ExecuteStateRequest state) {
      checkExecutionOptions(method, state.hasSeed(), state.getDraws(), state.getClockStep());
    } else if (request instanceof DiagnosticsRequest diagnostics) {
      if (diagnostics.getDisableLintCount() != 0) {
        throw unsupportedOption(method, "disable_lint");
      }
      if (diagnostics.getEnableLintCount() != 0) {
        throw unsupportedOption(method, "enable_lint");
      }
    }
  }

  private static void checkExecutionOptions(
      String method, boolean seeded, String draws, double clockStep) {
    if (seeded) {
      throw unsupportedOption(method, "seed");
    }
    if (!draws.isEmpty()) {
      throw unsupportedOption(method, "draws");
    }
    if (clockStep != 0) {
      throw unsupportedOption(method, "clock_step");
    }
  }

  private static ServiceException unsupportedOption(String method, String option) {
    return new ServiceException(StatusCode.UNIMPLEMENTED,
        method + ": sysml-wasm does not support " + option + "; use sysml-grpc for this option");
  }

  private String readFrame() throws IOException {
    int length = -1;
    int remaining = MAX_HEADER_BYTES;
    while (true) {
      ByteArrayOutputStream line = new ByteArrayOutputStream();
      int value;
      do {
        if (remaining-- == 0) {
          throw new IOException("sysml-wasm frame header is too large");
        }
        value = replies.read();
        if (value < 0) {
          throw new EOFException("sysml-wasm closed its output");
        }
        if (value != '\n') {
          line.write(value);
        }
      } while (value != '\n');
      String header = line.toString(StandardCharsets.US_ASCII).trim();
      if (header.isEmpty()) {
        break;
      }
      int colon = header.indexOf(':');
      if (colon > 0 && header.substring(0, colon).equalsIgnoreCase("Content-Length")) {
        if (length != -1) {
          throw new IOException("duplicate sysml-wasm Content-Length");
        }
        length = Integer.parseInt(header.substring(colon + 1).trim());
        if (length < 0 || length > MAX_FRAME_BYTES) {
          throw new IOException("invalid sysml-wasm Content-Length: " + length);
        }
      }
    }
    if (length < 0) {
      throw new IOException("missing sysml-wasm Content-Length");
    }
    if (length > maxResponseBytes) {
      replies.skipNBytes(length);
      throw new TransportException(StatusCode.RESOURCE_EXHAUSTED,
          "sysml-wasm response exceeds " + maxResponseBytes + " bytes", null);
    }
    byte[] data = replies.readNBytes(length);
    if (data.length != length) {
      throw new EOFException("incomplete sysml-wasm response");
    }
    return new String(data, StandardCharsets.UTF_8);
  }

  @Override
  public void close() {
    if (closed.compareAndSet(false, true)) {
      closeStream(guestStdin);
      closeStream(hostInput);
      closeStream(requests);
      closeStream(guestStdout);
      engine.interrupt();
      // Let waiting callers observe closed streams rather than dropping their futures.
      calls.shutdown();
    }
  }

  private static void closeStream(Closeable stream) {
    try {
      stream.close();
    } catch (IOException ignored) {
      // The other end may already be closed.
    }
  }
}
