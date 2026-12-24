//! SysML v2 API & Services queries: `scope`, `select` and `where` over a loaded model.

use std::collections::BTreeMap;
use std::fmt;

use serde_json::{Map, Value as Json};

use crate::error::Error;
use crate::wire;

/// The standard's `@type` of a query.
pub const TYPE_QUERY: &str = "Query";
/// The standard's `@type` of a constraint comparing one property.
pub const TYPE_PRIMITIVE_CONSTRAINT: &str = "PrimitiveConstraint";
/// The standard's `@type` of a constraint combining others.
pub const TYPE_COMPOSITE_CONSTRAINT: &str = "CompositeConstraint";

const TYPE_KEY: &str = "@type";

/// How a primitive constraint compares a property with its value.
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum PrimitiveOperator {
    /// `=`: the property equals one of the values.
    Equal,
    /// `>`: the property is greater than the value.
    Greater,
    /// `<`: the property is less than the value.
    Less,
    /// `>=`: the property is at least the value.
    GreaterOrEqual,
    /// `<=`: the property is at most the value.
    LessOrEqual,
    /// `in`: the property is a member of the values.
    In,
    /// `instanceOf`: the element's metaclass (`@type`) conforms to one of the named metaclasses.
    InstanceOf,
}

impl PrimitiveOperator {
    fn parse(text: &str) -> Option<Self> {
        match text {
            "=" => Some(Self::Equal),
            ">" => Some(Self::Greater),
            "<" => Some(Self::Less),
            ">=" => Some(Self::GreaterOrEqual),
            "<=" => Some(Self::LessOrEqual),
            "in" => Some(Self::In),
            "instanceOf" => Some(Self::InstanceOf),
            _ => None,
        }
    }
    fn from_wire(code: i32) -> Result<Self, Error> {
        match wire::PrimitiveOperator::try_from(code) {
            Ok(wire::PrimitiveOperator::Equal) => Ok(Self::Equal),
            Ok(wire::PrimitiveOperator::Greater) => Ok(Self::Greater),
            Ok(wire::PrimitiveOperator::Less) => Ok(Self::Less),
            Ok(wire::PrimitiveOperator::GreaterEqual) => Ok(Self::GreaterOrEqual),
            Ok(wire::PrimitiveOperator::LessEqual) => Ok(Self::LessOrEqual),
            Ok(wire::PrimitiveOperator::In) => Ok(Self::In),
            Ok(wire::PrimitiveOperator::InstanceOf) => Ok(Self::InstanceOf),
            _ => Err(Error::Query(format!(
                "a primitive constraint compares by =, <, <=, >, >=, in or instanceOf, not operator {code}"
            ))),
        }
    }
    fn to_wire(self) -> wire::PrimitiveOperator {
        match self {
            Self::Equal => wire::PrimitiveOperator::Equal,
            Self::Greater => wire::PrimitiveOperator::Greater,
            Self::Less => wire::PrimitiveOperator::Less,
            Self::GreaterOrEqual => wire::PrimitiveOperator::GreaterEqual,
            Self::LessOrEqual => wire::PrimitiveOperator::LessEqual,
            Self::In => wire::PrimitiveOperator::In,
            Self::InstanceOf => wire::PrimitiveOperator::InstanceOf,
        }
    }
    fn text(self) -> &'static str {
        match self {
            Self::Equal => "=",
            Self::Greater => ">",
            Self::Less => "<",
            Self::GreaterOrEqual => ">=",
            Self::LessOrEqual => "<=",
            Self::In => "in",
            Self::InstanceOf => "instanceOf",
        }
    }
    /// Whether the operator compares against exactly one value.
    fn is_ordered(self) -> bool {
        matches!(
            self,
            Self::Greater | Self::Less | Self::GreaterOrEqual | Self::LessOrEqual
        )
    }
}

/// How a composite constraint combines its constraints.
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum CompositeOperator {
    /// Every constraint holds.
    And,
    /// At least one constraint holds.
    Or,
}

