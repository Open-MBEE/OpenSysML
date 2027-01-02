#![allow(missing_docs)]

use std::env;
use std::io::BufRead;
use std::path::PathBuf;
use std::process::Command;
use std::thread;
use std::time::Duration;

use opensysml::{
    wire, Complex, Connection, ElementRead, Error, EvalOptions, Function, Lookup, Magnitude,
    OperationArgument, PropertyValue, Symbol, SymbolOptions, Value, Vector,
    CAPABILITY_ELEMENT_OPERATIONS,
};

fn service_or_skip() -> Option<Connection> {
    match Connection::private() {
        Ok(connection) => Some(connection),
        Err(error) => {
            if env::var("OPENSYSML_REQUIRE_SERVICE").ok().as_deref() == Some("1") {
                panic!("required sysml-grpc service unavailable: {error}");
            }
            eprintln!("skipping service-backed Rust client test: {error}");
            None
        }
    }
}

#[test]
fn parse_eval_and_navigation() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection
        .capabilities()
        .has(opensysml::CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING));
    let model = connection
        .parse_content("package Demo {}", &Default::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    assert!(!model.hash().is_empty());
    assert_eq!(
        model
            .eval("2 + 2")
            .unwrap_or_else(|error| panic!("evaluation failed: {error}")),
        Value::Integer(4)
    );
    assert_eq!(
        model.root().expect("parsed model has a root").kind(),
        "RootNamespace"
    );
    let adopted = connection.model_by_hash(model.hash());
    assert_eq!(adopted.hash(), model.hash());
}

#[test]
fn a_string_spelled_as_a_name_and_as_an_id_is_read_as_the_kind_stated() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(
            "package Col__V__c_pend0 { part marker; } package Col { port def P; part def V { port q : P; port r : P; connection c connect q to r; } }",
            &Default::default(),
        )
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let named = model
        .symbol_by_name("Col__V__c_pend0")
        .unwrap_or_else(|error| panic!("lookup by name failed: {error}"));
    assert_eq!(named.kind(), "package");
    let end = model
        .symbol_by_element_id("Col__V__c_pend0")
        .unwrap_or_else(|error| panic!("lookup by element id failed: {error}"));
    assert_eq!(end.kind(), "connectorEnd");
    assert_eq!(end.id(), "Col__V__c_pend0");
    let connector = model
        .symbol("Col::V::c")
        .unwrap_or_else(|error| panic!("lookup failed: {error}"));
    let kinds: Vec<String> = connector
        .children()
        .unwrap_or_else(|error| panic!("children failed: {error}"))
        .iter()
        .map(|child| child.kind().to_owned())
        .collect();
    assert_eq!(kinds, ["connectorEnd", "connectorEnd"]);
}

#[test]
fn missing_capability_is_legible() {
    let error = Error::MissingCapability {
        capability: "strict_conformance".to_owned(),
        remedy: "upgrade the service".to_owned(),
    };
    assert!(error.to_string().contains("strict_conformance"));
    assert!(error.to_string().contains("upgrade"));
}

#[test]
fn recursive_add_sequence_fields_round_trip() {
    use prost::Message;

    let edit = opensysml::wire::AddSequenceEdit {
        owner: "Demo::A".to_owned(),
        keyword: "then".to_owned(),
        r#ref: String::new(),
        member_kind: "if".to_owned(),
        member_name: String::new(),
        r#type: String::new(),
        after: String::new(),
        condition: "ready".to_owned(),
        value: String::new(),
        target: String::new(),
        via: "port".to_owned(),
        until: "finished".to_owned(),
        body: vec![opensysml::wire::AddSequenceEdit {
            member_kind: "assign".to_owned(),
            target: "x".to_owned(),
            value: "x + 1".to_owned(),
            ..Default::default()
        }],
        else_body: vec![opensysml::wire::AddSequenceEdit {
            keyword: "else".to_owned(),
            r#ref: "done".to_owned(),
            ..Default::default()
        }],
        multiplicity: "[1]".to_owned(),
        parameter: "message".to_owned(),
    };
    let decoded = opensysml::wire::AddSequenceEdit::decode(edit.encode_to_vec().as_slice())
        .expect("recursive sequence edit decodes");
    assert_eq!(decoded, edit);
}

