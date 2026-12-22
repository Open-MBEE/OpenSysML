//! Integration tests for the optional in-process WebAssembly (`wasip1`) engine.
#![cfg(feature = "wasm")]

use std::collections::BTreeMap;
use std::env;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::thread;

use opensysml::{
    Connection, Error, EvalOptions, ParseOptions, Query, RenderViewCompartments, RenderViewPorts,
    RenderViewRoles, RunOptions, Status, Value, WASM_ENV,
};

static COUNTER: AtomicUsize = AtomicUsize::new(0);

fn wasm_path() -> Option<PathBuf> {
    if let Ok(path) = env::var(WASM_ENV) {
        let path = PathBuf::from(path);
        if path.is_file() {
            return Some(path);
        }
    }
    let repo_candidate =
        PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../bin/wasm/wasip1/sysml-wasm.wasm");
    if repo_candidate.is_file() {
        return Some(repo_candidate);
    }
    if env::var("OPENSYSML_REQUIRE_WASM").is_ok_and(|value| !value.is_empty() && value != "0") {
        panic!("OPENSYSML_REQUIRE_WASM is set but no wasip1 sysml-wasm.wasm was found");
    }
    None
}

fn temp_dir(prefix: &str) -> PathBuf {
    let n = COUNTER.fetch_add(1, Ordering::Relaxed);
    let dir = env::temp_dir().join(format!(
        "opensysml-rust-wasm-{prefix}-{}-{n}",
        std::process::id()
    ));
    fs::create_dir_all(&dir).expect("create temp dir");
    dir
}

/// Minimal valid WebAssembly binary importing a single `() -> ()` function from `module_name`.
fn minimal_wasm_importing(module_name: &str) -> Vec<u8> {
    let mut out = vec![0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00];
    // Type section (id 1): 1 func type () -> ()
    out.extend_from_slice(&[0x01, 0x04, 0x01, 0x60, 0x00, 0x00]);
    // Import section (id 2): 1 func import <module_name>.f (type 0)
    let mut import_body = vec![0x01];
    import_body.push(module_name.len() as u8);
    import_body.extend_from_slice(module_name.as_bytes());
    import_body.push(1);
    import_body.push(b'f');
    import_body.push(0x00); // func import
    import_body.push(0x00); // type index 0
    out.push(0x02);
    out.push(import_body.len() as u8);
    out.extend_from_slice(&import_body);
    out
}

#[test]
fn wasm_rejects_missing_file_invalid_bytes_and_unsupported_imports() {
    let err = Connection::wasm_from_file("/nonexistent/opensysml/sysml-wasm.wasm")
        .expect_err("missing wasm file must fail");
    assert!(matches!(err, Error::ServiceStart(_)), "{err:?}");

    let err = Connection::wasm_from_bytes(b"not wasm").expect_err("invalid wasm bytes must fail");
    assert!(matches!(err, Error::ServiceStart(_)), "{err:?}");

    let gojs_wasm = minimal_wasm_importing("gojs");
    let err = Connection::wasm_from_bytes(&gojs_wasm).expect_err("GOOS=js module must be refused");
    match err {
        Error::ServiceStart(msg) => {
            assert!(msg.contains("gojs") && msg.contains("wasip1"), "{msg}");
        }
        other => panic!("expected ServiceStart for gojs import, got {other:?}"),
    }

    let env_wasm = minimal_wasm_importing("env");
    let err = Connection::wasm_from_bytes(&env_wasm).expect_err("non-WASI import must be refused");
    match err {
        Error::ServiceStart(msg) => {
            assert!(msg.contains("env"), "{msg}");
        }
        other => panic!("expected ServiceStart for env import, got {other:?}"),
    }

    // Valid empty Wasm module with no `_start` export.
    let empty_wasm = [0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00];
    let err = Connection::wasm_from_bytes(&empty_wasm)
        .expect_err("module without _start export must fail");
    assert!(matches!(err, Error::ServiceStart(_)), "{err:?}");
}