impl CompositeOperator {
    fn parse(text: &str) -> Option<Self> {
        match text {
            "and" => Some(Self::And),
            "or" => Some(Self::Or),
            _ => None,
        }
    }
    fn from_wire(code: i32) -> Result<Self, Error> {
        match wire::CompositeOperator::try_from(code) {
            Ok(wire::CompositeOperator::And) => Ok(Self::And),
            Ok(wire::CompositeOperator::Or) => Ok(Self::Or),
            _ => Err(Error::Query(format!(
                "a composite constraint combines by and or or, not operator {code}"
            ))),
        }
    }
    fn to_wire(self) -> wire::CompositeOperator {
        match self {
            Self::And => wire::CompositeOperator::And,
            Self::Or => wire::CompositeOperator::Or,
        }
    }
}

/// A query's `where`: one property compared, or several constraints combined.
#[derive(Clone, Debug, PartialEq)]
pub enum Constraint {
    /// Compare one property with values, written as the strings the standard compares.
    Primitive {
        /// Hold where the comparison does not.
        inverse: bool,
        /// The property compared.
        property: String,
        /// The comparison.
        operator: PrimitiveOperator,
        /// The values compared against.
        values: Vec<String>,
    },
    /// Combine constraints.
    Composite {
        /// How they combine.
        operator: CompositeOperator,
        /// The constraints combined; never empty.
        constraints: Vec<Constraint>,
    },
}

impl Constraint {
    /// `property = value`.
    pub fn equals(property: impl Into<String>, value: impl Into<String>) -> Self {
        Self::compare(property, PrimitiveOperator::Equal, vec![value.into()])
    }
    /// `property` equals any of `values`.
    pub fn one_of<I, S>(property: impl Into<String>, values: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        Self::compare(
            property,
            PrimitiveOperator::Equal,
            values.into_iter().map(Into::into).collect(),
        )
    }
    /// `property > value`.
    pub fn greater(property: impl Into<String>, value: impl Into<String>) -> Self {
        Self::compare(property, PrimitiveOperator::Greater, vec![value.into()])
    }
    /// `property < value`.
    pub fn less(property: impl Into<String>, value: impl Into<String>) -> Self {
        Self::compare(property, PrimitiveOperator::Less, vec![value.into()])
    }
    /// `property >= value`.
    pub fn greater_or_equal(property: impl Into<String>, value: impl Into<String>) -> Self {
        Self::compare(
            property,
            PrimitiveOperator::GreaterOrEqual,
            vec![value.into()],
        )
    }
    /// `property <= value`.
    pub fn less_or_equal(property: impl Into<String>, value: impl Into<String>) -> Self {
        Self::compare(property, PrimitiveOperator::LessOrEqual, vec![value.into()])
    }
    /// `property in values`: the property is a member of `values`.
    pub fn member_of<I, S>(property: impl Into<String>, values: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        Self::compare(
            property,
            PrimitiveOperator::In,
            values.into_iter().map(Into::into).collect(),
        )
    }
    /// `@type instanceOf metaclasses`: the element's metaclass conforms to any of them
    /// ("Usage", "Feature", "Element", …).
    pub fn instance_of<I, S>(metaclasses: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        Self::compare(
            "@type",
            PrimitiveOperator::InstanceOf,
            metaclasses.into_iter().map(Into::into).collect(),
        )
    }
    fn compare(
        property: impl Into<String>,
        operator: PrimitiveOperator,
        values: Vec<String>,
    ) -> Self {
        Self::Primitive {
            inverse: false,
            property: property.into(),
            operator,
            values,
        }
    }
    /// Every one of `constraints`.
    pub fn and(constraints: impl IntoIterator<Item = Constraint>) -> Self {
        Self::Composite {
            operator: CompositeOperator::And,
            constraints: constraints.into_iter().collect(),
        }
    }
    /// Any of `constraints`.
    pub fn or(constraints: impl IntoIterator<Item = Constraint>) -> Self {
        Self::Composite {
            operator: CompositeOperator::Or,
            constraints: constraints.into_iter().collect(),
        }
    }
    /// The same primitive comparison, holding where it does not; a composite is unchanged.
    pub fn inverted(self) -> Self {
        match self {
            Self::Primitive {
                inverse,
                property,
                operator,
                values,
            } => Self::Primitive {
                inverse: !inverse,
                property,
                operator,
                values,
            },
            composite => composite,
        }
    }

