#![allow(missing_docs)]

use std::collections::{BTreeMap, BTreeSet};
use std::env;
use std::fs;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicUsize, Ordering};

use opensysml::{
    Connection, Constraint, Diagnostic, DocumentValue, Error, EvalOptions, ObjectRef, ParseOptions,
    Query, RenderViewOptions, RunOptions, Status, TlsOptions, Value, GRAPH_CUTOFF_CODES,
};

static COUNTER: AtomicUsize = AtomicUsize::new(0);

fn temp_dir(prefix: &str) -> PathBuf {
    let n = COUNTER.fetch_add(1, Ordering::Relaxed);
    let dir = env::temp_dir().join(format!(
        "opensysml-rust-parity-{prefix}-{}-{n}",
        std::process::id()
    ));
    let _ = fs::remove_dir_all(&dir);
    fs::create_dir_all(&dir).expect("create temp dir");
    dir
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

struct SpawnedService {
    child: Child,
    address: String,
}

impl Drop for SpawnedService {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

fn start_service(extra_args: &[&str]) -> Option<SpawnedService> {
    let binary = service_binary()?;
    let mut command = Command::new(&binary);
    command.args(["-port", "0", "-health-port", "0", "-report-address"]);
    command.args(extra_args);
    command.stdout(Stdio::piped()).stderr(Stdio::null());
    let mut child = command.spawn().expect("start sysml-grpc");
    let stdout = child.stdout.take().expect("stdout");
    let mut line = String::new();
    BufReader::new(stdout)
        .read_line(&mut line)
        .expect("read reported address");
    let address = line.trim().to_owned();
    assert!(!address.is_empty(), "empty reported address");
    Some(SpawnedService { child, address })
}

#[test]
fn get_instance_instance_paths_and_reached_by() {
    let connection = Connection::private().expect("private connection");
    let source = r#"
package Garage {
    part def Wheel {
        attribute mass = 5;
    }
    part def Car {
        part front : Wheel;
    }
    part car : Car;
}
"#;
    let model = connection
        .parse_content(source, &ParseOptions::default())
        .expect("parse");
    let inst = model.instantiate("Garage::car").expect("instantiate");
    assert_eq!(inst.complete(), Some(true));
    assert!(inst.cutoffs().is_empty());

    let root = &inst.instance;
    assert!(root.reached_by().is_none());
    let front_val = root
        .feature("front")
        .expect("front feature")
        .value()
        .expect("front value");
    let Value::InstanceRef(front_id) = front_val else {
        panic!("expected InstanceRef value, got {front_val:?}");
    };
    let front_id = *front_id;
    let front = inst.get(front_id).expect("front instance");
    let reached = front.reached_by().expect("reached_by on child");
    assert_eq!(reached.feature_name, "front");
    assert_eq!(front.owner_id(), Some(root.id()));
    assert_eq!(inst.owner(front).map(|o| o.id()), Some(root.id()));

    let fetched = model
        .get_instance(&ObjectRef::by_id(front_id))
        .expect("get_instance by id");
    assert_eq!(fetched.instance.id(), front_id);
    assert_eq!(fetched.complete(), Some(true));
    assert!(fetched.get_instance_wire().is_some());
    assert_eq!(
        fetched.instance.feature("mass").and_then(|f| f.value()),
        Some(&Value::Integer(5))
    );

    let paths = model
        .instance_paths(&ObjectRef::by_id(front_id))
        .expect("instance_paths");
    assert!(!paths.paths.is_empty());
    assert!(!paths.truncated);
    assert!(paths.paths[0].path.contains("front"), "{:?}", paths.paths);
    assert!(!paths.paths[0].steps.is_empty());

    let err = model
        .get_instance(&ObjectRef::by_id(999_999))
        .expect_err("unknown object");
    assert_eq!(err.status(), Some(Status::NotFound));

    let err = model
        .instance_paths(&ObjectRef::by_id(999_999))
        .expect_err("unknown object");
    assert_eq!(err.status(), Some(Status::NotFound));
}

fn held_ref(inst: &opensysml::Instantiation) -> ObjectRef {
    let generation = inst.wire().instance.as_ref().expect("instance").generation;
    ObjectRef {
        generation,
        ..ObjectRef::by_id(inst.instance.id())
    }
}

#[test]
fn an_object_kept_across_an_eviction_and_reload_is_refused() {
    let Some(service) = start_service(&["-cache-size", "1"]) else {
        return;
    };
    let connection =
        Connection::external_url(format!("http://{}", service.address)).expect("connect");
    let source =
        "package Garage { part def Wheel; part def Car { part front : Wheel; } part car : Car; }";
    let options = ParseOptions::default();
    let model = connection.parse_content(source, &options).expect("parse");
    let kept = held_ref(&model.instantiate("Garage::car").expect("instantiate"));
    assert_ne!(kept.generation, 0, "a held object answers its population");
    let paths = model.instance_paths(&kept).expect("paths of the held car");
    assert!(!paths.paths.is_empty());

    connection
        .parse_content("package Other;", &options)
        .expect("parse another model");
    let model = connection.parse_content(source, &options).expect("reload");
    let reloaded = held_ref(&model.instantiate("Garage::car").expect("instantiate again"));
    assert_ne!(reloaded.generation, kept.generation);

    for err in [
        model
            .get_instance(&kept)
            .expect_err("get_instance of the kept car"),
        model
            .instance_paths(&kept)
            .expect_err("instance_paths of the kept car"),
    ] {
        assert_eq!(err.status(), Some(Status::FailedPrecondition), "{err}");
        assert!(err.to_string().contains("stale object reference"), "{err}");
    }
    let current = model.get_instance(&reloaded).expect("the reloaded car");
    assert_eq!(current.instance.id(), reloaded.id);
}

#[test]
fn graph_cutoff_warnings_report_incomplete_recursive_graph() {
    let connection = Connection::private().expect("private connection");
    let source = r#"
package Rec {
    part def Node {
        part child : Node;
    }
    part root : Node;
}
"#;
    let model = connection
        .parse_content(source, &ParseOptions::default())
        .expect("parse");
    let inst = model.instantiate("Rec::root").expect("instantiate");
    assert_eq!(inst.complete(), Some(false));
    let cutoffs = inst.cutoffs();
    assert!(!cutoffs.is_empty(), "expected cutoff diagnostics");
    assert!(
        cutoffs
            .iter()
            .all(|d| GRAPH_CUTOFF_CODES.contains(&d.code.as_str())),
        "{cutoffs:?}"
    );
}

#[test]
fn query_result_view_and_render_view_written_forms() {
    let connection = Connection::private().expect("private connection");
    let source = r#"
package Fleet {
    part def Vehicle {
        attribute mass = 100;
    }
    part car : Vehicle;
    part truck : Vehicle;
}
"#;
    let model = connection
        .parse_content(source, &ParseOptions::default())
        .expect("parse");

    let answer = model
        .query_as_view(&Query::new().filter(Constraint::equals("@type", "PartUsage")))
        .expect("query_as_view");
    assert!(!answer.elements.is_empty());
    assert!(
        answer.result_view.contains("QVTSView") && answer.result_view.contains("QueryResult"),
        "expected result_view, got: {}",
        answer.result_view
    );

    let oslc_answer = model
        .query_oslc_as_view(r#"oslc.where=rdf:type="PartUsage""#)
        .expect("query_oslc_as_view");
    assert!(!oslc_answer.elements.is_empty());
    assert!(
        oslc_answer.result_view.contains("QVTSView")
            && oslc_answer.result_view.contains("QueryResult")
    );

    let refused = model
        .query_oslc_as_view(r#"oslc.where=sysml:nme="car""#)
        .expect_err("path error in OSLC query should fail with result_view");
    assert_eq!(refused.status(), Some(Status::InvalidArgument));
    assert!(
        refused
            .result_view()
            .is_some_and(|v| v.contains("Outcome::pathError")),
        "expected pathError result_view on refused query error, got: {refused:?}"
    );

    let doc_answer = model
        .run_inline_document_query_as_view::<&str>(
            r#"Project(Named("Fleet::car"), ("name"))"#,
            &[] as &[(&str, Vec<DocumentValue>)],
        )
        .expect("inline document query as view");
    assert!(!doc_answer.rows.is_empty());
    assert!(
        doc_answer.result_view.contains("QVTSView")
            && doc_answer.result_view.contains("QueryResult")
    );

    let view_model = connection
        .parse_content(&answer.result_view, &ParseOptions::default())
        .expect("parse result_view");
    let view_name = view_model
        .query(&Query::new().filter(Constraint::equals("@type", "ViewUsage")))
        .expect("find ViewUsage")
        .into_iter()
        .next()
        .map(|el| el.id)
        .expect("ViewUsage symbol in result_view");
    let rendered_html = view_model
        .render_view_with(
            &view_name,
            &RenderViewOptions {
                form: "html".to_owned(),
                ..Default::default()
            },
        )
        .expect("render result view as html");
    assert!(!rendered_html.text.is_empty());
    assert!(!rendered_html.header.is_empty());

    let rendered_adoc = view_model
        .render_view_with(
            &view_name,
            &RenderViewOptions {
                form: "asciidoc".to_owned(),
                ..Default::default()
            },
        )
        .expect("render result view as asciidoc");
    assert!(!rendered_adoc.text.is_empty());
}

#[test]
fn user_library_private_service_and_diagnostics() {
    let default_conn = Connection::private().expect("default private");
    assert!(!default_conn.server_info().user_library_configured);
    assert!(matches!(
        default_conn.user_library_diagnostics(false),
        Err(Error::InvalidRequest(_))
    ));

    let lib_dir = temp_dir("user-lib");
    fs::write(
        lib_dir.join("widgets.sysml"),
        "package UserWidgets {\n    part def Widget {\n        attribute mass = 42;\n    }\n}\n",
    )
    .expect("write user library");

    let lib_conn = Connection::private_with_user_library(&lib_dir).expect("user library conn");
    assert!(lib_conn.server_info().user_library_configured);
    let diags = lib_conn
        .user_library_diagnostics(false)
        .expect("user_library_diagnostics");
    assert!(
        diags.iter().all(|d| d.severity != "error"),
        "expected clean user library diagnostics, got: {diags:?}"
    );

    let model = lib_conn
        .parse_content(
            "package UseLib {\n    private import UserWidgets::*;\n    part w : Widget;\n}\n",
            &ParseOptions::default(),
        )
        .expect("parse model importing user library");
    let eval = model
        .evaluate(
            "w.mass",
            &EvalOptions {
                context: Some("UseLib".to_owned()),
                ..Default::default()
            },
        )
        .expect("evaluate user library attribute");
    assert_eq!(eval.result, Value::Integer(42));

    let _ = fs::remove_dir_all(&lib_dir);
}

#[test]
fn order_dependence_fields_are_exposed_on_execution_and_diagnostics() {
    let connection = Connection::private().expect("private connection");
    let source = r#"
package Beh {
    action def Run {
        out item result : ScalarValues::Integer;
        assign result := 7;
    }
    state def Machine {
        entry; then idle;
        state idle;
    }
}
"#;
    let model = connection
        .parse_content(source, &ParseOptions::default())
        .expect("parse");
    let action_run = model
        .execute_action("Beh::Run", &BTreeMap::new(), &RunOptions::default())
        .expect("execute_action");
    assert!(action_run.order_dependent.is_empty());

    let state_run = model
        .execute_state::<&str>("Beh::Machine", &[], &RunOptions::default())
        .expect("execute_state");
    assert!(state_run.order_dependent.is_empty());

    let diag = Diagnostic::from(opensysml::wire::Diagnostic {
        code: "order-dependent".to_owned(),
        message: "depends on schedule".to_owned(),
        order_dependent: vec!["x".to_owned()],
        independent: false,
        ..Default::default()
    });
    assert_eq!(diag.order_dependent, vec!["x".to_owned()]);
    assert!(!diag.independent);
}

#[test]
fn tls_connection_trusts_custom_ca_and_rejects_untrusted_cert() {
    if !openssl_available() {
        return;
    }
    let dir = temp_dir("tls");
    let ca_key = dir.join("ca.key");
    let ca_cert = dir.join("ca.crt");
    let server_key = dir.join("server.key");
    let server_csr = dir.join("server.csr");
    let server_cert = dir.join("server.crt");
    let ext_file = dir.join("server.ext");
    fs::write(
        &ext_file,
        "basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=IP:127.0.0.1\n",
    )
    .expect("write ext file");

    let run_openssl = |args: &[&str]| {
        let status = Command::new("openssl")
            .args(args)
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status()
            .expect("run openssl");
        assert!(status.success(), "openssl {args:?} failed");
    };

    run_openssl(&[
        "req",
        "-x509",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-keyout",
        ca_key.to_str().unwrap(),
        "-out",
        ca_cert.to_str().unwrap(),
        "-days",
        "1",
        "-subj",
        "/CN=OpenSysML Test CA",
        "-addext",
        "basicConstraints=critical,CA:TRUE",
        "-addext",
        "keyUsage=critical,keyCertSign,cRLSign",
    ]);
    run_openssl(&[
        "req",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-keyout",
        server_key.to_str().unwrap(),
        "-out",
        server_csr.to_str().unwrap(),
        "-subj",
        "/CN=127.0.0.1",
    ]);
    run_openssl(&[
        "x509",
        "-req",
        "-in",
        server_csr.to_str().unwrap(),
        "-CA",
        ca_cert.to_str().unwrap(),
        "-CAkey",
        ca_key.to_str().unwrap(),
        "-CAcreateserial",
        "-out",
        server_cert.to_str().unwrap(),
        "-days",
        "1",
        "-extfile",
        ext_file.to_str().unwrap(),
    ]);

    let Some(service) = start_service(&[
        "-tls-cert",
        server_cert.to_str().unwrap(),
        "-tls-key",
        server_key.to_str().unwrap(),
    ]) else {
        let _ = fs::remove_dir_all(&dir);
        return;
    };
    let url = format!("https://{}", service.address);

    // Without the custom CA cert, verification must fail.
    let untrusted = Connection::external_url(&url);
    assert!(
        matches!(untrusted, Err(Error::Transport(_))),
        "expected TLS verification error, got: {untrusted:?}"
    );

    // With TlsOptions::with_ca_cert_file, the HTTPS connection succeeds!
    let tls = TlsOptions::with_ca_cert_file(&ca_cert).expect("load CA cert");
    let trusted =
        Connection::external_url_with_tls(&url, None, &tls).expect("connect over HTTPS with CA");
    assert!(!trusted.server_info().version.is_empty());

    // Invalid PEM is refused legibly.
    let bad = Connection::external_url_with_tls(
        &url,
        None,
        &TlsOptions::with_ca_cert_pem(b"not a pem".to_vec()),
    );
    assert!(matches!(bad, Err(Error::Transport(_))));

    drop(service);
    let _ = fs::remove_dir_all(&dir);
}

fn openssl_available() -> bool {
    Command::new("openssl")
        .arg("version")
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .is_ok_and(|s| s.success())
}

#[derive(serde::Deserialize)]
struct OrderMatrixManifest {
    url: String,
    cases: Vec<OrderMatrixTarget>,
}

#[derive(serde::Deserialize)]
struct OrderMatrixTarget {
    name: String,
    model_hash: String,
    root_ids: Vec<i64>,
    checks: Vec<OrderMatrixCheck>,
}

#[derive(serde::Deserialize)]
struct OrderMatrixCheck {
    root: usize,
    path: String,
    want_count: i32,
}

fn resolve_matrix_order_dependent(inst: &opensysml::Instantiation, path: &str) -> i32 {
    if let Some(feat) = path.strip_prefix("@nonroot.") {
        for cand in inst.instances() {
            if cand.id() == inst.instance.id() {
                continue;
            }
            if let Some(fv) = cand.feature(feat) {
                return fv.order_dependent();
            }
        }
        panic!("path {path:?}: no non-root instance with feature {feat:?}");
    }
    let mut cur = &inst.instance;
    let parts: Vec<&str> = path.split('.').collect();
    for (i, part) in parts.iter().enumerate() {
        let (name, idx) = if let Some(open) = part.find('[') {
            assert!(part.ends_with(']'), "invalid index segment {part:?}");
            let idx: usize = part[open + 1..part.len() - 1].parse().expect("parse index");
            (&part[..open], Some(idx))
        } else {
            (*part, None)
        };
        let fv = cur.feature(name).unwrap_or_else(|| {
            panic!(
                "path {path:?}: feature {name:?} not found on instance {}",
                cur.id()
            )
        });
        if i == parts.len() - 1 {
            return fv.order_dependent();
        }
        let next_id = match idx {
            Some(j) => match fv.values().get(j) {
                Some(Value::InstanceRef(id)) => *id,
                other => panic!("path {path:?}: expected InstanceRef at {part:?}, got {other:?}"),
            },
            None => match fv.value() {
                Some(Value::InstanceRef(id)) => *id,
                other => panic!("path {path:?}: expected InstanceRef at {part:?}, got {other:?}"),
            },
        };
        cur = inst
            .get(next_id)
            .unwrap_or_else(|| panic!("path {path:?}: target instance {next_id} not in graph"));
    }
    panic!("empty path");
}

#[test]
fn order_dependence_matrix() {
    if let Ok(manifest_path) = env::var("OPENSYSML_ORDER_MATRIX_MANIFEST") {
        let raw = fs::read_to_string(&manifest_path).expect("read order matrix manifest");
        let manifest: OrderMatrixManifest =
            serde_json::from_str(&raw).expect("parse order matrix manifest");
        let conn = Connection::external_url(&manifest.url).expect("connect to test server");
        assert!(
            !manifest.cases.is_empty(),
            "order matrix manifest must have cases"
        );
        for case in &manifest.cases {
            let mut fetched = Vec::with_capacity(case.root_ids.len());
            for &id in &case.root_ids {
                let graph = conn
                    .get_instance(&case.model_hash, &ObjectRef::by_id(id))
                    .unwrap_or_else(|e| {
                        panic!("Rust GetInstance failed for {} (id={}): {e}", case.name, id)
                    });
                fetched.push(graph);
            }
            for chk in &case.checks {
                let got = resolve_matrix_order_dependent(&fetched[chk.root], &chk.path);
                assert_eq!(
                    got, chk.want_count,
                    "Rust case {} root[{}].{} order_dependent = {}, want {}",
                    case.name, chk.root, chk.path, got, chk.want_count
                );
            }
        }
        assert_unordered_compound_return_explore(&conn);
        return;
    }

    // Standalone smoke check when run directly via `cargo test --test parity`:
    // initial-state entry choice marks `y` (1) while a pure constant calc stays 0.
    let conn = Connection::private().expect("private connection");
    let source = r#"
package Test {
  private import ScalarValues::*;
  calc def Double {
    in v : Integer;
    return : Integer = v * 2;
  }
  part def Host {
    attribute y : Integer = 0;
    attribute fixed : Integer = Double(5) + Double(6);
    attribute nestedFixed : Integer = Double(Double(5));
    exhibit state machine {
      entry; then split;
      junction split;
      state left { entry assign y := 1; }
      state right { entry assign y := 2; }
      transition first split then left;
      transition first split then right;
    }
  }
}
"#;
    let model = conn
        .parse_content(source, &ParseOptions::default())
        .expect("parse");
    let inst = model.instantiate("Test::Host").expect("instantiate");
    let fetched = model
        .get_instance(&ObjectRef::by_id(inst.instance.id()))
        .expect("get_instance");
    assert_eq!(resolve_matrix_order_dependent(&fetched, "y"), 1);
    assert_eq!(resolve_matrix_order_dependent(&fetched, "fixed"), 0);
    assert_eq!(resolve_matrix_order_dependent(&fetched, "nestedFixed"), 0);
    assert_unordered_compound_return_explore(&conn);
}

fn assert_unordered_compound_return_explore(conn: &Connection) {
    let source = r#"
package Test {
  private import ScalarValues::*;
  action compoundExplore {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    calc def Read {
      in v : Integer = 0;
      attribute q : Integer := 0;
      if q > 0 {
        return : Integer = q;
      } else {
        return : Integer = 7;
      }
      assign q := v;
    }
    first start;
    fork split;
    action w1 { assign x := 1; }
    action w2 { assign x := 2; }
    join sync;
    action call { assign fixed := Read(x); }
    done;
    succession first start then split;
    succession first split then w1;
    succession first split then w2;
    succession first w1 then sync;
    succession first w2 then sync;
    succession first sync then call;
    succession first call then done;
  }
  action directReturnExplore {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    calc def Read {
      in v : Integer = 0;
      attribute q : Integer := 0;
      return : Integer = 7;
      assign q := v;
    }
    first start;
    fork split;
    action w1 { assign x := 1; }
    action w2 { assign x := 2; }
    join sync;
    action call { assign fixed := Read(x); }
    done;
    succession first start then split;
    succession first split then w1;
    succession first split then w2;
    succession first w1 then sync;
    succession first w2 then sync;
    succession first sync then call;
    succession first call then done;
  }
}
"#;
    let model = conn
        .parse_content(source, &ParseOptions::default())
        .expect("parse explore model");
    let collect = |action: &str| -> BTreeSet<(i64, i64)> {
        let exp = model
            .explore_action(action, &BTreeMap::new(), &RunOptions::default())
            .unwrap_or_else(|e| panic!("Rust explore_action({action}) failed: {e}"));
        exp.outcomes
            .iter()
            .map(|o| {
                let x = match o.outputs.get("x") {
                    Some(Value::Integer(v)) => *v,
                    other => panic!("unexpected x output: {other:?}"),
                };
                let fixed = match o.outputs.get("fixed") {
                    Some(Value::Integer(v)) => *v,
                    other => panic!("unexpected fixed output: {other:?}"),
                };
                (x, fixed)
            })
            .collect()
    };
    let want_compound: BTreeSet<(i64, i64)> =
        [(1, 1), (1, 7), (2, 2), (2, 7)].into_iter().collect();
    assert_eq!(collect("Test::compoundExplore"), want_compound);
    let want_direct: BTreeSet<(i64, i64)> = [(1, 7), (2, 7)].into_iter().collect();
    assert_eq!(collect("Test::directReturnExplore"), want_direct);
}
