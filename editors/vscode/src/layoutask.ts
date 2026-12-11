// A diagram panel's ask of the server's Graphviz layout, which the panel closing cancels.
import { LAYOUT_METHOD, type LayoutBox, type LayoutParams, type LayoutResult } from "./protocol";

/** Cancellation is what cancels one ask: its token goes with the request, as a vscode.CancellationTokenSource's does. */
export interface Cancellation<Token> {
  readonly token: Token;
  cancel(): void;
  dispose(): void;
}

/** LayoutServer is the language client as the ask uses it: a request sent with a token that cancels it. */
export interface LayoutServer<Token> {
  sendRequest<R>(method: string, params: unknown, token: Token): Promise<R>;
}

// askLayout answers the boxes the server places the drawing at. While the ask is out its
// cancellation is among the panel's disposables, so a panel closing cancels the request.
export async function askLayout<Token>(
  server: LayoutServer<Token>,
  graph: LayoutParams,
  asked: Cancellation<Token>,
  disposables: Array<{ dispose(): void }>,
): Promise<Record<string, LayoutBox> | undefined> {
  const closed = { dispose: () => asked.cancel() };
  disposables.push(closed);
  try {
    return (await server.sendRequest<LayoutResult>(LAYOUT_METHOD, graph, asked.token)).boxes;
  } finally {
    const at = disposables.indexOf(closed);
    if (at >= 0) {
      disposables.splice(at, 1);
    }
    asked.dispose();
  }
}