    fn to_wire(&self) -> Result<wire::Constraint, Error> {
        use wire::constraint::Constraint as Kind;
        Ok(wire::Constraint {
            constraint: Some(match self {
                Self::Primitive {
                    inverse,
                    property,
                    operator,
                    values,
                } => {
                    if property.is_empty() {
                        return Err(Error::Query(
                            "a primitive constraint names one property, not an empty one"
                                .to_owned(),
                        ));
                    }
                    check_operand(*operator, property, values)?;
                    Kind::Primitive(wire::PrimitiveConstraint {
                        inverse: *inverse,
                        property: property.clone(),
                        operator: operator.to_wire() as i32,
                        value: values.clone(),
                    })
                }
                Self::Composite {
                    operator,
                    constraints,
                } => {
                    if constraints.len() < 2 {
                        return Err(Error::Query(
                            "a composite constraint combines at least two constraints".to_owned(),
                        ));
                    }
                    Kind::Composite(wire::CompositeConstraint {
                        operator: operator.to_wire() as i32,
                        constraint: constraints
                            .iter()
                            .map(Constraint::to_wire)
                            .collect::<Result<_, _>>()?,
                    })
                }
            }),
        })
    }

    fn from_json(payload: &Json) -> Result<Self, Error> {
        let Json::Object(object) = payload else {
            return Err(Error::Query(format!(
                "a constraint is an object, not {}",
                json_kind(payload)
            )));
        };
        let declared = match object.get(TYPE_KEY) {
            Some(Json::String(declared)) => declared.as_str(),
            Some(other) => {
                return Err(Error::Query(format!(
                    "unknown constraint type {other}; the standard's constraints are \
                     {TYPE_PRIMITIVE_CONSTRAINT} and {TYPE_COMPOSITE_CONSTRAINT}"
                )))
            }
            None if object.contains_key("constraint") => TYPE_COMPOSITE_CONSTRAINT,
            None => TYPE_PRIMITIVE_CONSTRAINT,
        };
        match declared {
            TYPE_PRIMITIVE_CONSTRAINT => Self::primitive_from_json(object),
            TYPE_COMPOSITE_CONSTRAINT => Self::composite_from_json(object),
            other => Err(Error::Query(format!(
                "unknown constraint type {other:?}; the standard's constraints are \
                 {TYPE_PRIMITIVE_CONSTRAINT} and {TYPE_COMPOSITE_CONSTRAINT}"
            ))),
        }
    }

    fn primitive_from_json(object: &Map<String, Json>) -> Result<Self, Error> {
        reject_unknown(
            object,
            &[TYPE_KEY, "@id", "inverse", "property", "operator", "value"],
            TYPE_PRIMITIVE_CONSTRAINT,
        )?;
        let operator = object
            .get("operator")
            .and_then(Json::as_str)
            .and_then(PrimitiveOperator::parse)
            .ok_or_else(|| {
                Error::Query(format!(
                    "unknown primitive operator {}; expected one of <, <=, =, >, >=, in, instanceOf",
                    shown(object.get("operator"))
                ))
            })?;
        let property = match object.get("property") {
            Some(Json::String(name)) if !name.is_empty() => name.clone(),
            other => {
                return Err(Error::Query(format!(
                    "a primitive constraint names one property, not {}",
                    shown(other)
                )))
            }
        };
        let inverse = match object.get("inverse") {
            None | Some(Json::Null) => false,
            Some(Json::Bool(inverse)) => *inverse,
            Some(other) => {
                return Err(Error::Query(format!(
                    "a constraint's inverse is true or false, not {other}"
                )))
            }
        };
        let values = match object.get("value") {
            None | Some(Json::Null) => Vec::new(),
            Some(Json::Array(values)) if operator.is_ordered() && values.len() != 1 => {
                return Err(Error::Query(format!(
                    "{} on {property:?} compares against one value, not a list of {}",
                    operator.text(),
                    values.len()
                )))
            }
            Some(Json::Array(values)) if operator == PrimitiveOperator::InstanceOf => values
                .iter()
                .map(metaclass_name)
                .collect::<Result<_, _>>()?,
            Some(Json::Array(values)) => values.iter().map(compared).collect::<Result<_, _>>()?,
            Some(value) if operator == PrimitiveOperator::In => {
                return Err(Error::Query(format!(
                    "in on {property:?} compares against a list of values, not {value}"
                )))
            }
            Some(value) if operator == PrimitiveOperator::InstanceOf => {
                vec![metaclass_name(value)?]
            }
            Some(value) => vec![compared(value)?],
        };
        check_operand(operator, &property, &values)?;
        Ok(Self::Primitive {
            inverse,
            property,
            operator,
            values,
        })
    }

