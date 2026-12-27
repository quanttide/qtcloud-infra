//! `drift`：`GET /drift`，desired 与最近一次观测的差异。
//!
//! 收口看 `summary` 两个数都为零；`routes`／`cdn_domains` 里逐条看 `state`：
//! `missing`（desired 有、observed 无）、`extra`（反过来）、`changed`（`fields` 列
//! 逐字段差异）、`not_deployed`（正本一致但还没发布）。任一侧没写入时 provider 回 404
//! ——那是缺数据，不是没有漂移。

use crate::client;

pub fn run(base: &str) -> Result<(), String> {
    client::call(base, "GET", "/drift", None)
}
