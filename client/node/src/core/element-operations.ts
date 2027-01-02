/**
 * Invoking the operations the KerML and SysML metamodels declare.
 *
 * The `InvokeElementOperation` RPC evaluates one operation of an element's
 * metaclass by its specification name — `specializes`, `allSupertypes`,
 * `inheritedMemberships`, `resolve`, `directionOf`, `isSubactionUsage`, ... —
 * by the body the specification gives it, over the model with its implied
 * relationships included. Arguments are given by parameter name and results
 * are spelled as `elementProperties` spells property values.
 */

import { create } from "@bufbuild/protobuf";
import {
  type ElementOperationArgument,
  ElementOperationArgumentSchema,
  type ElementPropertyValue,
  ElementPropertyValueSchema,
  type InvokeElementOperationResponse,
} from "../generated/sysml_pb.js";
import {
  ElementIdentity,
  ExcludedDocument,
  type PropertyValue,
  elementIdentityOf,
  propertyValueOf,
} from "./element-properties.js";

/**
 * One argument value: an element (an identity an answer carried, or anything with its `id`),
 * a string (an element's qualified name or id for an element parameter, an enumeration
 * literal, or a String), a boolean, or an integer (`-1` for an unbounded upper bound `*`).
 */
export type OperationArgumentValue =
  | ElementIdentity
  | { readonly id: string }
  | string
  | boolean
  | number
  | bigint;

/**
 * Arguments by parameter name (`supertype`, `excludeImplied`). An array gives a collection
 * its values; `undefined` or `null` leaves the parameter out, which is null.
 */
export type OperationArguments = Readonly<
  Record<
    string,
    | OperationArgumentValue
    | readonly OperationArgumentValue[]
    | null
    | undefined
  >
>;

/** What one operation returned for an element. */
export class OperationResult {
  /** The element the operation was invoked on. */
  readonly element: ElementIdentity;
  /** The operation's specification name (`inheritedMemberships`). */
  readonly name: string;
  /** The metaclass declaring the operation (`Type`); empty when the element's metaclass declares no such operation. */
  readonly definingClass: string;
  /** Whether the operation returns a collection. */
  readonly many: boolean;
  /** The returned values in order; empty for an empty collection or null. */
  readonly values: readonly PropertyValue[];
  /**
   * Why there is no answer: the metaclass declares no such operation, the arguments do not
   * fit its parameters, or OpenSysML cannot evaluate it for the element. Empty when answered.
   */
  readonly unsupported: string;
  /** The documents the model was read without; empty when the whole model was read. */
  readonly excludedDocuments: readonly ExcludedDocument[];

  constructor(fields: {
    element: ElementIdentity;
    name: string;
    definingClass?: string;
    many?: boolean;
    values?: readonly PropertyValue[];
    unsupported?: string;
    excludedDocuments?: readonly ExcludedDocument[];
  }) {
    this.element = fields.element;
    this.name = fields.name;
    this.definingClass = fields.definingClass ?? "";
    this.many = fields.many ?? false;
    this.values = fields.values ?? [];
    this.unsupported = fields.unsupported ?? "";
    this.excludedDocuments = fields.excludedDocuments ?? [];
  }

  /** Whether the operation was answered, with or without values. */
  get supported(): boolean {
    return this.unsupported === "";
  }

  /** The one value of a single-valued result, `undefined` when it is null. */
  get value(): PropertyValue | undefined {
    return this.values[0];
  }

  /** The element references among the values, in order. */
  get elements(): ElementIdentity[] {
    return this.values.filter(
      (value): value is ElementIdentity => value instanceof ElementIdentity,
    );
  }
}

function argumentValueOf(
  name: string,
  value: OperationArgumentValue,
): ElementPropertyValue {
  switch (typeof value) {
    case "string":
      return create(ElementPropertyValueSchema, {
        value: { case: "stringValue", value },
      });
    case "boolean":
      return create(ElementPropertyValueSchema, {
        value: { case: "boolValue", value },
      });
    case "bigint":
      return create(ElementPropertyValueSchema, {
        value: { case: "intValue", value },
      });
    case "number":
      return Number.isInteger(value)
        ? create(ElementPropertyValueSchema, {
            value: { case: "intValue", value: BigInt(value) },
          })
        : create(ElementPropertyValueSchema, {
            value: { case: "realValue", value },
          });
    default:
      if (
        typeof (value as { id?: unknown } | null)?.id === "string" &&
        value.id !== ""
      ) {
        return create(ElementPropertyValueSchema, {
          value: { case: "element", value: { id: value.id } },
        });
      }
      throw new TypeError(
        `argument ${name} is an element, string, boolean or number`,
      );
  }
}

/** Encodes arguments by parameter name, leaving out those given as `undefined` or `null`. */
export function operationArgumentsOf(
  operationArguments: OperationArguments,
): ElementOperationArgument[] {
  const encoded: ElementOperationArgument[] = [];
  for (const [name, given] of Object.entries(operationArguments)) {
    if (given === undefined || given === null) {
      continue;
    }
    const values: readonly OperationArgumentValue[] = Array.isArray(given)
      ? given
      : [given as OperationArgumentValue];
    encoded.push(
      create(ElementOperationArgumentSchema, {
        name,
        values: values.map((value) => argumentValueOf(name, value)),
      }),
    );
  }
  return encoded;
}

/** Decodes an `InvokeElementOperationResponse` the service answered without error. */
export function operationResultOf(
  response: InvokeElementOperationResponse,
): OperationResult {
  const result = response.result;
  return new OperationResult({
    element: elementIdentityOf(response.element),
    name: result?.name ?? "",
    definingClass: result?.definingClass ?? "",
    many: result?.many ?? false,
    values: (result?.values ?? []).map(propertyValueOf),
    unsupported: result?.unsupported ?? "",
    excludedDocuments: response.excludedDocuments.map(
      (excluded) =>
        new ExcludedDocument({
          document: excluded.document,
          error: excluded.error,
        }),
    ),
  });
}