#[test]
fn start_failure_is_legible() {
    let error = Error::ServiceStart("binary exited before reporting an address".to_owned());
    assert!(error.to_string().contains("service start failed"));
    assert!(error.to_string().contains("reporting an address"));
}

#[test]
fn unknown_model_hash_is_a_transport_service_error() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let result = connection.diagnostics("definitely-unknown-model-hash");
    assert!(matches!(
        result,
        Err(Error::Service {
            status: opensysml::Status::NotFound,
            ..
        })
    ));
}

#[test]
fn unknown_model_hash_symbol_is_a_transport_service_error() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let result = connection
        .model_by_hash("no-such-model")
        .symbol("Demo::missing");
    assert!(matches!(
        result,
        Err(Error::Service {
            status: opensysml::Status::NotFound,
            ..
        })
    ));
}

#[test]
fn unknown_model_hash_evaluation_is_a_transport_service_error() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let result = connection.model_by_hash("no-such-model").eval("2 + 2");
    assert!(matches!(
        result,
        Err(Error::Service {
            status: opensysml::Status::NotFound,
            ..
        })
    ));
}

#[test]
fn in_band_evaluation_errors_remain_model_errors() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = match connection.parse_content("package ErrorTest {}", &Default::default()) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    assert!(matches!(model.eval("not valid ((("), Err(Error::Model(_))));
}

#[test]
fn children_leave_out_a_child_the_service_cannot_resolve() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(
            "package P { calc def Add { in a : Integer; in b : Integer; return : Integer[1] = a + b; } }",
            &Default::default(),
        )
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let add = model
        .get("P::Add")
        .unwrap_or_else(|error| panic!("lookup failed: {error}"))
        .expect("P::Add is declared");
    let children = add
        .children()
        .unwrap_or_else(|error| panic!("children failed: {error}"));
    let ids: Vec<&str> = children.iter().map(|child| child.id()).collect();
    assert!(
        ids.contains(&"P::Add::a") && ids.contains(&"P::Add::b"),
        "{ids:?}"
    );
    assert!(model
        .find("Nope")
        .unwrap_or_else(|error| panic!("find failed: {error}"))
        .is_none());
}

const PORTS: &str = "package P {
    port def CmdPort { out attribute cmd; in attribute ack; }
    part def Device { port pOut : CmdPort; port pIn : ~CmdPort; }
}";

/// The direction each of the port definition's two features states, in `cmd`, `ack` order.
fn cmd_and_ack(symbols: &[Symbol]) -> Vec<(&str, &str)> {
    let mut directions: Vec<(&str, &str)> = symbols
        .iter()
        .filter(|symbol| matches!(symbol.name(), "cmd" | "ack"))
        .map(|symbol| (symbol.name(), symbol.direction()))
        .collect();
    directions.sort_by(|a, b| b.0.cmp(a.0));
    directions
}

#[test]
fn a_conjugated_ports_members_state_their_direction_relative_to_the_port() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection
        .capabilities()
        .has(opensysml::CAPABILITY_SYMBOL_MEMBER_DIRECTION));
    let model = connection
        .parse_content(PORTS, &Default::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let members = |name: &str| {
        model
            .symbol_by_name(name)
            .unwrap_or_else(|error| panic!("lookup of {name} failed: {error}"))
            .member_symbols()
            .unwrap_or_else(|error| panic!("members of {name} failed: {error}"))
    };
    assert_eq!(
        cmd_and_ack(&members("P::Device::pIn")),
        [("cmd", "in"), ("ack", "out")]
    );
    assert_eq!(
        cmd_and_ack(&members("P::Device::pOut")),
        [("cmd", "out"), ("ack", "in")]
    );
    // The declaring definition's own listing keeps the directions as written.
    assert_eq!(
        cmd_and_ack(&members("P::CmdPort")),
        [("cmd", "out"), ("ack", "in")]
    );
    let children = model
        .symbol_by_name("P::CmdPort")
        .and_then(|definition| definition.children())
        .unwrap_or_else(|error| panic!("children failed: {error}"));
    assert_eq!(cmd_and_ack(&children), [("cmd", "out"), ("ack", "in")]);
    // A document root lists no members of its own: its declarations are its children.
    let root = model
        .root()
        .unwrap_or_else(|| panic!("the parse has no root"));
    assert!(root.members().is_empty());
    let declared: Vec<String> = root
        .member_symbols()
        .unwrap_or_else(|error| panic!("members of the root failed: {error}"))
        .iter()
        .map(|symbol| symbol.name().to_owned())
        .collect();
    assert_eq!(declared, ["P"]);
}

