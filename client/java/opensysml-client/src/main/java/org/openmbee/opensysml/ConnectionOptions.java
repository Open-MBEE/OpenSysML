package org.openmbee.opensysml;

import java.nio.file.Path;
import java.time.Duration;
import java.util.Collection;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Objects;
import java.util.Optional;
import java.util.Set;

/**
 * How a {@link Connection} reaches a service: private child by default, an external service when
 * one is named.
 *
 * <p>Immutable; build one with {@link #builder()}.
 */
public final class ConnectionOptions {

  /** Names an external service as {@code host:port}, as the Python client reads it too. */
  public static final String SERVICE_ENV = "OPENSYSML_SERVICE";

  /** Names the bearer token every call carries when none is given here. */
  public static final String TOKEN_ENV = "OPENSYSML_GRPC_TOKEN";

  /** The wasip1 module path used when the in-process engine is selected without a path. */
  public static final String WASM_ENV = "OPENSYSML_WASM_WASIP1";

  /** Names the service binary a private child is started from. */
  public static final String BINARY_ENV = "OPENSYSML_GRPC_BINARY";

  /** Overrides the release to download when no binary is installed, or {@code latest}. */
  public static final String VERSION_ENV = "OPENSYSML_GRPC_VERSION";

  /** Names the repository releases are downloaded from, as {@code owner/repo}. */
  public static final String REPO_ENV = "OPENSYSML_GITHUB_REPO";

  /**
   * Set to the repository whose unpinned downloads may be accepted ({@code 1} for any), which is
   * same-origin trust: the checksum then comes from whoever served the binary.
   */
  public static final String ALLOW_UNPINNED_ENV = "OPENSYSML_ALLOW_UNPINNED_DOWNLOAD";

  private final Optional<String> host;
  private final boolean inProcess;
  private final Optional<Path> wasmPath;
  private final Optional<Path> wasmDirectory;
  private final int port;
  private final Optional<String> token;
  private final boolean autoStart;
  private final Optional<Path> binaryPath;
  private final Optional<String> expectedBinarySha256;
  private final Optional<String> downloadVersion;
  private final Optional<String> githubRepo;
  private final boolean allowUnpinnedDownload;
  private final Encoding encoding;
  private final Duration requestTimeout;
  private final Duration startupTimeout;
  private final boolean isolatedService;
  private final Set<String> requiredCapabilities;

  private ConnectionOptions(Builder builder) {
    this.host = Optional.ofNullable(builder.host);
    this.inProcess = builder.inProcess;
    this.wasmPath = Optional.ofNullable(builder.wasmPath);
    this.wasmDirectory = Optional.ofNullable(builder.wasmDirectory);
    this.port = builder.port;
    this.token = Optional.ofNullable(builder.token);
    this.autoStart = builder.autoStart;
    this.binaryPath = Optional.ofNullable(builder.binaryPath);
    this.expectedBinarySha256 = Optional.ofNullable(builder.expectedBinarySha256);
    this.downloadVersion = Optional.ofNullable(builder.downloadVersion);
    this.githubRepo = Optional.ofNullable(builder.githubRepo);
    this.allowUnpinnedDownload = builder.allowUnpinnedDownload;
    this.encoding = builder.encoding;
    this.requestTimeout = builder.requestTimeout;
    this.startupTimeout = builder.startupTimeout != null
        ? builder.startupTimeout
        : inProcess ? Duration.ofMinutes(5) : Duration.ofSeconds(30);
    this.isolatedService = builder.isolatedService;
    this.requiredCapabilities = Set.copyOf(builder.requiredCapabilities);
  }

  /**
   * Options with every default: a private child, protobuf bodies.
   *
   * @return the default options
   */
  public static ConnectionOptions defaults() {
    return builder().build();
  }

  /**
   * A builder for options.
   *
   * @return a new builder
   */
  public static Builder builder() {
    return new Builder();
  }

  boolean inProcess() {
    return inProcess;
  }

  Optional<Path> wasmPath() {
    return wasmPath;
  }

  Optional<Path> wasmDirectory() {
    return wasmDirectory;
  }

  /**
   * Host of an external service, absent when the connection starts a private child.
   *
   * @return the host
   */
  public Optional<String> host() {
    return host;
  }

  /**
   * Port of an external service, or 0 when none is named.
   *
   * @return the port
   */
  public int port() {
    return port;
  }

  /**
   * Whether a private child may be started when no external service is named.
   *
   * @return {@code true} when starting one is allowed
   */
  public boolean autoStart() {
    return autoStart;
  }

  /**
   * The service binary to start, absent when it is discovered instead.
   *
   * @return the binary path
   */
  public Optional<Path> binaryPath() {
    return binaryPath;
  }

  /**
   * SHA-256 the binary must have before it is executed, absent when none is required.
   *
   * @return the expected hex digest
   */
  public Optional<String> expectedBinarySha256() {
    return expectedBinarySha256;
  }

  /**
   * The release a missing binary is downloaded from, absent when the environment or the release
   * this client was built against decides.
   *
   * @return a release tag, or {@code latest}
   */
  public Optional<String> downloadVersion() {
    return downloadVersion;
  }

