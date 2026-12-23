// The private child: a sysml-grpc this process started and only it can reach.
// It reports its kernel-assigned port on stdout, and exits at end of file on the
// stdin pipe this process holds open — which SIGKILL closes and an exit hook does not.

import { spawn, type ChildProcessWithoutNullStreams } from "node:child_process";
import { randomBytes } from "node:crypto";
import { ServiceStartError } from "../core/errors.js";
import { resolveBinary, type Binary } from "./binary.js";

/** Names the bearer token every call carries when `token` is not given. */
export const TOKEN_ENV = "OPENSYSML_GRPC_TOKEN";
export const USER_LIBRARY_ENV = "OPENSYSML_USER_LIBRARY_PATH";

/**
 * The environment a private child is started with: `env` less `TOKEN_ENV`. The
 * child serves loopback for this process alone, so the token meant for a remote
 * service must not become one the child demands. Windows names variables
 * case-insensitively, and the service reads the token that way there.
 */
export function environmentWithoutToken(
  env: NodeJS.ProcessEnv,
  platform: NodeJS.Platform = process.platform,
): NodeJS.ProcessEnv {
  const isToken =
    platform === "win32"
      ? (name: string) => name.toUpperCase() === TOKEN_ENV
      : (name: string) => name === TOKEN_ENV;
  return Object.fromEntries(Object.entries(env).filter(([name]) => !isToken(name)));
}

const START_TIMEOUT_MS = 10_000;
/** How much of a first line with no newline is kept before the start is given up. */
export const MAX_FIRST_LINE_LENGTH = 64 * 1024;
const STOP_TIMEOUT_MS = 5_000;
const STDERR_LINES_KEPT = 20;

/** The private children of this thread, keyed by release and user library. */
const shared = new Map<string, PrivateService>();
/** Starts in flight, shared by concurrent connections asking for the same child. */
const starting = new Map<string, Promise<PrivateService>>();

/** A sysml-grpc child of this process, shared by every connection that needs one. */
export class PrivateService {
  readonly address: string;
  readonly binary: Binary;
  /** Connections holding it; the last one released stops it. */
  refs = 0;

  private readonly child: ChildProcessWithoutNullStreams;
  private readonly stderr: string[];
  readonly #token: string | undefined;
  private ended = false;
  /** The release key {@link acquirePrivateService} filed this child under. */
  key = "";

  private constructor(init: {
    child: ChildProcessWithoutNullStreams;
    binary: Binary;
    address: string;
    stderr: string[];
    token: string | undefined;
  }) {
    this.child = init.child;
    this.binary = init.binary;
    this.address = init.address;
    this.stderr = init.stderr;
    this.#token = init.token;
    this.child.once("exit", () => {
      this.ended = true;
    });
  }

  /** The process id of the child, which the orphan-safety test reads. */
  get pid(): number | undefined {
    return this.child.pid;
  }

  /** Whether the child is still there to be used. */
  get alive(): boolean {
    return !this.ended && this.child.exitCode === null && this.child.signalCode === null;
  }

  /** The last lines the child wrote to stderr, for an error message. */
  get log(): readonly string[] {
    return this.stderr;
  }

  authenticate<T extends { token?: string }>(options: T): T {
    return this.#token === undefined ? options : { ...options, token: this.#token };
  }

  /** Drops one hold, stopping the child when it was the last. */
  async release(): Promise<void> {
    this.refs -= 1;
    if (this.refs > 0) {
      return;
    }
    if (shared.get(this.key) === this) {
      shared.delete(this.key);
    }
    await this.stop();
  }

