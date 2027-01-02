//! Invoking the operations the KerML and SysML metamodels declare.
//!
//! The `InvokeElementOperation` RPC evaluates one operation of an element's
//! metaclass by its specification name — `specializes`, `allSupertypes`,
//! `inheritedMemberships`, `resolve`, `directionOf`, `isSubactionUsage`, ... —
//! by the body the specification gives it, over the model with its implied
//! relationships included. Arguments are given by parameter name and results
//! are spelled as an element's property values are.

use crate::element_properties::{
    element_identity_of, property_value_of, ElementIdentity, ExcludedDocument, PropertyValue,
};
use crate::wire;

/// The value of one parameter of an operation. A parameter given no argument
/// is null, or empty for a collection.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct OperationArgument {
    /// The parameter's specification name (`supertype`, `excludeImplied`).
    pub name: String,
    /// One value for a single-valued parameter, any number for a collection.
    pub values: Vec<PropertyValue>,
}

impl OperationArgument {
    /// Elements as an argument, each named by its qualified name or by the
    /// id an [`ElementIdentity`] carried.
    pub fn elements(name: &str, elements: &[&str]) -> Self {
        Self {
            name: name.to_owned(),
            values: elements
                .iter()
                .map(|element| {
                    PropertyValue::Element(ElementIdentity {
                        id: (*element).to_owned(),
                        ..ElementIdentity::default()
                    })
                })
                .collect(),
        }
    }
    /// A Boolean argument.
    pub fn bool(name: &str, value: bool) -> Self {
        Self {
            name: name.to_owned(),
            values: vec![PropertyValue::Bool(value)],
        }
    }
    /// A String argument, or an enumeration literal (`public`, `in`).
    pub fn string(name: &str, value: &str) -> Self {
        Self {
            name: name.to_owned(),
            values: vec![PropertyValue::String(value.to_owned())],
        }
    }
    /// An Integer argument; an unbounded upper bound (`*`) is `-1`.
    pub fn int(name: &str, value: i64) -> Self {
        Self {
            name: name.to_owned(),
            values: vec![PropertyValue::Int(value)],
        }
    }
}

/// What one operation returned for an element.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct OperationResult {
    /// The element the operation was invoked on.
    pub element: ElementIdentity,
    /// The operation's specification name (`inheritedMemberships`).
    pub name: String,
    /// The metaclass declaring the operation (`Type`); empty when the
    /// element's metaclass declares no such operation.
    pub defining_class: String,
    /// Whether the operation returns a collection.
    pub many: bool,
    /// The returned values in order; empty for an empty collection or null.
    pub values: Vec<PropertyValue>,
    /// Why there is no answer: the metaclass declares no such operation, the
    /// arguments do not fit its parameters, or OpenSysML cannot evaluate it
    /// for the element. Empty for an operation that is answered.
    pub unsupported: String,
    /// The documents the model was read without; empty when the whole model was read.
    pub excluded_documents: Vec<ExcludedDocument>,
}

impl OperationResult {
    /// Whether the operation was answered, with or without values.
    pub fn supported(&self) -> bool {
        self.unsupported.is_empty()
    }
    /// The one value of a single-valued result; `None` when it is null.
    pub fn value(&self) -> Option<&PropertyValue> {
        self.values.first()
    }
    /// The element references among the values, in order.
    pub fn elements(&self) -> Vec<&ElementIdentity> {
        self.values
            .iter()
            .filter_map(PropertyValue::as_element)
            .collect()
    }
}

pub(crate) fn operation_arguments_wire(
    arguments: &[OperationArgument],
) -> Vec<wire::ElementOperationArgument> {
    use wire::element_property_value::Value;
    arguments
        .iter()
        .map(|argument| wire::ElementOperationArgument {
            name: argument.name.clone(),
            values: argument
                .values
                .iter()
                .map(|value| wire::ElementPropertyValue {
                    value: Some(match value {
                        PropertyValue::Element(element) => Value::Element(wire::ElementRef {
                            id: element.id.clone(),
                            ..Default::default()
                        }),
                        PropertyValue::String(s) => Value::StringValue(s.clone()),
                        PropertyValue::Bool(b) => Value::BoolValue(*b),
                        PropertyValue::Int(i) => Value::IntValue(*i),
                        PropertyValue::Real(r) => Value::RealValue(*r),
                        PropertyValue::Number(n) => Value::Number(n.clone()),
                    }),
                })
                .collect(),
        })
        .collect()
}

