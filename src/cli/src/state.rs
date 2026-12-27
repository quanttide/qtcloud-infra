//! `desired` 与 `observed`：读整份状态（`get`）或整份替换（`put`）。
//!
//! 两侧共用同一套语义：**`put` 是整份替换**，不是按 id 合并——清单里漏一条等于
//! 删一条，provider 会把它落成一条 `delete` 变更。所以 `put` 前先 `get` 拿全量，
//! 只动要动的那条。本地先校一遍 JSON 能不能解析，省一次往返；字段合法性归 provider。

use std::path::PathBuf;

use crate::client;

/// `get` 或 `put <文件>`。
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum StateCommand {
    Get,
    Put { file: PathBuf },
}

/// `desired`：期望状态（人或工具写入的那一侧）。
pub fn desired(base: &str, command: &StateCommand) -> Result<(), String> {
    run(base, "desired", command)
}

/// `observed`：观测快照（cli / CI / agent 上报的那一侧；路由多带 `deployed`）。
pub fn observed(base: &str, command: &StateCommand) -> Result<(), String> {
    run(base, "observed", command)
}

fn run(base: &str, collection: &str, command: &StateCommand) -> Result<(), String> {
    let path = format!("/{collection}");
    match command {
        StateCommand::Get => client::call(base, "GET", &path, None),
        StateCommand::Put { file } => {
            let text = std::fs::read_to_string(file)
                .map_err(|error| format!("读不了 {}：{error}", file.display()))?;
            if let Err(error) = serde_json::from_str::<serde_json::Value>(&text) {
                return Err(format!("{} 不是合法 JSON：{error}", file.display()));
            }
            client::call(base, "PUT", &path, Some(&text))
        }
    }
}