  /**
   * Stops the child. Closing the pipe would end it on its own; it is signalled as
   * well so a connection closed in a long-lived process does not wait on the read.
   */
  async stop(): Promise<void> {
    if (!this.alive) {
      this.child.stdin.destroy();
      return;
    }
    // Waiting for the child is this program's work again, so its handle is
    // referenced for as long as the wait lasts.
    this.child.ref();
    const exited = new Promise<void>((resolve) => {
      this.child.once("exit", () => {
        resolve();
      });
    });
    this.child.stdin.end();
    this.child.kill("SIGTERM");
    const killed = await withTimeout(exited, STOP_TIMEOUT_MS);
    if (!killed) {
      this.child.kill("SIGKILL");
      await exited;
    }
    this.child.stdout.destroy();
    this.child.stderr.destroy();
    this.child.stdin.destroy();
  }

  /** Starts a child and waits for the address it bound. */
  static async start(version?: string, userLibraryPath?: string): Promise<PrivateService> {
    const binary = await resolveBinary(version === undefined ? {} : { version });
    const env = Object.fromEntries(Object.entries(environmentWithoutToken(process.env)).filter(([key]) =>
      (process.platform === "win32" ? key.toUpperCase() : key) !== USER_LIBRARY_ENV));
    const token = userLibraryPath === undefined ? undefined : randomBytes(32).toString("base64url");
    const args = ["-port", "0", "-health-port", "0", "-report-address", "-exit-with-parent"];
    if (userLibraryPath !== undefined && token !== undefined) {
      args.push("-user-library-path", userLibraryPath);
      env[TOKEN_ENV] = token;
    }
    const child = spawn(
      binary.path,
      args,
      {
        env,
        stdio: ["pipe", "pipe", "pipe"],
        // A new session (a new process group on Windows), so a Ctrl-C meant for
        // this process does not reach the child mid-call.
        detached: true,
        windowsHide: true,
      },
    );

    const stderr = tail(child, STDERR_LINES_KEPT);
    const address = firstLine(child, userLibraryPath === undefined ? START_TIMEOUT_MS : 60_000);
    let reported: string;
    try {
      // The handles stay referenced until the address arrives: this read is the
      // program's work, and unreferencing it first would let Node exit mid-start.
      reported = await address;
    } catch (cause) {
      child.stdin.end();
      child.kill("SIGKILL");
      throw new ServiceStartError(startFailure(binary, stderr, cause), { cause });
    }
    // From here the child is not this program's work: a referenced handle would
    // stop a script that forgot close() from ever exiting.
    child.unref();
    unrefHandle(child.stdin);
    unrefHandle(child.stdout);
    unrefHandle(child.stderr);
    return new PrivateService({
      child,
      binary,
      address: reported,
      stderr,
      token,
    });
  }
}

/** How many children one acquire starts before giving up on a binary whose child keeps dying. */
export const MAX_START_ATTEMPTS = 3;
const RESTART_BACKOFF_MS = 200;

/** Takes a hold on the private child for `version`, starting one when there is none. */
export async function acquirePrivateService(
  version?: string,
  start: (version?: string, userLibraryPath?: string) => Promise<PrivateService> = (v, path) => PrivateService.start(v, path),
  userLibraryPath?: string,
): Promise<PrivateService> {
  return acquireAttempt(version, start, userLibraryPath, 0);
}

/** The hold on `key`'s child when it is alive. */
function held(key: string): PrivateService | undefined {
  const existing = shared.get(key);
  if (!existing?.alive) {
    return undefined;
  }
  existing.refs += 1;
  return existing;
}