#[test]
fn a_lookup_naming_the_type_it_reads_a_member_of_reports_the_relative_direction() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(PORTS, &Default::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let direction = |id: &str, member_of: &str| {
        let options = SymbolOptions {
            lookup: Lookup::QualifiedName,
            member_of: member_of.to_owned(),
            ..SymbolOptions::default()
        };
        model
            .symbol_with(id, &options)
            .unwrap_or_else(|error| panic!("lookup of {id} in {member_of} failed: {error}"))
            .direction()
            .to_owned()
    };
    assert_eq!(direction("P::CmdPort::cmd", ""), "out");
    assert_eq!(direction("P::CmdPort::cmd", "P::Device::pIn"), "in");
    assert_eq!(direction("P::CmdPort::ack", "P::Device::pIn"), "out");
    assert_eq!(direction("P::CmdPort::cmd", "P::Device::pOut"), "out");
}

#[test]
fn a_value_the_service_cannot_send_is_unsupported_not_null() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(
            "package F { calc def Unary { in v : Real[1]; return : Real; } \
             calc def Outer { in k : Real[1]; calc inner :> Unary { in :>> v; return : Real = v * k; } \
             return : Unary = inner; } calc outer : Outer; }",
            &Default::default(),
        )
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let result = model
        .evaluate("F::outer(3.0)", &EvalOptions::default())
        .map(|evaluation| evaluation.result);
    assert!(
        matches!(&result, Err(Error::UnsupportedValue(reason)) if reason.contains("function F::Outer::inner")),
        "{result:?}"
    );
}

#[test]
fn instantiate_decodes_feature_values() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = match connection.parse_content(
        "package Demo { part def Car { attribute mass : Integer = 3; } part car : Car; }",
        &Default::default(),
    ) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    let instance = match model.instantiate("Demo::car") {
        Ok(instantiation) => instantiation.instance,
        Err(error) => panic!("instantiation failed: {error}"),
    };
    assert_eq!(instance.type_symbol_id(), "Demo::car");
    assert!(instance.feature("mass").is_some());
}

#[test]
fn a_complex_number_is_one_value_with_both_parts() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("complex_values"));
    let model = match connection.parse_content(
        "package C {
            private import ScalarValues::*;
            private import ComplexFunctions::*;
            part def Signal {
                attribute z : Complex = rect(1.5, -2.0);
                attribute zs : Complex[2] = (rect(1.0, 2.0), rect(3.0, 4.0));
            }
        }",
        &Default::default(),
    ) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    let options = EvalOptions {
        context: Some("C::Signal".to_owned()),
        subject: None,
        ..EvalOptions::default()
    };
    let evaluated = match model.evaluate("z", &options) {
        Ok(evaluation) => evaluation.result,
        Err(error) => panic!("evaluation failed: {error}"),
    };
    assert_eq!(
        evaluated,
        Value::Complex(Complex {
            real: 1.5,
            imaginary: -2.0
        })
    );
    let instance = match model.instantiate("C::Signal") {
        Ok(instantiation) => instantiation.instance,
        Err(error) => panic!("instantiation failed: {error}"),
    };
    let z = instance.feature("z").expect("z is materialized");
    assert_eq!(
        z.value(),
        Some(&Value::Complex(Complex {
            real: 1.5,
            imaginary: -2.0
        }))
    );
    let zs = instance.feature("zs").expect("zs is materialized");
    assert_eq!(
        zs.values(),
        [
            Value::Complex(Complex {
                real: 1.0,
                imaginary: 2.0
            }),
            Value::Complex(Complex {
                real: 3.0,
                imaginary: 4.0
            }),
        ]
    );
}