    fn composite_from_json(object: &Map<String, Json>) -> Result<Self, Error> {
        reject_unknown(
            object,
            &[TYPE_KEY, "@id", "constraint", "operator"],
            TYPE_COMPOSITE_CONSTRAINT,
        )?;
        let operator = object
            .get("operator")
            .and_then(Json::as_str)
            .and_then(CompositeOperator::parse)
            .ok_or_else(|| {
                Error::Query(format!(
                    "unknown composite operator {}; expected one of and, or",
                    shown(object.get("operator"))
                ))
            })?;
        let constraints = match object.get("constraint") {
            Some(Json::Array(nested)) if nested.len() == 1 => {
                return Err(Error::Query(
                    "a composite constraint combines at least two constraints, got one; \
                     write the constraint on its own"
                        .to_owned(),
                ))
            }
            Some(Json::Array(nested)) if !nested.is_empty() => nested
                .iter()
                .map(Constraint::from_json)
                .collect::<Result<_, _>>()?,
            other => {
                return Err(Error::Query(format!(
                    "a composite constraint combines a non-empty list of constraints, not {}",
                    shown(other)
                )))
            }
        };
        Ok(Self::Composite {
            operator,
            constraints,
        })
    }
}

/// A query over a loaded model: which elements, which properties, which constraint they
/// meet, and which properties they are sorted by.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Query {
    /// Qualified names of the elements to consider; empty is the whole model.
    pub scope: Vec<String>,
    /// Properties to report; empty reports every one.
    pub select: Vec<String>,
    /// Constraint the selected elements meet.
    pub filter: Option<Constraint>,
    /// Properties the selected elements are sorted by, in order of precedence, each
    /// ascending; empty keeps declaration order.
    pub order_by: Vec<String>,
}

/// Checks a constraint's values have the shape its operator compares against: the ordered
/// comparisons one value, `in` at least one, `instanceOf` non-empty metaclass names on `@type`.
fn check_operand(
    operator: PrimitiveOperator,
    property: &str,
    values: &[String],
) -> Result<(), Error> {
    match operator {
        _ if operator.is_ordered() && values.len() != 1 => Err(Error::Query(format!(
            "{} on {property:?} compares against one value, got {}",
            operator.text(),
            values.len()
        ))),
        PrimitiveOperator::In if values.is_empty() => Err(Error::Query(format!(
            "in on {property:?} has no values to be a member of"
        ))),
        PrimitiveOperator::InstanceOf if property != "@type" => Err(Error::Query(format!(
            "instanceOf applies to \"@type\", the element's metaclass, not to {property:?}"
        ))),
        PrimitiveOperator::InstanceOf
            if values.iter().any(String::is_empty) || values.is_empty() =>
        {
            Err(Error::Query(
                "instanceOf on \"@type\" compares against a metaclass name, not an empty one"
                    .to_owned(),
            ))
        }
        _ => Ok(()),
    }
}

impl Query {
    /// The query over the whole model reporting every property.
    pub fn new() -> Self {
        Self::default()
    }
    /// The same query considering `scope` too.
    pub fn scope<I, S>(mut self, scope: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        self.scope.extend(scope.into_iter().map(Into::into));
        self
    }
    /// The same query reporting `properties` too.
    pub fn select<I, S>(mut self, properties: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        self.select.extend(properties.into_iter().map(Into::into));
        self
    }
    /// The same query with `constraint` as its `where`.
    pub fn filter(mut self, constraint: Constraint) -> Self {
        self.filter = Some(constraint);
        self
    }
    /// The same query sorted by `properties` too, after any it already sorts by.
    pub fn order_by<I, S>(mut self, properties: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        self.order_by.extend(properties.into_iter().map(Into::into));
        self
    }

