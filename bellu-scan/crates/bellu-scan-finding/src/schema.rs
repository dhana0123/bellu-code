//! JSON Schema of the output format (Requirement 2.17).
//!
//! The schema is generated from the [`Report`] types with `schemars` and
//! committed as `bellu-scan/schema/bellu-scan-output-1.json`. A test fails
//! when the committed file differs from the generated one; run
//! `BELLU_SCAN_UPDATE_SCHEMA=1 cargo test -p bellu-scan-finding --test schema`
//! to rewrite it.

use schemars::transform::Transform;

use crate::report::{Report, SCHEMA_VERSION};

/// Removes `null` from optional fields. bellu-scan omits absent optional
/// fields and never writes `null`, so `Option<T>` is published as plain `T`
/// (not in `required`). Handles the three forms schemars emits:
/// `"type": [T, "null"]`, `anyOf: [{..T..}, {"type": "null"}]`, and the
/// `"default": null` added by `#[serde(default)]`.
#[derive(Clone)]
struct NoNull;

fn is_null_schema(v: &serde_json::Value) -> bool {
    v.get("type").and_then(serde_json::Value::as_str) == Some("null")
        && v.as_object().is_some_and(|o| o.len() == 1)
}

impl Transform for NoNull {
    fn transform(&mut self, schema: &mut schemars::Schema) {
        if schema
            .get("default")
            .is_some_and(serde_json::Value::is_null)
        {
            schema.remove("default");
        }
        if let Some(serde_json::Value::Array(types)) = schema.get_mut("type") {
            types.retain(|t| t != "null");
            if types.len() == 1 {
                let t = types.remove(0);
                schema.insert("type".into(), t);
            }
        }
        if let Some(serde_json::Value::Array(alts)) = schema.get("anyOf")
            && alts.len() == 2
            && let Some(keep) = alts.iter().find(|a| !is_null_schema(a))
            && alts.iter().any(is_null_schema)
            && let Some(keep) = keep.as_object().cloned()
        {
            schema.remove("anyOf");
            for (k, v) in keep {
                schema.insert(k, v);
            }
        }
        schemars::transform::transform_subschemas(self, schema);
    }
}

/// File name of the committed schema for MAJOR version 1.
pub const OUTPUT_SCHEMA_FILE: &str = "bellu-scan-output-1.json";

/// The output JSON Schema (draft 2020-12) as a JSON value.
pub fn output_schema() -> serde_json::Value {
    let mut schema = schemars::schema_for!(Report);
    NoNull.transform(&mut schema);
    schema.insert("title".into(), "bellu-scan output".into());
    schema.insert(
        "description".into(),
        format!("bellu-scan JSON output, schema_version {SCHEMA_VERSION} (MAJOR 1).").into(),
    );
    schema.to_value()
}

/// [`output_schema`] as pretty-printed text with a trailing newline, the
/// exact content of the committed file.
pub fn output_schema_text() -> String {
    let mut s = serde_json::to_string_pretty(&output_schema()).unwrap_or_default();
    s.push('\n');
    s
}
