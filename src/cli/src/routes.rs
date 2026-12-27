//! `routes`：`GET /routes`，期望路由清单——跨仓路由的单一来源。
//!
//! 按 service 过滤时把参数交给 provider（`?service=<值>`），别在本地筛：
//! 同一份正本里躺着 `qtcloud-infra` 与 `qtcloud-devops` 的路由。

use crate::client;

pub fn run(base: &str, service: Option<&str>) -> Result<(), String> {
    let path = client::with_query("/routes", &[("service", service)]);
    client::call(base, "GET", &path, None)
}