    /// Read the standard's JSON `Query` object, so a cookbook payload works verbatim.
    pub fn from_json(payload: &Json) -> Result<Self, Error> {
        let Json::Object(object) = payload else {
            return Err(Error::Query(format!(
                "a query is an object, not {}",
                json_kind(payload)
            )));
        };
        match object.get(TYPE_KEY) {
            None => {}
            Some(Json::String(declared)) if declared == TYPE_QUERY => {}
            Some(other) => {
                return Err(Error::Query(format!(
                    "expected a {TYPE_QUERY:?} payload, got {other}"
                )))
            }
        }
        let mut unknown: Vec<&str> = object
            .keys()
            .map(String::as_str)
            .filter(|key| {
                !matches!(
                    *key,
                    TYPE_KEY | "@id" | "owningProject" | "scope" | "select" | "where" | "orderBy"
                )
            })
            .collect();
        if !unknown.is_empty() {
            unknown.sort_unstable();
            return Err(Error::Query(format!(
                "a query has no {}; the standard's query is scope, select, where and orderBy",
                unknown.join(", ")
            )));
        }
        let scope = entries("scope", object.get("scope"))?
            .into_iter()
            .map(scope_id)
            .collect::<Result<_, _>>()?;
        let select = entries("select", object.get("select"))?
            .into_iter()
            .map(|entry| match entry {
                Json::String(name) => Ok(name.clone()),
                other => Err(Error::Query(format!(
                    "a selected property is a name, not {other}"
                ))),
            })
            .collect::<Result<_, _>>()?;
        let filter = match object.get("where") {
            None | Some(Json::Null) => None,
            Some(constraint) => Some(Constraint::from_json(constraint)?),
        };
        let order_by = entries("orderBy", object.get("orderBy"))?
            .into_iter()
            .map(|entry| match entry {
                Json::String(name) => Ok(name.clone()),
                other => Err(Error::Query(format!(
                    "a sort property is a name, not {other}"
                ))),
            })
            .collect::<Result<_, _>>()?;
        Ok(Self {
            scope,
            select,
            filter,
            order_by,
        })
    }

    pub(crate) fn to_wire(&self) -> Result<wire::Query, Error> {
        Ok(wire::Query {
            scope: self.scope.clone(),
            select: self.select.clone(),
            r#where: self.filter.as_ref().map(Constraint::to_wire).transpose()?,
            order_by: self.order_by.clone(),
        })
    }
}

impl TryFrom<wire::Query> for Query {
    type Error = Error;

    fn try_from(query: wire::Query) -> Result<Self, Error> {
        Ok(Self {
            scope: query.scope,
            select: query.select,
            filter: query.r#where.map(Constraint::try_from).transpose()?,
            order_by: query.order_by,
        })
    }
}

impl TryFrom<wire::Constraint> for Constraint {
    type Error = Error;

    fn try_from(constraint: wire::Constraint) -> Result<Self, Error> {
        use wire::constraint::Constraint as Kind;
        match constraint.constraint {
            Some(Kind::Primitive(primitive)) => Ok(Self::Primitive {
                inverse: primitive.inverse,
                property: primitive.property,
                operator: PrimitiveOperator::from_wire(primitive.operator)?,
                values: primitive.value,
            }),
            Some(Kind::Composite(composite)) => Ok(Self::Composite {
                operator: CompositeOperator::from_wire(composite.operator)?,
                constraints: composite
                    .constraint
                    .into_iter()
                    .map(Self::try_from)
                    .collect::<Result<_, _>>()?,
            }),
            None => Err(Error::Query(
                "a constraint is primitive or composite; this one is neither".to_owned(),
            )),
        }
    }
}

/// One element a query selected, with the properties it reported as their string forms.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct QueryElement {
    /// Qualified name.
    pub id: String,
    /// The standard's element type, such as `PartUsage`.
    pub element_type: String,
    /// The path a held object is answered under (`Garage::car.wheels[2]`); empty
    /// for a declared element.
    pub path: String,
    /// Selected properties by name.
    pub properties: BTreeMap<String, String>,
}

