// The webview's side of the server's Graphviz layout: each drawing to place is
// posted to the extension under a number, and settled by the answer of that number.
import type { FromWebview, LayoutBox, LayoutParams } from "../protocol";
import type { PlaceBoxes } from "./autolayout";

/** How long an ask waits for its answer before the panel lays the drawing out itself. */
export const LAYOUT_TIMEOUT_MS = 15000;

export interface LayoutRequests {
  /** Asks for the drawing's boxes; undefined when the server has none to give or does not answer in time. */
  place: PlaceBoxes;
  /** Settles the ask numbered id; an answer to no pending ask is dropped. */
  answer(id: number, boxes: Record<string, LayoutBox> | undefined): void;
}

export function layoutRequests(
  post: (message: FromWebview) => void,
  timeoutMs: number = LAYOUT_TIMEOUT_MS,
): LayoutRequests {
  const pending = new Map<number, (boxes: Record<string, LayoutBox> | undefined) => void>();
  let next = 0;
  const answer = (id: number, boxes: Record<string, LayoutBox> | undefined): void => {
    const settle = pending.get(id);
    pending.delete(id);
    settle?.(boxes);
  };
  const place = (graph: LayoutParams): Promise<Record<string, LayoutBox> | undefined> =>
    new Promise((resolve) => {
      const id = ++next;
      const timer = setTimeout(() => answer(id, undefined), timeoutMs);
      pending.set(id, (boxes) => {
        clearTimeout(timer);
        resolve(boxes);
      });
      post({ type: "layout", id, graph });
    });
  return { place, answer };
}
