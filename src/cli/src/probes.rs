//! `probes`：`GET /probes` 读探测快照，`PUT /probes` 整份上报。
//!
//! 探测是「服务现在是否活着、跑哪一版」的事实：一条条 URL + 状态码 + 检查时间。
//! 上报后 provider 会拿它算健康警告（非 200 的进 `drift` 的 `warnings`），
//! 与证书到期（`certificate_expiring`）并列，不混进 desired/observed 的四态漂移。

use std::path::PathBuf;

use crate::client;

/// `probes get`：读最近一次探测快照（未上报时 provider 回 404）。
pub fn get(base: &str) -> Result<(), String> {
    client::call(base, "GET", "/probes", None)
}

/// `probes put <文件>`：整份替换探测快照，文件形如
/// `{"probes":[{"id","url","status","latency_ms","checked_at","version","note"}],"collected_by","source"}`。
pub fn put(base: &str, file: &PathBuf) -> Result<(), String> {
    let text = std::fs::read_to_string(file)
        .map_err(|error| format!("读不了 {}：{error}", file.display()))?;
    if let Err(error) = serde_json::from_str::<serde_json::Value>(&text) {
        return Err(format!("{} 不是合法 JSON：{error}", file.display()));
    }
    client::call(base, "PUT", "/probes", Some(&text))
}