impl QueryElement {
    /// A reported property.
    pub fn get(&self, property: &str) -> Option<&str> {
        self.properties.get(property).map(String::as_str)
    }
}

/// The answer to a `Query` RPC: selected elements plus the optional `QVTSView::QueryResult` view.
#[derive(Clone, Debug, PartialEq)]
pub struct QueryAnswer {
    /// Elements selected by the query.
    pub elements: Vec<QueryElement>,
    /// The answer as SysML text when `as_view` was requested (`query_result_view` capability);
    /// empty otherwise.
    pub result_view: String,
    wire: wire::QueryResponse,
}

impl QueryAnswer {
    pub(crate) fn from_wire(wire: wire::QueryResponse) -> Self {
        let result_view = wire.result_view.clone();
        let elements = elements_of(wire.clone());
        Self {
            elements,
            result_view,
            wire,
        }
    }

    /// The `QueryResponse` this was built from.
    pub fn wire(&self) -> &wire::QueryResponse {
        &self.wire
    }
}

impl From<QueryElement> for wire::QueryResultElement {
    fn from(element: QueryElement) -> Self {
        Self {
            id: element.id,
            r#type: element.element_type,
            path: element.path,
            properties: element.properties.into_iter().collect(),
        }
    }
}

impl fmt::Display for QueryElement {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if !self.path.is_empty() {
            write!(f, "{} ", self.path)?;
        }
        write!(f, "{} ({})", self.id, self.element_type)
    }
}

pub(crate) fn elements_of(response: wire::QueryResponse) -> Vec<QueryElement> {
    response
        .elements
        .into_iter()
        .map(|element| QueryElement {
            id: element.id,
            element_type: element.r#type,
            path: element.path,
            properties: element.properties.into_iter().collect(),
        })
        .collect()
}

fn reject_unknown(object: &Map<String, Json>, known: &[&str], what: &str) -> Result<(), Error> {
    let mut unknown: Vec<&str> = object
        .keys()
        .map(String::as_str)
        .filter(|key| !known.contains(key))
        .collect();
    if unknown.is_empty() {
        return Ok(());
    }
    unknown.sort_unstable();
    Err(Error::Query(format!(
        "a {what} has no {}",
        unknown.join(", ")
    )))
}

fn entries<'a>(field: &str, value: Option<&'a Json>) -> Result<Vec<&'a Json>, Error> {
    match value {
        None | Some(Json::Null) => Ok(Vec::new()),
        Some(Json::Array(items)) => Ok(items.iter().collect()),
        Some(item @ (Json::String(_) | Json::Object(_))) => Ok(vec![item]),
        Some(other) => Err(Error::Query(format!(
            "{field} is a list, not {}",
            json_kind(other)
        ))),
    }
}

fn scope_id(entry: &Json) -> Result<String, Error> {
    match entry {
        Json::String(id) => Ok(id.clone()),
        Json::Object(reference) => match reference.get("@id") {
            Some(Json::String(id)) => Ok(id.clone()),
            _ => Err(scope_error(entry)),
        },
        _ => Err(scope_error(entry)),
    }
}

fn scope_error(entry: &Json) -> Error {
    Error::Query(format!(
        "a scope entry is an element's qualified name or a {{\"@id\": ...}} reference, not {entry}"
    ))
}

fn compared(value: &Json) -> Result<String, Error> {
    match value {
        Json::Bool(flag) => Ok(flag.to_string()),
        Json::String(text) => Ok(text.clone()),
        Json::Number(number) => Ok(number.to_string()),
        other => Err(Error::Query(format!("cannot compare against {other}"))),
    }
}

fn metaclass_name(value: &Json) -> Result<String, Error> {
    match value {
        Json::String(name) if !name.is_empty() => Ok(name.clone()),
        other => Err(Error::Query(format!(
            "instanceOf compares against a metaclass name, not {}",
            json_kind(other)
        ))),
    }
}

fn shown(value: Option<&Json>) -> String {
    value.map_or_else(|| "none".to_owned(), Json::to_string)
}