  /**
   * The repository releases are downloaded from, absent when {@code $OPENSYSML_GITHUB_REPO} or the
   * default decides.
   *
   * @return owner/repo
   */
  public Optional<String> githubRepo() {
    return githubRepo;
  }

  /**
   * Whether a release this client pins no digest for, and whose checksum manifest carries no
   * signature that verifies, may be installed against the checksum served beside it.
   *
   * @return {@code true} when same-origin trust was accepted here
   */
  public boolean allowUnpinnedDownload() {
    return allowUnpinnedDownload;
  }

  /**
   * The bearer token every call carries, for a service that requires one.
   *
   * @return the token, or {@code $OPENSYSML_GRPC_TOKEN} when none was given here
   */
  public Optional<String> token() {
    if (token.isPresent()) {
      return token;
    }
    return Optional.ofNullable(System.getenv(TOKEN_ENV)).filter(value -> !value.isBlank());
  }

  /**
   * The body encoding calls use.
   *
   * @return the encoding
   */
  public Encoding encoding() {
    return encoding;
  }

  /**
   * How long one call may take.
   *
   * @return the per-call timeout
   */
  public Duration requestTimeout() {
    return requestTimeout;
  }

  /**
   * How long a private child has to report its address.
   *
   * @return the startup timeout
   */
  public Duration startupTimeout() {
    return startupTimeout;
  }

  /**
   * Whether this connection gets a child of its own rather than the shared one.
   *
   * @return {@code true} when the child is not shared
   */
  public boolean isolatedService() {
    return isolatedService;
  }

  /**
   * The capabilities the service must advertise, checked once when the connection opens rather
   * than at the first call that needs one.
   *
   * @return the capability names
   */
  public Set<String> requiredCapabilities() {
    return requiredCapabilities;
  }

  /** Builds {@link ConnectionOptions}. */
  public static final class Builder {

    private String host;
    private boolean inProcess;
    private Path wasmPath;
    private Path wasmDirectory;
    private int port;
    private String token;
    private boolean autoStart = true;
    private Path binaryPath;
    private String expectedBinarySha256;
    private String downloadVersion;
    private String githubRepo;
    private boolean allowUnpinnedDownload;
    private Encoding encoding = Encoding.PROTOBUF;
    private Duration requestTimeout = Duration.ofSeconds(60);
    private Duration startupTimeout;
    private boolean isolatedService;
    private final Set<String> requiredCapabilities = new LinkedHashSet<>();

    private Builder() {}

    /**
     * Runs the wasip1 module named by {@link ConnectionOptions#WASM_ENV} without a service.
     *
     * @return this builder
     */
    public Builder inProcess() {
      inProcess = true;
      wasmPath = null;
      return this;
    }

    /**
     * Runs the given wasip1 module without a service.
     *
     * @param module a sysml-wasm module built for WASI preview 1
     * @return this builder
     */
    public Builder inProcess(Path module) {
      wasmPath = Objects.requireNonNull(module, "module");
      inProcess = true;
      return this;
    }

    /**
     * Gives the module access to a host directory for file-based operations.
     *
     * @param directory the directory to expose as the module's working directory
     * @return this builder
     */
    public Builder wasmDirectory(Path directory) {
      wasmDirectory = Objects.requireNonNull(directory, "directory").toAbsolutePath().normalize();
      return this;
    }

    /**
     * Connects to a service this client did not start, and leaves it running on close.
     *
     * @param host host it listens on
     * @param port port it listens on
     * @return this builder
     */
    public Builder service(String host, int port) {
      this.host = Objects.requireNonNull(host, "host");
      if (port <= 0 || port > 65535) {
        throw new IllegalArgumentException("port out of range: " + port);
      }
      this.port = port;
      return this;
    }

    /**
     * Whether a private child may be started. False without a named service is an error at
     * {@link Connection#open(ConnectionOptions)}, rather than a surprise child.
     *
     * @param autoStart {@code false} to refuse starting one
     * @return this builder
     */
    public Builder autoStart(boolean autoStart) {
      this.autoStart = autoStart;
      return this;
    }

    /**
     * The service binary to start a private child from.
     *
     * @param binaryPath path of an executable {@code sysml-grpc}
     * @return this builder
     */
    public Builder binaryPath(Path binaryPath) {
      this.binaryPath = Objects.requireNonNull(binaryPath, "binaryPath");
      return this;
    }

    /**
     * Requires the binary to have this SHA-256 before it is executed.
     *
     * @param hexDigest lower- or upper-case hex SHA-256
     * @return this builder
     */
    public Builder expectedBinarySha256(String hexDigest) {
      Objects.requireNonNull(hexDigest, "hexDigest");
      if (!hexDigest.matches("(?i)[0-9a-f]{64}")) {
        throw new IllegalArgumentException("not a SHA-256 hex digest: " + hexDigest);
      }
      this.expectedBinarySha256 = hexDigest;
      return this;
    }

