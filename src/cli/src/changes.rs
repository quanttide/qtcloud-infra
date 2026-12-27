//! `changes`：`GET /changes` 查变更记录，`PATCH /changes/{id}` 回写执行结果。
//!
//! `PUT /desired` 只把差异落成 `pending` 变更；动作做完还得回执，否则
//! `changes list --status pending` 一直挂着，看不出到底执行了没有。

use serde_json::json;

use crate::client;

/// 列出变更记录（按创建时间倒序）；三个过滤条件都交给 provider。
pub fn list(
    base: &str,
    status: Option<&str>,
    kind: Option<&str>,
    resource: Option<&str>,
) -> Result<(), String> {
    let path = client::with_query(
        "/changes",
        &[("status", status), ("kind", kind), ("resource", resource)],
    );
    client::call(base, "GET", &path, None)
}

/// 回写一条变更的执行结果：`status` 三取一（`pending` / `applied` / `failed`），
/// `result` 与 `by` 给了才进请求体。
pub fn report(
    base: &str,
    id: &str,
    status: &str,
    result: Option<&str>,
    by: Option<&str>,
) -> Result<(), String> {
    let id = id.trim();
    if id.is_empty() {
        return Err("变更 id 不能为空".to_string());
    }
    if status.trim().is_empty() {
        return Err("要给 --status（applied 或 failed）".to_string());
    }

    let mut body = serde_json::Map::new();
    body.insert("status".to_string(), json!(status.trim()));
    if let Some(result) = result.map(str::trim).filter(|value| !value.is_empty()) {
        body.insert("result".to_string(), json!(result));
    }
    if let Some(by) = by.map(str::trim).filter(|value| !value.is_empty()) {
        body.insert("reported_by".to_string(), json!(by));
    }
    let payload =
        serde_json::to_string(&serde_json::Value::Object(body)).map_err(|e| e.to_string())?;

    client::call(
        base,
        "PATCH",
        &format!("/changes/{}", client::encode_query(id)),
        Some(&payload),
    )
}