fn json_kind(value: &Json) -> &'static str {
    match value {
        Json::Null => "null",
        Json::Bool(_) => "a boolean",
        Json::Number(_) => "a number",
        Json::String(_) => "a string",
        Json::Array(_) => "a list",
        Json::Object(_) => "an object",
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn cookbook_payload_reads_as_the_typed_query() {
        let payload = json!({
            "@type": "Query",
            "select": ["name", "owner"],
            "scope": [{"@id": "P::a"}, "P::b"],
            "where": {"@type": "CompositeConstraint", "operator": "or", "constraint": [
                {"property": "name", "operator": "=", "value": ["a", 1, true]},
                {"@type": "PrimitiveConstraint", "property": "x", "operator": ">", "value": 2.5, "inverse": true}
            ]}
        });
        let typed = Query::new()
            .scope(["P::a", "P::b"])
            .select(["name", "owner"])
            .filter(Constraint::or([
                Constraint::one_of("name", ["a", "1", "true"]),
                Constraint::greater("x", "2.5").inverted(),
            ]));
        assert_eq!(Query::from_json(&payload).unwrap(), typed);
        let wire = typed.to_wire().unwrap();
        assert_eq!(wire.scope, ["P::a", "P::b"]);
        let Some(wire::constraint::Constraint::Composite(composite)) =
            wire.r#where.unwrap().constraint
        else {
            panic!("composite expected");
        };
        assert_eq!(composite.operator, wire::CompositeOperator::Or as i32);
        assert_eq!(composite.constraint.len(), 2);
    }

    #[test]
    fn malformed_payloads_are_refused() {
        for (payload, needle) in [
            (json!([]), "a query is an object"),
            (json!({"@type": "Element"}), "expected a \"Query\""),
            (json!({"from": 1}), "a query has no from"),
            (json!({"select": [1]}), "a selected property is a name"),
            (json!({"scope": [3]}), "a scope entry"),
            (json!({"select": 3}), "select is a list"),
            (
                json!({"where": {"property": "x", "operator": "!="}}),
                "unknown primitive operator",
            ),
            (
                json!({"where": {"property": "", "operator": "="}}),
                "names one property",
            ),
            (
                json!({"where": {"operator": "and", "constraint": []}}),
                "non-empty list",
            ),
            (
                json!({"where": {"operator": "xor", "constraint": [{}]}}),
                "unknown composite operator",
            ),
            (
                json!({"where": {"@type": "Other"}}),
                "unknown constraint type",
            ),
            (
                json!({"where": {"property": "x", "operator": "=", "value": [null]}}),
                "cannot compare",
            ),
            (
                json!({"where": {"property": "x", "operator": "=", "extra": 1}}),
                "has no extra",
            ),
        ] {
            let error = Query::from_json(&payload).unwrap_err();
            assert!(matches!(error, Error::Query(_)), "{payload}: {error}");
            assert!(error.to_string().contains(needle), "{payload}: {error}");
        }
    }

    #[test]
    fn empty_typed_constraints_are_refused_before_sending() {
        assert!(Query::new().filter(Constraint::and([])).to_wire().is_err());
        assert!(Query::new()
            .filter(Constraint::equals("", "a"))
            .to_wire()
            .is_err());
    }

    #[test]
    fn every_standard_operator_reads_and_writes() {
        for (text, value, operator, values) in [
            ("<=", json!(2), PrimitiveOperator::LessOrEqual, vec!["2"]),
            (">=", json!(4), PrimitiveOperator::GreaterOrEqual, vec!["4"]),
            ("<", json!("*"), PrimitiveOperator::Less, vec!["*"]),
            ("<", json!(["3"]), PrimitiveOperator::Less, vec!["3"]),
            (">", json!(1.5), PrimitiveOperator::Greater, vec!["1.5"]),
            (
                "in",
                json!(["PartUsage", "AttributeUsage"]),
                PrimitiveOperator::In,
                vec!["PartUsage", "AttributeUsage"],
            ),
            (
                "instanceOf",
                json!("Usage"),
                PrimitiveOperator::InstanceOf,
                vec!["Usage"],
            ),
            (
                "instanceOf",
                json!(["Usage", "Definition"]),
                PrimitiveOperator::InstanceOf,
                vec!["Usage", "Definition"],
            ),
        ] {
            let property = if matches!(
                operator,
                PrimitiveOperator::In | PrimitiveOperator::InstanceOf
            ) {
                "@type"
            } else {
                "multiplicityLower"
            };
            let query = Query::from_json(
                &json!({"where": {"operator": text, "property": property, "value": value}}),
            )
            .unwrap();
            let expected = Constraint::Primitive {
                inverse: false,
                property: property.to_owned(),
                operator,
                values: values.iter().map(|v| v.to_string()).collect(),
            };
            assert_eq!(query.filter, Some(expected.clone()), "{text}");
            let wire = query.to_wire().unwrap();
            let Some(wire::constraint::Constraint::Primitive(primitive)) =
                wire.r#where.unwrap().constraint
            else {
                panic!("primitive expected");
            };
            assert_eq!(primitive.operator, operator.to_wire() as i32, "{text}");
            assert_eq!(primitive.value, values, "{text}");
            assert_eq!(
                Constraint::try_from(wire::Constraint {
                    constraint: Some(wire::constraint::Constraint::Primitive(primitive))
                })
                .unwrap(),
                expected
            );
        }
    }

    #[test]
    fn operands_of_the_wrong_shape_are_refused() {
        for (payload, needle) in [
            (
                json!({"where": {"operator": "<=", "property": "multiplicityLower", "value": [1, 2]}}),
                "compares against one value, not a list of 2",
            ),
            (
                json!({"where": {"operator": ">=", "property": "multiplicityLower"}}),
                "compares against one value, got 0",
            ),
            (
                json!({"where": {"operator": "<", "property": "multiplicityLower", "value": []}}),
                "compares against one value, not a list of 0",
            ),
            (
                json!({"where": {"operator": "in", "property": "@type", "value": "PartUsage"}}),
                "compares against a list of values",
            ),
            (
                json!({"where": {"operator": "in", "property": "@type", "value": []}}),
                "has no values to be a member of",
            ),
            (
                json!({"where": {"operator": "instanceOf", "property": "name", "value": "Usage"}}),
                "instanceOf applies to \"@type\"",
            ),
            (
                json!({"where": {"operator": "instanceOf", "property": "@type", "value": ["Usage", ""]}}),
                "metaclass name",
            ),
            (
                json!({"where": {"operator": "instanceOf", "property": "@type", "value": 7}}),
                "metaclass name",
            ),
            (
                json!({"where": {"operator": "instanceOf", "property": "@type", "value": ["Usage", 7]}}),
                "metaclass name",
            ),
            (
                json!({"where": {"operator": "=<", "property": "multiplicityLower", "value": 1}}),
                "expected one of <, <=, =, >, >=, in, instanceOf",
            ),
            (
                json!({"where": {"operator": "and", "constraint": [{"operator": "=", "property": "name", "value": "x"}]}}),
                "at least two constraints, got one",
            ),
            (json!({"orderBy": 7}), "orderBy is a list"),
            (json!({"orderBy": [42]}), "a sort property is a name"),
        ] {
            let error = Query::from_json(&payload).unwrap_err();
            assert!(error.to_string().contains(needle), "{payload}: {error}");
        }
        assert!(Query::new()
            .filter(Constraint::member_of("@type", Vec::<String>::new()))
            .to_wire()
            .is_err());
        assert!(Query::new()
            .filter(Constraint::less_or_equal("multiplicityLower", "1"))
            .to_wire()
            .is_ok());
        assert!(Query::new()
            .filter(Constraint::and([Constraint::equals("name", "x")]))
            .to_wire()
            .is_err());
    }

    #[test]
    fn order_by_reads_and_writes() {
        let query =
            Query::from_json(&json!({"@type": "Query", "orderBy": ["@type", "name"]})).unwrap();
        assert_eq!(query, Query::new().order_by(["@type", "name"]));
        assert_eq!(query.to_wire().unwrap().order_by, ["@type", "name"]);
        assert!(Query::from_json(&json!({"scope": ["Demo"]}))
            .unwrap()
            .order_by
            .is_empty());
    }
}
