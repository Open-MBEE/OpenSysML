#![allow(missing_docs)]

use std::env;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};

use opensysml::{
    AnalysisOptions, CalcRunOptions, Connection, ElementRead, Error, EvalOptions, Language,
    ParseOptions, RenderViewCompartments, RenderViewPorts, RenderViewRoles, RunOptions, Status,
    Value,
};
use std::collections::BTreeMap;

struct ExternalService {
    child: Child,
    host: String,
    port: u16,
}

impl Drop for ExternalService {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

fn service_binary() -> Option<PathBuf> {
    env::var_os("OPENSYSML_GRPC_BINARY")
        .map(PathBuf::from)
        .filter(|path| path.is_file())
        .or_else(|| {
            let path = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
                .ancestors()
                .nth(3)
                .map(|root| root.join("bin").join("sysml-grpc"))?;
            path.is_file().then_some(path)
        })
}

fn start_external_service(withheld: &str) -> Option<ExternalService> {
    start_service(withheld, &[])
}

fn start_service(withheld: &str, extra: &[&str]) -> Option<ExternalService> {
    let Some(binary) = service_binary() else {
        if env::var("OPENSYSML_REQUIRE_SERVICE").ok().as_deref() == Some("1") {
            panic!("required sysml-grpc binary is unavailable");
        }
        eprintln!("skipping external-service test: sysml-grpc binary unavailable");
        return None;
    };
    let mut child = Command::new(binary)
        .args(["-port", "0", "-health-port", "0", "-report-address"])
        .args(extra)
        .env("OPENSYSML_TEST_WITHHOLD_CAPABILITIES", withheld)
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .unwrap_or_else(|error| panic!("could not start external service: {error}"));
    let stdout = child
        .stdout
        .take()
        .expect("external service stdout is piped");
    let mut lines = BufReader::new(stdout).lines();
    let address = lines
        .next()
        .expect("external service exited before reporting an address")
        .expect("could not read external service address");
    let (host, port) = address
        .rsplit_once(':')
        .expect("external service reported host:port");
    ExternalService {
        child,
        host: host.trim_matches(['[', ']']).to_owned(),
        port: port
            .parse()
            .expect("external service reported numeric port"),
    }
    .into()
}

#[test]
fn explicit_and_environment_external_connections_leave_service_running() {
    let Some(mut service) = start_external_service("") else {
        return;
    };
    let target = if service.host.contains(':') {
        format!("[{}]:{}", service.host, service.port)
    } else {
        format!("{}:{}", service.host, service.port)
    };
    let explicit = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("explicit external connection failed: {error}"));
    assert!(!explicit.server_info().wire().version.is_empty());
    assert_eq!(explicit.private_service_pid(), None);
    drop(explicit);
    assert!(service.child.try_wait().expect("service status").is_none());

    let prior = env::var_os("OPENSYSML_SERVICE");
    env::set_var("OPENSYSML_SERVICE", &target);
    let configured = Connection::connect()
        .unwrap_or_else(|error| panic!("environment external connection failed: {error}"));
    assert!(!configured.server_info().wire().version.is_empty());
    assert_eq!(configured.private_service_pid(), None);
    drop(configured);
    match prior {
        Some(value) => env::set_var("OPENSYSML_SERVICE", value),
        None => env::remove_var("OPENSYSML_SERVICE"),
    }
    assert!(service.child.try_wait().expect("service status").is_none());
}

#[test]
fn sysml_content_parses_on_a_service_without_inline_language() {
    let Some(service) = start_external_service("inline_language") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    assert!(!connection.capabilities().has("inline_language"));

    let model = connection
        .parse_content("package P { part def A; }", &ParseOptions::default())
        .unwrap_or_else(|error| panic!("SysML content was refused: {error}"));
    assert!(model.get("P::A").expect("lookup").is_some());

    let kerml = ParseOptions {
        language: Language::Kerml,
        ..ParseOptions::default()
    };
    let error = connection
        .parse_content("package K { classifier C; }", &kerml)
        .expect_err("KerML content needs inline_language");
    assert!(
        matches!(&error, Error::MissingCapability { capability, .. } if capability == "inline_language"),
        "{error}"
    );
}

