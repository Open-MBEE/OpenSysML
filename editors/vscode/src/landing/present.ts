import type { EngineQuantity } from "./model";

/** quantityText is a quantity as the hero prints it: the engine's digits grouped, then the unit. */
export function quantityText(quantity: EngineQuantity): string {
  const grouped = /^-?\d+$/u.test(quantity.magnitude)
    ? BigInt(quantity.magnitude).toLocaleString("en-US")
    : quantity.magnitude;
  return `${grouped} ${quantity.unit}`;
}