pub(crate) fn operation_result_of(
    response: wire::InvokeElementOperationResponse,
) -> OperationResult {
    let result = response.result.unwrap_or_default();
    OperationResult {
        element: response
            .element
            .map(element_identity_of)
            .unwrap_or_default(),
        name: result.name,
        defining_class: result.defining_class,
        many: result.many,
        values: result
            .values
            .into_iter()
            .filter_map(property_value_of)
            .collect(),
        unsupported: result.unsupported,
        excluded_documents: response
            .excluded_documents
            .into_iter()
            .map(|d| ExcludedDocument {
                document: d.document,
                error: d.error,
            })
            .collect(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use wire::element_property_value::Value;

    #[test]
    fn a_response_decodes_into_the_returned_values() {
        let unit = wire::ElementRef {
            id: "EP__Unit".to_owned(),
            qualified_name: "EP::Unit".to_owned(),
            metaclass: "PartDefinition".to_owned(),
        };
        let result = operation_result_of(wire::InvokeElementOperationResponse {
            element: Some(wire::ElementRef {
                id: "EP__Pair".to_owned(),
                qualified_name: "EP::Pair".to_owned(),
                metaclass: "PartDefinition".to_owned(),
            }),
            result: Some(wire::ElementOperationResult {
                name: "allSupertypes".to_owned(),
                defining_class: "Type".to_owned(),
                many: true,
                values: vec![wire::ElementPropertyValue {
                    value: Some(Value::Element(unit)),
                }],
                unsupported: String::new(),
            }),
            error: String::new(),
            excluded_documents: vec![wire::ExcludedDocument {
                document: "broken.sysml".to_owned(),
                error: "broken.sysml:1:1: syntax error".to_owned(),
            }],
        });
        assert_eq!(result.element.to_string(), "EP::Pair");
        assert_eq!(result.defining_class, "Type");
        assert!(result.many && result.supported());
        assert_eq!(result.elements()[0].qualified_name, "EP::Unit");
        assert_eq!(result.excluded_documents.len(), 1);

        let refused = operation_result_of(wire::InvokeElementOperationResponse {
            result: Some(wire::ElementOperationResult {
                name: "evaluate".to_owned(),
                unsupported: "not evaluated".to_owned(),
                ..Default::default()
            }),
            ..Default::default()
        });
        assert!(!refused.supported());
        assert_eq!(refused.value(), None);
    }

    #[test]
    fn arguments_encode_every_value_arm() {
        let mut mixed = OperationArgument::int("upper", -1);
        mixed.values.push(PropertyValue::Real(1.5));
        mixed.values.push(PropertyValue::Number("1e400".to_owned()));
        let encoded = operation_arguments_wire(&[
            OperationArgument::elements("excludedTypes", &["EP::Pair", "e2"]),
            OperationArgument::bool("excludeImplied", true),
            OperationArgument::string("visibility", "public"),
            mixed,
        ]);
        let arms: Vec<(&str, Vec<Value>)> = encoded
            .iter()
            .map(|argument| {
                (
                    argument.name.as_str(),
                    argument
                        .values
                        .iter()
                        .filter_map(|value| value.value.clone())
                        .collect(),
                )
            })
            .collect();
        let element = |id: &str| {
            Value::Element(wire::ElementRef {
                id: id.to_owned(),
                ..Default::default()
            })
        };
        assert_eq!(
            arms,
            vec![
                ("excludedTypes", vec![element("EP::Pair"), element("e2")]),
                ("excludeImplied", vec![Value::BoolValue(true)]),
                ("visibility", vec![Value::StringValue("public".to_owned())]),
                (
                    "upper",
                    vec![
                        Value::IntValue(-1),
                        Value::RealValue(1.5),
                        Value::Number("1e400".to_owned())
                    ]
                ),
            ]
        );
    }
}