    /**
     * The release to download when no binary is installed, or when the cached one is another
     * release. Without one, {@code $OPENSYSML_GRPC_VERSION} decides; otherwise this client's
     * built-against release is used.
     *
     * @param downloadVersion a release tag (e.g. {@code v0.3.0}) or {@code latest}; absent uses
     *     {@code $OPENSYSML_GRPC_VERSION} or this client's built-against release
     * @return this builder
     */
    public Builder downloadVersion(String downloadVersion) {
      Objects.requireNonNull(downloadVersion, "downloadVersion");
      if (downloadVersion.isBlank()) {
        throw new IllegalArgumentException("downloadVersion must name a release or 'latest'");
      }
      this.downloadVersion = downloadVersion.trim();
      return this;
    }

    /**
     * The repository releases are downloaded from, for a fork publishing its own builds. Without
     * one, {@code $OPENSYSML_GITHUB_REPO} decides, then {@code Open-MBEE/OpenSysML}.
     *
     * @param githubRepo owner/repo
     * @return this builder
     */
    public Builder githubRepo(String githubRepo) {
      Objects.requireNonNull(githubRepo, "githubRepo");
      // The two names end up as path segments of a release URL, so nothing that can leave them.
      if (!githubRepo.matches("[A-Za-z0-9._-]{1,128}/[A-Za-z0-9._-]{1,128}")
          || githubRepo.matches("\\.+/.*|.*/\\.+")) {
        throw new IllegalArgumentException("not an owner/repo: " + githubRepo);
      }
      this.githubRepo = githubRepo;
      return this;
    }

    /**
     * Accepts the checksum a release serves beside a binary this client pins no digest for and
     * whose checksum manifest carries no signature that verifies. That is same-origin trust: it
     * detects corruption, not a compromised release. {@code $OPENSYSML_ALLOW_UNPINNED_DOWNLOAD}
     * grants the same thing from the environment.
     *
     * @param allowUnpinnedDownload {@code true} to accept it
     * @return this builder
     */
    public Builder allowUnpinnedDownload(boolean allowUnpinnedDownload) {
      this.allowUnpinnedDownload = allowUnpinnedDownload;
      return this;
    }

    /**
     * The bearer token every call carries, for a service that requires one (one serving an
     * address other machines reach). {@code $OPENSYSML_GRPC_TOKEN} when not given.
     *
     * @param token the token
     * @return this builder
     */
    public Builder token(String token) {
      this.token = Objects.requireNonNull(token, "token");
      return this;
    }

    /**
     * The body encoding to use. Protobuf unless there is a reason.
     *
     * @param encoding the encoding
     * @return this builder
     */
    public Builder encoding(Encoding encoding) {
      this.encoding = Objects.requireNonNull(encoding, "encoding");
      return this;
    }

    /**
     * How long one call may take.
     *
     * @param requestTimeout a positive duration
     * @return this builder
     */
    public Builder requestTimeout(Duration requestTimeout) {
      this.requestTimeout = requirePositive(requestTimeout, "requestTimeout");
      return this;
    }

    /**
     * How long a private child has to report its address.
     *
     * @param startupTimeout a positive duration
     * @return this builder
     */
    public Builder startupTimeout(Duration startupTimeout) {
      this.startupTimeout = requirePositive(startupTimeout, "startupTimeout");
      return this;
    }

    /**
     * Gives this connection a child of its own, for a host that must not let one tenant's models
     * sit in another tenant's parse cache.
     *
     * @param isolatedService {@code true} to start an unshared child
     * @return this builder
     */
    public Builder isolatedService(boolean isolatedService) {
      this.isolatedService = isolatedService;
      return this;
    }

    /**
     * Capabilities the service must advertise, so a service without one is refused when the
     * connection opens, as a {@link CapabilityException}, instead of at the first call needing it.
     *
     * @param capabilities capability names, as {@link Capabilities} names them
     * @return this builder
     */
    public Builder requireCapabilities(Collection<String> capabilities) {
      for (String capability : Objects.requireNonNull(capabilities, "capabilities")) {
        requiredCapabilities.add(Objects.requireNonNull(capability, "capability"));
      }
      return this;
    }

    /**
     * Capabilities the service must advertise.
     *
     * @param capabilities capability names
     * @return this builder
     * @see #requireCapabilities(Collection)
     */
    public Builder requireCapabilities(String... capabilities) {
      return requireCapabilities(List.of(capabilities));
    }

    /**
     * Builds the options.
     *
     * @return immutable options
     */
    public ConnectionOptions build() {
      if (inProcess && (host != null || token != null || binaryPath != null
          || expectedBinarySha256 != null || downloadVersion != null || githubRepo != null
          || allowUnpinnedDownload || isolatedService)) {
        throw new IllegalArgumentException("inProcess cannot be combined with service options");
      }
      if (!inProcess && wasmDirectory != null) {
        throw new IllegalArgumentException("wasmDirectory requires inProcess");
      }
      return new ConnectionOptions(this);
    }

    private static Duration requirePositive(Duration duration, String name) {
      Objects.requireNonNull(duration, name);
      if (duration.isZero() || duration.isNegative()) {
        throw new IllegalArgumentException(name + " must be positive: " + duration);
      }
      return duration;
    }
  }
}