#[test]
fn an_array_a_vector_and_a_vector_quantity_arrive_whole() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("structured_values"));
    let model = match connection.parse_content(
        "package S {
            private import ScalarValues::*;
            private import Collections::*;
            private import VectorValues::*;
            private import VectorFunctions::*;
            private import Quantities::*;
            private import SI::*;
            attribute grid : Array { :>> dimensions = (2, 3); :>> elements = (1, 2, 3, 4, 5, 6); }
            attribute v : CartesianVectorValue = VectorOf((3.0, 4.0));
            attribute d : VectorQuantityValue = VectorOf((3.0, 4.0)) [m];
        }",
        &Default::default(),
    ) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    let eval = |expr: &str| match model.evaluate(expr, &EvalOptions::default()) {
        Ok(evaluation) => evaluation.result,
        Err(error) => panic!("evaluating {expr} failed: {error}"),
    };

    let Value::Array(grid) = eval("S::grid") else {
        panic!("S::grid should be an array");
    };
    assert_eq!(grid.dimensions(), [2, 3]);
    assert_eq!(
        grid.elements(),
        (1..=6).map(Value::Integer).collect::<Vec<_>>()
    );
    assert_eq!(grid.get(&[1, 2]), Some(&Value::Integer(6)));

    assert_eq!(
        eval("S::v"),
        Value::Vector(Vector {
            components: vec![Magnitude::Real(3.0), Magnitude::Real(4.0)],
        })
    );

    let Value::VectorQuantity(d) = eval("S::d") else {
        panic!("S::d should be a vector quantity");
    };
    assert_eq!(d.unit(), Some("m"));
    assert_eq!(
        d.components()
            .iter()
            .map(|component| component.magnitude.clone())
            .collect::<Vec<_>>(),
        [Magnitude::Real(3.0), Magnitude::Real(4.0)]
    );
    let term = d.components()[0]
        .unit_term
        .as_ref()
        .expect("a metre reduces to itself");
    assert_eq!(term.factors[0].unit_id, "SI::metre");
    assert_eq!(term.factors[0].exponent, 1.0);
}

#[test]
fn the_service_advertises_the_verification_body_verdicts_it_reports() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("verification_verdicts"));
}

#[test]
fn the_service_advertises_the_case_evaluations_it_reports() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("case_evaluations"));
}

const TRADE_STUDY: &str = "package Trade {
    private import ScalarValues::*;
    private import TradeStudies::*;
    part def Engine { attribute mass : Real; attribute cylinders : Integer; }
    part a : Engine { attribute :>> mass = 30.0; attribute :>> cylinders = 6; }
    part b : Engine { attribute :>> mass = 10.0; attribute :>> cylinders = 4; }
    part c : Engine { attribute :>> mass = 10.0; attribute :>> cylinders = 0; }
    analysis lightest : TradeStudy {
        subject : Engine[1..*] = (a, b, c);
        objective : MinimizeObjective;
        calc :>> evaluationFunction {
            in part e :>> alternative : Engine;
            return :>> result : Real = e.mass;
        }
        return part :>> selectedAlternative : Engine;
    }
    analysis perOffset : TradeStudy {
        subject : Engine[1..*] = (a, b);
        in attribute offset : Integer;
        objective : MinimizeObjective;
        calc :>> evaluationFunction {
            in part e :>> alternative : Engine;
            return :>> result : Real = e.mass / (e.cylinders - offset);
        }
        return part :>> selectedAlternative : Engine;
    }
}";

fn instance_id(value: Option<&wire::Value>) -> i64 {
    match value.and_then(|v| v.kind.as_ref()) {
        Some(wire::value::Kind::InstanceId(id)) => *id,
        Some(wire::value::Kind::Sequence(seq)) if seq.elements.len() == 1 => {
            instance_id(seq.elements.first())
        }
        other => panic!("expected an instance reference, got {other:?}"),
    }
}

fn real(value: Option<&wire::Value>) -> f64 {
    match value.and_then(|v| v.kind.as_ref()) {
        Some(wire::value::Kind::RealValue(real)) => *real,
        other => panic!("expected a real, got {other:?}"),
    }
}

fn type_of(instances: &[wire::Instance], id: i64) -> &str {
    instances
        .iter()
        .find(|instance| instance.id == id)
        .map(|instance| instance.type_symbol_id.as_str())
        .unwrap_or_else(|| panic!("instance {id} is not among the reported instances"))
}

