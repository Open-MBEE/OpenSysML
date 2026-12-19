// A Transport standing in for a service: a canned handshake, and answers the
// test supplies per method. Lets capability gates and decoders run without a
// process to spawn.

import type { Transport } from "@connectrpc/connect";
import * as capabilities from "../../src/core/capabilities.js";
import { Connection } from "../../src/core/connection.js";

/** The ServerInfo the fake service reports. */
export interface FakeInfo {
  version: string;
  capabilities: string[];
}

/** Every capability the client names, read from its exported constants so a new one is advertised without an edit here. */
export const ALL_CAPABILITIES: string[] = Object.entries(capabilities)
  .filter(([name, value]) => name.startsWith("CAPABILITY_") && typeof value === "string")
  .map(([, value]) => value as string);

/** ALL_CAPABILITIES with `absent` left out: a service that lacks them. */
export function capabilitiesWithout(...absent: string[]): string[] {
  return ALL_CAPABILITIES.filter((name) => !absent.includes(name));
}

/**
 * A transport whose `unary` answers GetServerInfo with `info` and every other
 * method with whatever `answer` returns (or throws). Messages pass through
 * untouched: decoders under test read the same wire objects the service sends.
 */
export function fakeTransport(
  info: FakeInfo,
  answer: (method: string, input: unknown) => unknown,
): Transport {
  return {
    unary(method: { name: string }, _signal: unknown, _timeoutMs: unknown, _header: unknown, input: unknown) {
      const message =
        method.name === "GetServerInfo"
          ? { version: info.version, capabilities: info.capabilities }
          : answer(method.name, input);
      return Promise.resolve({
        stream: false,
        method,
        header: new Headers(),
        message,
        trailer: new Headers(),
      });
    },
    stream() {
      return Promise.reject(new Error("the fake transport serves no streaming calls"));
    },
  } as unknown as Transport;
}

/** A connection over `fakeTransport`, for gate and decoder tests. */
export async function fakeConnection(
  capabilities: readonly string[],
  answer: (method: string, input: unknown) => unknown = () => {
    throw new Error("the fake service answers nothing for this method");
  },
): Promise<Connection> {
  return Connection.open({
    transport: fakeTransport({ version: "test", capabilities: [...capabilities] }, answer),
    encoding: "protobuf",
    backend: {
      origin: "the fake transport",
      release: () => Promise.resolve(),
    },
  });
}