#[test]
fn wasm_serves_parse_eval_symbol_diagnostics_files_execution_and_service_only_refusals() {
    let Some(path) = wasm_path() else {
        eprintln!("skipping real wasip1 test: bin/wasm/wasip1/sysml-wasm.wasm not found");
        return;
    };

    let conn = Connection::wasm_from_file(&path).expect("start in-process wasip1 engine");
    assert!(!conn.server_info().version.is_empty());
    assert!(conn.capabilities().has("parse_sources"));
    assert!(conn.capabilities().has("render_view"));
    assert!(conn.private_service_pid().is_none());

    let source = r#"
package Demo {
    attribute answer : ScalarValues::Integer = 40 + 2;
    part def Engine {
        attribute power = 100;
    }
    part e : Engine;
    action def Compute {
        out item result = 7;
    }
    view def Summary {
        expose Demo::**;
    }
    view overview : Summary {
        expose Demo::**;
    }
}
"#;
    let model = conn
        .parse_content(source, &ParseOptions::default())
        .expect("parse_content over wasm");
    assert!(!model.hash().is_empty());

    // Model hash matches native sysml-grpc when a native binary is available.
    if let Ok(native) = Connection::private() {
        let native_model = native
            .parse_content(source, &ParseOptions::default())
            .expect("native parse_content");
        assert_eq!(model.hash(), native_model.hash());
    }

    let eval = model
        .evaluate("Demo::answer", &EvalOptions::default())
        .expect("evaluate over wasm");
    assert_eq!(eval.result, Value::Integer(42));

    let sym = model.symbol("Demo::e").expect("symbol lookup over wasm");
    assert_eq!(sym.name(), "e");

    let inst = model.instantiate("Demo::e").expect("instantiate over wasm");
    assert!(inst.instance.id() != 0);

    let run = model
        .execute_action("Demo::Compute", &BTreeMap::new(), &RunOptions::default())
        .expect("execute_action over wasm");
    assert!(run.outputs.contains_key("result"));

    let view = model
        .render_view_with_roles(
            "Demo::overview",
            RenderViewPorts::default(),
            &[],
            0,
            RenderViewCompartments::default(),
            RenderViewRoles::default(),
        )
        .expect("render_view over wasm");
    assert!(!view.nodes.is_empty());

    // Invalid model yields typed diagnostics.
    let bad = conn
        .parse_content(
            "package Broken { part x : NoSuchType; }\n",
            &ParseOptions::default(),
        )
        .expect("parse_content invalid model");
    let diags = bad.diagnostics();
    assert!(!diags.is_empty());

    // File loading works by absolute path.
    let dir = temp_dir("file");
    let file_path = dir.join("sample.sysml");
    fs::write(&file_path, "package FromFile { attribute x = 99; }\n").expect("write sample");
    let from_file = conn
        .parse_file(&file_path, &ParseOptions::default())
        .expect("parse_file over wasm");
    let file_eval = from_file
        .evaluate("FromFile::x", &EvalOptions::default())
        .expect("evaluate file model");
    assert_eq!(file_eval.result, Value::Integer(99));
    let _ = fs::remove_dir_all(&dir);

    // Service-only RPCs are refused cleanly: capability-gated methods return MissingCapability,
    // raw protocol calls return Status::Unimplemented.
    let query_err = model
        .query(&Query::new())
        .expect_err("Query is not served by sysml-wasm");
    assert!(
        matches!(query_err, Error::MissingCapability { .. }),
        "expected MissingCapability for Query on wasm, got: {query_err:?}"
    );
    let raw_err: Error = conn
        .call::<_, opensysml::wire::QueryResponse>(
            "Query",
            opensysml::wire::QueryRequest {
                model_hash: model.hash().to_owned(),
                ..Default::default()
            },
        )
        .expect_err("raw Query call on wasm should be UNIMPLEMENTED");
    assert_eq!(raw_err.status(), Some(Status::Unimplemented));

    // Raw calls carrying fields sysml-wasm ignores are refused rather than silently dropped.
    let eval_unit_err: Error = conn
        .call::<_, opensysml::wire::EvaluateResponse>(
            "Evaluate",
            opensysml::wire::EvaluateRequest {
                model_hash: model.hash().to_owned(),
                expression: "Demo::answer".to_owned(),
                unit_system: "si".to_owned(),
                ..Default::default()
            },
        )
        .expect_err("raw Evaluate.unit_system on wasm should be UNIMPLEMENTED");
    assert_eq!(eval_unit_err.status(), Some(Status::Unimplemented));

    let sym_props_err: Error = conn
        .call::<_, opensysml::wire::SymbolResponse>(
            "GetSymbol",
            opensysml::wire::GetSymbolRequest {
                model_hash: model.hash().to_owned(),
                symbol_id: "Demo::e".to_owned(),
                properties: vec!["name".to_owned()],
                ..Default::default()
            },
        )
        .expect_err("raw GetSymbol.properties on wasm should be UNIMPLEMENTED");
    assert_eq!(sym_props_err.status(), Some(Status::Unimplemented));

    let parse_base_err: Error = conn
        .call::<_, opensysml::wire::ParseSourcesResponse>(
            "ParseSources",
            opensysml::wire::ParseSourcesRequest {
                documents: vec![opensysml::wire::SourceDocument {
                    name: "fixture.sysml".to_owned(),
                    source: Some(opensysml::wire::source_document::Source::Content(
                        source.to_owned(),
                    )),
                    ..Default::default()
                }],
                base_model_hash: model.hash().to_owned(),
                ..Default::default()
            },
        )
        .expect_err("raw ParseSources.base_model_hash on wasm should be UNIMPLEMENTED");
    assert_eq!(parse_base_err.status(), Some(Status::Unimplemented));

    // Concurrent calls on cloned Connection serialize cleanly over the stdio pipe.
    let mut handles = Vec::new();
    for _ in 0..4 {
        let model_clone = model.clone();
        handles.push(thread::spawn(move || {
            let answer = model_clone
                .evaluate("Demo::answer", &EvalOptions::default())
                .expect("concurrent evaluate");
            assert_eq!(answer.result, Value::Integer(42));
        }));
    }
    for handle in handles {
        handle.join().expect("thread panicked");
    }

    // Second connection reuses the compiled module cache and shuts down cleanly on Drop.
    let second = Connection::wasm_from_file(&path).expect("second cached wasm connection");
    assert_eq!(second.server_info().version, conn.server_info().version);
    drop(second);
    drop(conn);
}