#[test]
fn a_trade_study_arrives_with_each_alternatives_evaluation_the_selected_one_and_the_tie_marked() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(TRADE_STUDY, &Default::default())
        .expect("parse");
    let response: wire::RunAnalysisResponse = connection
        .call(
            "RunAnalysis",
            wire::RunAnalysisRequest {
                model_hash: model.hash().to_owned(),
                symbol_id: "Trade::lightest".to_owned(),
                ..Default::default()
            },
        )
        .expect("RunAnalysis");
    assert_eq!(response.error, "");
    assert_eq!(response.outputs.len(), 1);
    let selected = instance_id(response.outputs[0].value.as_ref());
    assert_eq!(response.verdicts.len(), 1);
    assert_eq!(response.verdicts[0].element, "tradeStudyObjective");
    assert!(response.verdicts[0].holds);

    let summary: Vec<_> = response
        .evaluations
        .iter()
        .map(|e| {
            (
                e.function_id.as_str(),
                type_of(&response.instances, instance_id(e.arguments.first())),
                real(e.result.as_ref()),
                e.selected,
                e.tied,
            )
        })
        .collect();
    assert_eq!(
        summary,
        vec![
            (
                "Trade::lightest::evaluationFunction",
                "Trade::a",
                30.0,
                false,
                false
            ),
            (
                "Trade::lightest::evaluationFunction",
                "Trade::b",
                10.0,
                true,
                false
            ),
            (
                "Trade::lightest::evaluationFunction",
                "Trade::c",
                10.0,
                false,
                true
            ),
        ]
    );
    assert_eq!(
        instance_id(response.evaluations[1].arguments.first()),
        selected
    );
}

#[test]
fn a_swept_trade_study_carries_each_rows_evaluations_a_failed_row_keeping_those_it_made() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(TRADE_STUDY, &Default::default())
        .expect("parse");
    let int = |value: i64| wire::Value {
        kind: Some(wire::value::Kind::IntValue(value)),
    };
    let response: wire::RunSweepResponse = connection
        .call(
            "RunSweep",
            wire::RunSweepRequest {
                model_hash: model.hash().to_owned(),
                symbol_id: "Trade::perOffset".to_owned(),
                ranges: vec![wire::SweepRange {
                    parameter: "offset".to_owned(),
                    start: Some(int(3)),
                    end: Some(int(4)),
                    step: None,
                }],
                ..Default::default()
            },
        )
        .expect("RunSweep");
    assert_eq!(response.error, "");
    assert_eq!(response.rows.len(), 2);

    let ok = &response.rows[0];
    assert_eq!(ok.error, "");
    assert_eq!(ok.outputs.len(), 1);
    let summary: Vec<_> = ok
        .evaluations
        .iter()
        .map(|e| (real(e.result.as_ref()), e.selected, e.tied))
        .collect();
    assert_eq!(summary, vec![(10.0, true, false), (10.0, false, true)]);

    let failed = &response.rows[1];
    assert!(
        failed.error.contains("division by zero"),
        "{}",
        failed.error
    );
    assert!(failed.outputs.is_empty());
    assert_eq!(failed.verdicts.len(), 1);
    assert!(!failed.verdicts[0].holds);
    assert!(failed.verdicts[0].error.contains("division by zero"));
    assert_eq!(failed.evaluations.len(), 2);
    assert_eq!(real(failed.evaluations[0].result.as_ref()), 15.0);
    assert_eq!(failed.evaluations[0].error, "");
    assert!(failed.evaluations[1].result.is_none());
    assert!(failed.evaluations[1].error.contains("division by zero"));
    assert_eq!(
        type_of(
            &response.instances,
            instance_id(failed.evaluations[1].arguments.first())
        ),
        "Trade::b"
    );
    assert!(failed.evaluations.iter().all(|e| !e.selected));
}

#[test]
fn the_service_advertises_the_schedule_of_its_execution_requests() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("schedule"));
}

#[test]
fn the_service_advertises_the_explore_schedule() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("schedule_explore"));
}

#[test]
fn the_service_advertises_the_object_a_behavior_is_performed_by() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("performer"));
}

#[test]
fn the_service_advertises_the_final_clock_instant_of_its_execution_responses() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("final_time"));
}

