//! `whoami`：`GET /me`，打印登录人的账号信息（身份云透传）。
//!
//! 只查账号，不登录、不签发令牌；没有令牌就报错并说明去哪签。

use crate::client;

pub fn run(base: &str) -> Result<(), String> {
    client::call(base, "GET", "/me", None)
}
