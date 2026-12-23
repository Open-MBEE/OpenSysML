// A Transport standing in for a service: a canned handshake, and answers the
// test supplies per method. Lets capability gates and decoders run without a
// process to spawn.

import { create, type MessageInitShape } from "@bufbuild/protobuf";
import type { Transport } from "@connectrpc/connect";
import * as capabilities from "../../src/core/capabilities.js";
import { Connection } from "../../src/core/connection.js";
import { ServerInfoResponseSchema, SymbolInfoSchema } from "../../src/generated/sysml_pb.js";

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
 * A transport with a canned handshake and test-supplied responses.
 * Symbol fixtures get the same protobuf defaults as decoded wire messages.
 */
export function fakeTransport(
  info: FakeInfo,
  answer: (method: string, input: unknown) => unknown,
): Transport {
  return {
    unary(method: { name: string }, _signal: unknown, _timeoutMs: unknown, _header: unknown, input: unknown) {
      const message =
        method.name === "GetServerInfo"
          ? create(ServerInfoResponseSchema, info)
          : withSymbolDefaults(method.name, answer(method.name, input));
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

function withSymbolDefaults(method: string, answer: unknown): unknown {
  if (method === "GetSymbol") {
    const response = answer as { symbol?: MessageInitShape<typeof SymbolInfoSchema> };
    return response.symbol === undefined ? response : { ...response, symbol: create(SymbolInfoSchema, response.symbol) };
  }
  if (method === "ParseFile") {
    const response = answer as { root?: MessageInitShape<typeof SymbolInfoSchema> };
    return response.root === undefined ? response : { ...response, root: create(SymbolInfoSchema, response.root) };
  }
  if (method === "ParseSources") {
    const response = answer as { roots?: MessageInitShape<typeof SymbolInfoSchema>[] };
    return response.roots === undefined ? response : { ...response, roots: response.roots.map((root) => create(SymbolInfoSchema, root)) };
  }
  return answer;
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