#[test]
fn a_bare_measurement_reference_arrives_with_its_reduction_and_declaration() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("measurement_refs"));
    let model = match connection.parse_content(
        "package M {
            private import ScalarValues::*;
            private import Quantities::*;
            private import MeasurementReferences::*;
            private import SI::*;
            attribute q : ISQ::LengthValue = 3 [km];
            attribute u : MeasurementUnit = m;
            attribute speed = m / s;
        }",
        &Default::default(),
    ) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    let eval = |expr: &str| match model.evaluate(expr, &EvalOptions::default()) {
        Ok(evaluation) => evaluation.result,
        Err(error) => panic!("evaluating {expr} failed: {error}"),
    };

    let Value::MeasurementRef(u) = eval("M::u") else {
        panic!("M::u should be a measurement reference");
    };
    assert_eq!(u.unit, "m");
    assert_eq!(u.unit_id.as_deref(), Some("SI::metre"));
    assert_eq!(u.unit_term.factors[0].unit_id, "SI::metre");

    let Value::MeasurementRef(km) = eval("M::q.mRef") else {
        panic!("M::q.mRef should be a measurement reference");
    };
    assert_eq!(km.unit, "km");
    assert_eq!(km.unit_id.as_deref(), Some("SI::kilometre"));
    assert_eq!(km.unit_term.scale_num, 1000.0);

    let Value::MeasurementRef(speed) = eval("M::speed") else {
        panic!("M::speed should be a measurement reference");
    };
    assert_eq!(speed.unit_id, None);
    assert_eq!(
        speed
            .unit_term
            .factors
            .iter()
            .map(|factor| (factor.unit_id.as_str(), factor.exponent))
            .collect::<Vec<_>>(),
        [("SI::metre", 1.0), ("SI::second", -1.0)]
    );
}

#[test]
fn a_calc_held_as_a_value_arrives_as_the_function_it_names() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("function_values"));
    let model = match connection.parse_content(
        "package Demo {
            private import ScalarValues::*;
            calc def Sq { in v : Real; return : Real[1] = v * v; }
            calc def Fn { in calc f { in v : Real; return : Real; } in a : Real; return : Real[1] = f(a); }
            calc def Identity { in calc f { in v : Real; return : Real; } return r = f; }
            attribute pick = Identity(Sq);
            attribute nine = Fn(Sq, 3.0);
            part def Scaler {
                attribute k : Real = 2.0;
                calc scale { in x : Real; return : Real[1] = x * k; }
            }
            part holder : Scaler;
            ref scaler = holder.scale;
        }",
        &Default::default(),
    ) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    let eval = |expr: &str| match model.evaluate(expr, &EvalOptions::default()) {
        Ok(evaluation) => evaluation.result,
        Err(error) => panic!("evaluating {expr} failed: {error}"),
    };

    assert_eq!(
        eval("Demo::pick"),
        Value::Function(Function {
            calc_id: "Demo::Sq".to_owned(),
            self_id: None,
        })
    );
    assert_eq!(eval("Demo::nine"), Value::Real(9.0));
    let Value::Function(scale) = eval("Demo::scaler") else {
        panic!("Demo::scaler should be a function");
    };
    assert_eq!(scale.calc_id, "Demo::Scaler::scale");
    assert!(scale.self_id.is_some_and(|id| id > 0));
}

