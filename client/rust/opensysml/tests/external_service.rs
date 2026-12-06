#![allow(missing_docs)]

use std::env;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};

use opensysml::{Connection, ElementRead, Error, Language, ParseOptions, Status};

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