#[test]
fn a_graph_is_refused_by_a_service_without_parse_graph_formats() {
    let Some(service) = start_external_service("parse_graph_formats") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let refused = |error: Error| {
        assert!(
            matches!(&error, Error::MissingCapability { capability, .. } if capability == "parse_graph_formats"),
            "{error}"
        );
    };
    for language in [Language::ApiJson, Language::Turtle] {
        let options = ParseOptions {
            language,
            ..ParseOptions::default()
        };
        refused(
            connection
                .parse_content("", &options)
                .expect_err("a graph needs parse_graph_formats"),
        );
    }
    refused(
        connection
            .parse_file("model.ttl", &ParseOptions::default())
            .expect_err("a Turtle path needs parse_graph_formats"),
    );
}

#[test]
fn instantiation_is_refused_by_a_service_without_feature_values() {
    let Some(service) = start_external_service("feature_values") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let model = connection
        .parse_content(
            "package P { part def Car { attribute mass : Integer = 3; } part car : Car; }",
            &ParseOptions::default(),
        )
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let error = model
        .instantiate("P::car")
        .expect_err("instances need feature_values");
    assert!(
        matches!(&error, Error::MissingCapability { capability, .. } if capability == "feature_values"),
        "{error}"
    );
}

#[test]
fn shared_roles_are_refused_by_a_service_without_the_capability() {
    let Some(service) = start_external_service("render_view_roles") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let model = connection
        .parse_content("package P { part def A; }", &ParseOptions::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let render = |roles| {
        model.render_view_with_roles(
            "#tree:P::A",
            RenderViewPorts::Minimal,
            &[],
            0,
            RenderViewCompartments::Positioned,
            roles,
        )
    };
    let error = render(RenderViewRoles::Shared).expect_err("shared roles need render_view_roles");
    assert!(
        matches!(&error, Error::MissingCapability { capability, .. } if capability == "render_view_roles"),
        "{error}"
    );
    render(RenderViewRoles::Separate)
        .unwrap_or_else(|error| panic!("separate roles were refused: {error}"));
}

#[test]
fn implied_relationships_are_refused_by_a_service_without_the_capability() {
    let Some(service) = start_external_service("element_properties_implied") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let model = connection
        .parse_content("package P { part def A; }", &ParseOptions::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let read = ElementRead {
        include_implied: true,
        ..ElementRead::default()
    };
    let error = model
        .element_properties_read("P::A", read, &["ownedMember"])
        .expect_err("implied relationships need element_properties_implied");
    assert!(
        matches!(&error, Error::MissingCapability { capability, .. } if capability == "element_properties_implied"),
        "{error}"
    );
    model
        .element_properties_read("P::A", ElementRead::default(), &["ownedMember"])
        .unwrap_or_else(|error| panic!("the model as written was refused: {error}"));
}

const UNIT_SYSTEM_MODEL: &str = "package U {
    private import SI::*;
    private import ISQ::*;
    calc def Total { return : LengthValue = 1 [m] + 1 [m]; }
    action def Sum { out total : LengthValue = 1 [m] + 1 [m]; }
    analysis def Reach { out reach : LengthValue = 1 [m] + 1 [m]; }
}";

fn unit_of(value: &Value) -> String {
    match value {
        Value::Quantity(quantity) => quantity.unit.clone(),
        Value::Sequence(values) if values.len() == 1 => unit_of(&values[0]),
        other => panic!("{other:?} is not a quantity"),
    }
}

#[test]
fn results_are_reported_in_the_unit_system_named() {
    let Some(service) = start_external_service("") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let model = connection
        .parse_content(UNIT_SYSTEM_MODEL, &ParseOptions::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    for (system, unit) in [
        (Some("us-customary"), "USCustomaryUnits::ft"),
        (Some("si"), "m"),
        (None, "m"),
    ] {
        let unit_system = system.map(str::to_owned);
        let evaluated = model
            .evaluate(
                "1 [SI::m] + 1 [SI::m]",
                &EvalOptions {
                    unit_system: unit_system.clone(),
                    ..EvalOptions::default()
                },
            )
            .unwrap_or_else(|error| panic!("evaluate under {system:?}: {error}"));
        let written = if unit == "m" { "SI::m" } else { unit };
        assert_eq!(
            unit_of(&evaluated.result),
            written,
            "evaluate under {system:?}"
        );
        let calc = model
            .calc_with(
                "U::Total",
                &[],
                &CalcRunOptions {
                    unit_system: unit_system.clone(),
                    ..CalcRunOptions::default()
                },
            )
            .unwrap_or_else(|error| panic!("calc under {system:?}: {error}"));
        let returned = calc.value.expect("the calc returns a value");
        assert_eq!(unit_of(&returned), unit, "calc under {system:?}");
        let run = model
            .execute_action(
                "U::Sum",
                &BTreeMap::new(),
                &RunOptions {
                    unit_system: unit_system.clone(),
                    ..RunOptions::default()
                },
            )
            .unwrap_or_else(|error| panic!("action under {system:?}: {error}"));
        assert_eq!(
            unit_of(&run.outputs["total"]),
            unit,
            "action under {system:?}"
        );
        let analysis = model
            .run_analysis(
                "U::Reach",
                &AnalysisOptions {
                    unit_system,
                    ..AnalysisOptions::default()
                },
            )
            .unwrap_or_else(|error| panic!("analysis under {system:?}: {error}"));
        assert_eq!(
            unit_of(analysis.output("reach").expect("the case reports reach")),
            unit,
            "analysis under {system:?}"
        );
    }
    let state = model.execute_state(
        "U::Sum",
        &[] as &[&str],
        &RunOptions {
            unit_system: Some("si".to_owned()),
            ..RunOptions::default()
        },
    );
    assert!(matches!(state, Err(Error::InvalidRequest(_))), "{state:?}");
}

#[test]
fn a_unit_system_is_refused_by_a_service_without_the_capability() {
    let Some(service) = start_external_service("unit_system") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let model = connection
        .parse_content(UNIT_SYSTEM_MODEL, &ParseOptions::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let named = Some("us-customary".to_owned());
    let run = RunOptions {
        unit_system: named.clone(),
        ..RunOptions::default()
    };
    let case = AnalysisOptions {
        unit_system: named.clone(),
        ..AnalysisOptions::default()
    };
    let refusals = [
        model
            .evaluate(
                "1 [SI::m] + 1 [SI::m]",
                &EvalOptions {
                    unit_system: named.clone(),
                    ..EvalOptions::default()
                },
            )
            .err(),
        model
            .calc_with(
                "U::Total",
                &[],
                &CalcRunOptions {
                    unit_system: named,
                    ..CalcRunOptions::default()
                },
            )
            .err(),
        model.execute_action("U::Sum", &BTreeMap::new(), &run).err(),
        model.explore_action("U::Sum", &BTreeMap::new(), &run).err(),
        model.run_analysis("U::Reach", &case).err(),
        model.explore_analysis("U::Reach", &case).err(),
    ];
    for refusal in refusals {
        assert!(
            matches!(&refusal, Some(Error::MissingCapability { capability, .. }) if capability == "unit_system"),
            "{refusal:?}"
        );
    }
    let run = model
        .execute_action("U::Sum", &BTreeMap::new(), &RunOptions::default())
        .unwrap_or_else(|error| panic!("a run naming no unit system was refused: {error}"));
    assert_eq!(unit_of(&run.outputs["total"]), "m");
}

#[test]
fn a_guarded_service_admits_the_right_token_and_refuses_the_rest() {
    let Some(service) = start_service("", &["-token", "rust-token_1"]) else {
        return;
    };
    let admitted =
        Connection::external_with_token(service.host.clone(), service.port, "rust-token_1")
            .expect("the right token is admitted");
    assert!(!admitted.server_info().version.is_empty());
    match Connection::external_with_token(service.host.clone(), service.port, "wrong") {
        Err(Error::Service { status, .. }) => assert_eq!(status, Status::Unauthenticated),
        other => panic!("the wrong token was answered with {other:?}"),
    }
}

#[test]
fn structure_is_refused_by_a_service_that_would_import_the_layout_alone() {
    let Some(service) = start_external_service("import_diagram_structure") else {
        return;
    };
    let connection = Connection::external(service.host.clone(), service.port)
        .unwrap_or_else(|error| panic!("external connection failed: {error}"));
    let fixtures = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../conformance/fixtures");
    let read = |name: &str| {
        std::fs::read_to_string(fixtures.join(name))
            .unwrap_or_else(|error| panic!("{name}: {error}"))
    };
    let model = connection
        .parse_content(&read("import_diagram.sysml"), &ParseOptions::default())
        .unwrap_or_else(|error| panic!("parse failed: {error}"));
    let export = read("import_diagram.drawio");
    let refusal = model
        .import_diagram(
            &export,
            &opensysml::DiagramImportOptions {
                structure: true,
                ..Default::default()
            },
        )
        .err();
    assert!(
        matches!(&refusal, Some(Error::MissingCapability { capability, .. }) if capability == "import_diagram_structure"),
        "{refusal:?}"
    );
    let plain = model
        .import_diagram(&export, &Default::default())
        .unwrap_or_else(|error| panic!("a layout-only import was refused: {error}"));
    assert!(plain.edits.is_empty(), "{:?}", plain.edits);
}