#[test]
fn a_set_arrives_once_per_member_and_a_tensor_with_its_rank() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has("set_values"));
    assert!(connection.capabilities().has("tensor_values"));
    let model = match connection.parse_content(
        "package W {
            private import ScalarValues::*;
            private import Collections::*;
            private import Quantities::*;
            private import MeasurementReferences::*;
            private import SI::*;
            private import TensorCalculations::*;
            attribute s : Set { :>> elements = (3, 1, 2, 2, 3); }
            attribute e : Set { :>> elements = (); }
            attribute cubeRef : TensorMeasurementReference {
                :>> dimensions = (2, 2, 2);
                :>> mRefs = (Pa, Pa, Pa, Pa, Pa, Pa, Pa, Pa);
            }
            attribute cube : TensorQuantityValue =
                TensorCalculations::'['((1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0), cubeRef);
        }",
        &Default::default(),
    ) {
        Ok(model) => model,
        Err(error) => panic!("parse failed: {error}"),
    };
    let eval = |expr: &str| match model.evaluate(expr, &EvalOptions::default()) {
        Ok(evaluation) => evaluation.result,
        Err(error) => panic!("evaluating {expr} failed: {error}"),
    };

    let Value::Set(s) = eval("W::s.elements") else {
        panic!("W::s.elements should be a set");
    };
    assert_eq!(s.len(), 3);
    assert_eq!(
        s.elements(),
        [Value::Integer(1), Value::Integer(2), Value::Integer(3)]
    );
    assert!(s.contains(&Value::Integer(3)));
    let Value::Set(e) = eval("W::e.elements") else {
        panic!("W::e.elements should be a set");
    };
    assert!(e.is_empty());

    let Value::TensorQuantity(cube) = eval("W::cube") else {
        panic!("W::cube should be a tensor quantity");
    };
    assert_eq!(cube.rank(), 3);
    assert_eq!(cube.dimensions(), [2, 2, 2]);
    assert_eq!(cube.unit(), Some("Pa"));
    assert_eq!(
        cube.components()
            .iter()
            .map(|component| component.magnitude.clone())
            .collect::<Vec<_>>(),
        (1..=8)
            .map(|i| Magnitude::Real(f64::from(i)))
            .collect::<Vec<_>>()
    );
    assert_eq!(
        cube.get(&[1, 0, 1]).map(|q| q.magnitude.clone()),
        Some(Magnitude::Real(6.0))
    );
}

#[test]
fn blocking_calls_work_inside_a_runtime() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let runtime = match tokio::runtime::Builder::new_current_thread().build() {
        Ok(runtime) => runtime,
        Err(error) => panic!("runtime creation failed: {error}"),
    };
    let result = runtime.block_on(async move {
        connection.parse_content("package RuntimeTest {}", &Default::default())
    });
    assert!(
        result.is_ok(),
        "blocking client call inside runtime failed: {result:?}"
    );
}

#[cfg(unix)]
#[test]
fn killing_the_parent_leaves_no_private_service() {
    let Some(binary) = env::var_os("CARGO_BIN_EXE_child_probe")
        .map(PathBuf::from)
        .or_else(|| {
            std::env::current_exe().ok().and_then(|executable| {
                executable
                    .ancestors()
                    .map(|directory| {
                        directory.join("examples").join(if cfg!(windows) {
                            "child_probe.exe"
                        } else {
                            "child_probe"
                        })
                    })
                    .find(|candidate| candidate.is_file())
            })
        })
    else {
        eprintln!("skipping SIGKILL lifecycle test: child_probe was not built");
        return;
    };
    let mut probe = match Command::new(binary)
        .stdout(std::process::Stdio::piped())
        .spawn()
    {
        Ok(probe) => probe,
        Err(error) => {
            if env::var("OPENSYSML_REQUIRE_SERVICE").ok().as_deref() == Some("1") {
                panic!("could not start lifecycle probe: {error}");
            }
            eprintln!("skipping SIGKILL lifecycle test: {error}");
            return;
        }
    };
    let Some(stdout) = probe.stdout.take() else {
        panic!("lifecycle probe stdout was not piped");
    };
    let mut lines = std::io::BufReader::new(stdout).lines();
    let pid = match lines.next() {
        Some(Ok(line)) => match line.parse::<u32>() {
            Ok(pid) => pid,
            Err(error) => panic!("lifecycle probe returned invalid pid: {error}"),
        },
        Some(Err(error)) => panic!("could not read lifecycle probe: {error}"),
        None => panic!("lifecycle probe exited without reporting a pid"),
    };
    let kill_status = Command::new("kill")
        .args(["-KILL", &probe.id().to_string()])
        .status();
    assert!(
        matches!(kill_status, Ok(status) if status.success()),
        "could not SIGKILL lifecycle probe: {kill_status:?}"
    );
    let _ = probe.wait();
    for _ in 0..50 {
        if !PathBuf::from(format!("/proc/{pid}")).exists() {
            return;
        }
        thread::sleep(Duration::from_millis(100));
    }
    panic!("private service {pid} survived parent SIGKILL");
}

