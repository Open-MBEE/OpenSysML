import assert from "node:assert/strict";
import { test } from "node:test";

import { askLayout, type Cancellation, type LayoutServer } from "./layoutask";
import { LAYOUT_METHOD, type LayoutParams, type LayoutResult } from "./protocol";

const graph: LayoutParams = { direction: "TB", nodes: [{ id: "a", width: 10, height: 10 }], edges: [], gap: 8, pad: 4 };

// A token as a request sees it: cancelled or not.
interface Token {
  cancelled: boolean;
}

function cancellation(): Cancellation<Token> & { disposed: boolean } {
  const token: Token = { cancelled: false };
  return {
    token,
    disposed: false,
    cancel() {
      token.cancelled = true;
    },
    dispose() {
      this.disposed = true;
    },
  };
}

// server answers every request as `answer` does, given the token it came with.
function server(answer: (params: unknown, token: Token) => Promise<LayoutResult>): LayoutServer<Token> {
  return {
    sendRequest: <R>(method: string, params: unknown, token: Token) => {
      assert.equal(method, LAYOUT_METHOD);
      return answer(params, token) as Promise<R>;
    },
  };
}

// The server stops Graphviz only for a request whose own token is cancelled, so the
// panel closing must reach the token the request was sent with.
test("a panel closed while its layout is asked for cancels the request it sent", async () => {
  const asked = cancellation();
  const disposables: Array<{ dispose(): void }> = [];
  let sent: Token | undefined;
  let answer: (result: LayoutResult) => void = () => {};
  const boxes = askLayout(
    server((drawing, token) => {
      assert.equal(drawing, graph);
      sent = token;
      return new Promise<LayoutResult>((resolve) => (answer = resolve));
    }),
    graph,
    asked,
    disposables,
  );
  assert.equal(disposables.length, 1, "the ask is among the panel's disposables while it is out");
  assert.equal(sent?.cancelled, false);
  for (const disposable of disposables.splice(0)) {
    disposable.dispose();
  }
  assert.equal(sent?.cancelled, true, "closing the panel cancels the token the request went with");
  answer({ unavailable: "cancelled" });
  assert.equal(await boxes, undefined);
  assert.equal(asked.disposed, true);
});

test("an answered or failed layout ask leaves nothing behind for the panel to cancel", async () => {
  const disposables: Array<{ dispose(): void }> = [{ dispose() {} }];
  const answered = cancellation();
  const placed = { a: { x: 1, y: 2, width: 10, height: 10 } };
  assert.deepEqual(await askLayout(server(async () => ({ boxes: placed })), graph, answered, disposables), placed);
  const failed = cancellation();
  await assert.rejects(askLayout(server(() => Promise.reject(new Error("dot crashed"))), graph, failed, disposables), /dot crashed/);
  assert.equal(disposables.length, 1, "only the panel's own disposable is left");
  for (const asked of [answered, failed]) {
    assert.equal(asked.disposed, true);
    assert.equal(asked.token.cancelled, false);
  }
});