/** One attempt of an acquire: the child alive now, else one started and taken by the next attempt. */
async function acquireAttempt(
  version: string | undefined,
  start: (version?: string, userLibraryPath?: string) => Promise<PrivateService>,
  userLibraryPath: string | undefined,
  attempt: number,
): Promise<PrivateService> {
  const key = JSON.stringify([version, userLibraryPath]);
  const existing = held(key);
  if (existing) {
    return existing;
  }
  if (attempt === MAX_START_ATTEMPTS) {
    throw new ServiceStartError(
      `sysml-grpc (${shared.get(key)?.binary.path ?? "no binary"}) reported an address and then ` +
        `exited, ${MAX_START_ATTEMPTS} times in a row`,
    );
  }
  if (attempt > 0) {
    await new Promise((resolve) => setTimeout(resolve, RESTART_BACKOFF_MS * attempt));
    // Another acquire may have started a child that lived while this one waited.
    const started = held(key);
    if (started) {
      return started;
    }
  }
  let pending = starting.get(key);
  pending ??= start(version, userLibraryPath)
    .then((service) => {
      service.key = key;
      shared.set(key, service);
      return service;
    })
    .finally(() => {
      starting.delete(key);
    });
  starting.set(key, pending);
  // The child just started is taken by the same path as one found alive.
  await pending;
  return acquireAttempt(version, start, userLibraryPath, attempt + 1);
}

/** The private child this thread holds, for tests and diagnostics. */
export function currentPrivateService(): PrivateService | undefined {
  return [...shared.values()].find((service) => service.refs > 0) ?? [...shared.values()][0];
}

function startFailure(binary: Binary, stderr: readonly string[], cause: unknown): string {
  const why = cause instanceof Error ? cause.message : String(cause);
  const log = stderr.length === 0 ? "" : `\n  it wrote: ${stderr.join("\n            ")}`;
  return `${binary.path} did not report an address it is serving: ${why}${log}`;
}

/** Resolves with the child's first stdout line, then drains the rest. */
function firstLine(child: ChildProcessWithoutNullStreams, timeoutMs: number): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    let buffered = "";
    let settled = false;
    const timer = setTimeout(() => {
      finish(() => {
        reject(new Error(`no address within ${timeoutMs} ms`));
      });
    }, timeoutMs);
    timer.unref();

    const finish = (settle: () => void): void => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(timer);
      child.stdout.off("data", onData);
      // The child must never block writing to a full pipe, so keep reading.
      child.stdout.resume();
      settle();
    };

    const onData = (chunk: Buffer | string): void => {
      buffered += chunk.toString();
      const newline = buffered.indexOf("\n");
      if (newline === -1) {
        if (buffered.length > MAX_FIRST_LINE_LENGTH) {
          finish(() => {
            reject(new Error(`its first line of output passed ${MAX_FIRST_LINE_LENGTH} characters`));
          });
        }
        return;
      }
      const line = buffered.slice(0, newline).trim();
      finish(() => {
        if (line === "") {
          reject(new Error("its first line of output was empty"));
        } else {
          resolve(line);
        }
      });
    };

    child.stdout.on("data", onData);
    child.once("error", (error) => {
      finish(() => {
        reject(error);
      });
    });
    child.once("exit", (code, signal) => {
      finish(() => {
        reject(new Error(`it exited (code ${code ?? "none"}, signal ${signal ?? "none"}) first`));
      });
    });
  });
}

/** Stops a stdio pipe from holding the event loop open; they are sockets, which unref. */
function unrefHandle(stream: unknown): void {
  const handle = stream as { unref?: () => void };
  handle.unref?.();
}

/** Keeps the last `lines` lines the child wrote to stderr. */
function tail(child: ChildProcessWithoutNullStreams, lines: number): string[] {
  const kept: string[] = [];
  let buffered = "";
  child.stderr.on("data", (chunk: Buffer | string) => {
    buffered += chunk.toString();
    const parts = buffered.split("\n");
    buffered = parts.pop() ?? "";
    for (const part of parts) {
      kept.push(part);
      if (kept.length > lines) {
        kept.shift();
      }
    }
  });
  return kept;
}

async function withTimeout(promise: Promise<void>, ms: number): Promise<boolean> {
  let timer: NodeJS.Timeout | undefined;
  const timeout = new Promise<false>((resolve) => {
    timer = setTimeout(() => {
      resolve(false);
    }, ms);
    timer.unref();
  });
  try {
    return await Promise.race([promise.then(() => true), timeout]);
  } finally {
    if (timer !== undefined) {
      clearTimeout(timer);
    }
  }
}