#[test]
fn metamodel_operations_are_invoked_by_their_specification_names() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    assert!(connection.capabilities().has(CAPABILITY_ELEMENT_OPERATIONS));
    let model = connection
        .parse_content(
            "package EO {
                port def CmdPort { out attribute cmd : ScalarValues::Integer; }
                part def Unit { port p : CmdPort; }
                part def Pair :> Unit { part u1 : Unit; }
            }",
            &Default::default(),
        )
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let invoke = |element: &str, operation: &str, arguments: &[OperationArgument]| {
        model
            .invoke_operation(element, operation, arguments)
            .unwrap_or_else(|error| panic!("{operation} of {element} failed: {error}"))
    };

    let supertype = OperationArgument::elements("supertype", &["EO::Unit"]);
    let specializes = invoke("EO::Pair", "specializes", &[supertype]);
    assert_eq!(specializes.defining_class, "Type");
    assert_eq!(specializes.element.metaclass, "PartDefinition");
    assert_eq!(specializes.value(), Some(&PropertyValue::Bool(true)));

    let supertypes = model
        .invoke_operation_of("EO::Pair", Lookup::QualifiedName, "allSupertypes", &[])
        .unwrap_or_else(|error| panic!("allSupertypes failed: {error}"));
    assert!(supertypes.many);
    let names: Vec<&str> = supertypes
        .elements()
        .iter()
        .map(|element| element.qualified_name.as_str())
        .collect();
    for want in ["EO::Pair", "EO::Unit", "Parts::Part"] {
        assert!(names.contains(&want), "{want} in {names:?}");
    }
    let unit = supertypes
        .elements()
        .into_iter()
        .find(|element| element.qualified_name == "EO::Unit")
        .expect("Unit is a supertype");
    let by_id = OperationArgument::elements("supertype", &[&unit.id]);
    assert_eq!(
        invoke("EO::Pair", "specializes", &[by_id]).value(),
        Some(&PropertyValue::Bool(true))
    );

    let feature = OperationArgument::elements("feature", &["EO::CmdPort::cmd"]);
    assert_eq!(
        invoke("EO::CmdPort", "directionOf", &[feature]).value(),
        Some(&PropertyValue::String("out".to_owned()))
    );

    let undeclared = invoke("EO::Pair", "isSubactionUsage", &[]);
    assert!(!undeclared.supported() && undeclared.values.is_empty());
    assert!(undeclared.unsupported.contains("isSubactionUsage"));
    let unfit = invoke("EO::Pair", "inheritedMemberships", &[]);
    assert!(unfit.unsupported.contains("excludeImplied"), "{unfit:?}");
    assert!(matches!(
        model.invoke_operation("EO::Nowhere", "allSupertypes", &[]),
        Err(Error::SymbolNotFound { .. })
    ));
}

#[test]
fn implied_relationships_are_read_as_elements_only_when_asked_for() {
    let Some(connection) = service_or_skip() else {
        return;
    };
    let model = connection
        .parse_content(
            "package P { action def Shorthand { action a1; action a2; first a1; then a2; } }",
            &Default::default(),
        )
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let elements = |element: &str, lookup: Lookup, include_implied: bool, property: &str| {
        let read = ElementRead {
            lookup,
            include_implied,
        };
        let answer = model
            .element_properties_read(element, read, &[property])
            .unwrap_or_else(|error| panic!("reading {property} of {element} failed: {error}"));
        let property = answer.get(property).expect("the property is answered");
        property.elements().into_iter().cloned().collect::<Vec<_>>()
    };
    let members = elements("P::Shorthand", Lookup::QualifiedName, false, "ownedMember");
    let succession = members
        .iter()
        .find(|member| member.metaclass == "SuccessionAsUsage")
        .expect("the shorthand declares a succession");
    let ends = elements(&succession.id, Lookup::ElementId, false, "connectorEnd");
    assert_eq!(ends.len(), 2);
    let property = "ownedReferenceSubsetting";
    assert!(elements(&ends[0].id, Lookup::ElementId, false, property).is_empty());
    let implied = elements(&ends[0].id, Lookup::ElementId, true, property);
    assert_eq!(implied.len(), 1);
    let referenced = elements(&implied[0].id, Lookup::ElementId, true, "referencedFeature");
    assert_eq!(referenced.len(), 1);
    assert_eq!(referenced[0].qualified_name, "P::Shorthand::a1");
}
