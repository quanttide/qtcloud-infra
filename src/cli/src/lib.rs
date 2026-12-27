//! qtcloud-infra CLI 的库接口。
//!
//! 二进制只做参数解析，请求与命令都写在这一层：[`client`] 管基址、令牌、重试与
//! 错误体解析，[`whoami`]、[`routes`]、[`state`]、[`drift`]、[`changes`]、[`probes`] 各管一组命令。
//! 所有命令都经 provider 的 HTTP 接口执行，不读写本地数据文件。

pub mod changes;
pub mod client;
pub mod drift;
pub mod probes;
pub mod routes;
pub mod state;
pub mod whoami;
