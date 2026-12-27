//! provider 客户端的公共件：基址、令牌、请求与错误体解析。
//!
//! 令牌沿用共享凭据文件：`QTCLOUD_CREDENTIALS` 优先，默认
//! `~/.config/quanttide/credentials.json`，按身份云地址分节（`<基址 origin>/qtcloud-auth`）。
//! 网关入口常回 504（瞬时抖动，同一条请求重试即通），所以每条请求最多试
//! [`MAX_ATTEMPTS`] 次、间隔 [`RETRY_DELAY`]；`/healthz` 之外都要令牌。

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::time::Duration;

use serde::Deserialize;
use serde_json::Value;

/// 网关基址环境变量。
pub const BASE_URL_ENV: &str = "QTCLOUD_INFRA_API_BASE_URL";

/// 默认网关基址。
pub const DEFAULT_BASE_URL: &str = "https://api.quanttide.com/qtcloud-infra";

/// 凭据文件环境变量。
pub const CREDENTIALS_ENV: &str = "QTCLOUD_CREDENTIALS";

/// 身份云地址环境变量（不给就按基址的 origin 推）。
pub const AUTH_URL_ENV: &str = "QTCLOUD_AUTH_URL";

/// 单条请求最多试几次：网关 504 是瞬时抖动，重试即通，不必去重启服务。
pub const MAX_ATTEMPTS: u8 = 5;

/// 两次尝试之间等多久。
pub const RETRY_DELAY: Duration = Duration::from_secs(1);

/// 凭据文件里的一条记录（只取令牌）。
#[derive(Debug, Deserialize)]
struct Entry {
    token: String,
}

/// 网关基址：命令行 `--api-base` > 环境变量 > 默认生产地址。
pub fn base_url(from_flag: Option<&str>) -> String {
    let pick = |value: &str| {
        let trimmed = value.trim();
        (!trimmed.is_empty()).then(|| trimmed.to_string())
    };
    if let Some(flag) = from_flag.and_then(pick) {
        return flag;
    }
    if let Ok(value) = std::env::var(BASE_URL_ENV)
        && let Some(base) = pick(&value)
    {
        return base;
    }
    DEFAULT_BASE_URL.to_string()
}

/// 身份云地址键：取基址的 origin（`scheme://host[:port]`）拼 `/qtcloud-auth`
/// ——凭据文件按身份云地址分节，默认基址对应的键是
/// `https://api.quanttide.com/qtcloud-auth`。`QTCLOUD_AUTH_URL` 非空时直接取它。
pub fn auth_issuer(base: &str) -> String {
    if let Ok(custom) = std::env::var(AUTH_URL_ENV) {
        let trimmed = custom.trim().trim_end_matches('/');
        if !trimmed.is_empty() {
            return trimmed.to_string();
        }
    }
    format!("{}/qtcloud-auth", origin_of(base))
}

/// 基址的 origin：去掉路径与尾斜杠，留 `scheme://host[:port]`。
fn origin_of(base: &str) -> String {
    let trimmed = base.trim().trim_end_matches('/');
    match trimmed.split_once("://") {
        Some((scheme, rest)) => {
            let host = rest.split('/').next().unwrap_or(rest);
            format!("{scheme}://{host}")
        }
        None => trimmed.to_string(),
    }
}

/// 凭据文件路径：`QTCLOUD_CREDENTIALS` 优先，默认 `~/.config/quanttide/credentials.json`。
pub fn credentials_path() -> PathBuf {
    match std::env::var(CREDENTIALS_ENV) {
        Ok(custom) if !custom.is_empty() => PathBuf::from(custom),
        _ => {
            let home = std::env::var("HOME").unwrap_or_else(|_| ".".to_string());
            PathBuf::from(home).join(".config/quanttide/credentials.json")
        }
    }
}

/// 从凭据文本里取某一节的令牌。
pub fn token_from_text(text: &str, issuer: &str) -> Option<String> {
    let entries: BTreeMap<String, Entry> = serde_json::from_str(text).ok()?;
    entries
        .get(issuer)
        .map(|entry| entry.token.clone())
        .filter(|token| !token.trim().is_empty())
}

/// 取令牌；文件读不到、解析失败、没有这一节都要说清是哪种，别让人猜。
pub fn token(issuer: &str) -> Result<String, String> {
    let path = credentials_path();
    let text = std::fs::read_to_string(&path).map_err(|error| {
        format!(
            "取令牌失败：{}：{error}，先跑 qtcloud-auth login 登录身份云签发令牌（本命令不自动登录）",
            path.display()
        )
    })?;
    token_from_text(&text, issuer).ok_or_else(|| {
        format!(
            "取令牌失败：{}：没有 {issuer} 的令牌，先跑 qtcloud-auth login 登录身份云签发令牌（本命令不自动登录）",
            path.display()
        )
    })
}

/// 从服务端错误体 `{"error":{"code","message"}}` 取 `code：message`；取不到就原样。
pub fn describe_error(body: &str) -> String {
    if let Ok(value) = serde_json::from_str::<Value>(body)
        && let Some(error) = value.get("error")
    {
        let code = error.get("code").and_then(Value::as_str);
        let message = error.get("message").and_then(Value::as_str);
        if let (Some(code), Some(message)) = (code, message) {
            return format!("{code}：{message}");
        }
        if let Some(message) = message {
            return message.to_string();
        }
        if let Some(code) = code {
            return code.to_string();
        }
    }
    let trimmed = body.trim();
    if trimmed.is_empty() {
        "（无响应体）".to_string()
    } else {
        trimmed.to_string()
    }
}

/// 把查询参数值按 RFC 3986 的非保留字符规则转义（service、status 这类值照常原样）。
pub fn encode_query(value: &str) -> String {
    let mut encoded = String::with_capacity(value.len());
    for byte in value.bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'.' | b'_' | b'~' => {
                encoded.push(byte as char);
            }
            _ => encoded.push_str(&format!("%{byte:02X}")),
        }
    }
    encoded
}

/// 发一条请求并回响应体；504 与网络失败按 [`MAX_ATTEMPTS`] 重试，别的一律直接报错。
///
/// `token` 为 `None` 时不带 `Authorization`（`/healthz` 这类公开端点）。
pub fn request(
    method: &str,
    url: &str,
    token: Option<&str>,
    body: Option<&str>,
) -> Result<String, String> {
    let agent = ureq::AgentBuilder::new()
        .timeout(Duration::from_secs(30))
        .build();

    let mut last_error = String::new();
    for attempt in 1..=MAX_ATTEMPTS {
        let mut call = agent.request(method, url);
        if let Some(token) = token {
            call = call.set("Authorization", &format!("Bearer {token}"));
        }
        let outcome = match body {
            Some(payload) => {
                call = call.set("Content-Type", "application/json");
                call.send_string(payload)
            }
            None => call.call(),
        };

        match outcome {
            Ok(response) => {
                return response
                    .into_string()
                    .map_err(|error| format!("读响应失败：{error}"));
            }
            Err(ureq::Error::Status(504, _)) => {
                last_error = format!("HTTP 504：网关超时（已试 {attempt} 次）");
            }
            Err(ureq::Error::Status(code, response)) => {
                let text = response.into_string().unwrap_or_default();
                return Err(format!("HTTP {code}：{}", describe_error(&text)));
            }
            Err(ureq::Error::Transport(error)) => {
                last_error = format!("请求失败：{error}（已试 {attempt} 次）");
            }
        }
        if attempt < MAX_ATTEMPTS {
            std::thread::sleep(RETRY_DELAY);
        }
    }
    Err(last_error)
}

/// 拼一条带查询串的地址：值为空的参数不传。
pub fn with_query(path: &str, params: &[(&str, Option<&str>)]) -> String {
    let mut query = String::new();
    for (key, value) in params {
        let Some(value) = value.map(str::trim).filter(|value| !value.is_empty()) else {
            continue;
        };
        query.push_str(if query.is_empty() { "?" } else { "&" });
        query.push_str(key);
        query.push('=');
        query.push_str(&encode_query(value));
    }
    format!("{path}{query}")
}

/// 打印响应体：能解析成 JSON 就缩进着打，不是 JSON 就原样打。
pub fn print_body(body: &str) -> Result<(), String> {
    let trimmed = body.trim();
    if trimmed.is_empty() {
        return Err("服务端返回空响应体".to_string());
    }
    match serde_json::from_str::<Value>(trimmed) {
        Ok(value) => {
            let pretty = serde_json::to_string_pretty(&value).map_err(|error| error.to_string())?;
            println!("{pretty}");
            Ok(())
        }
        Err(_) => {
            println!("{trimmed}");
            Ok(())
        }
    }
}

/// 取令牌再按 `method` 打一条受保护接口，最后打印响应体。
pub fn call(base: &str, method: &str, path: &str, body: Option<&str>) -> Result<(), String> {
    let token = token(&auth_issuer(base))?;
    let url = format!("{}{path}", base.trim_end_matches('/'));
    let response = request(method, &url, Some(&token), body)?;
    print_body(&response)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn 按身份云地址取令牌() {
        let text = r#"{"https://api.example.com/qtcloud-auth":{"token":"qtpat_abc"}}"#;
        assert_eq!(
            token_from_text(text, "https://api.example.com/qtcloud-auth"),
            Some("qtpat_abc".to_string())
        );
        assert_eq!(
            token_from_text(text, "https://other.example.com/qtcloud-auth"),
            None
        );
        assert_eq!(token_from_text("{", "issuer"), None);
    }

    #[test]
    fn 身份云键是基址的origin拼qtcloud_auth() {
        assert_eq!(
            auth_issuer("http://127.0.0.1:8787/"),
            "http://127.0.0.1:8787/qtcloud-auth"
        );
        assert_eq!(
            auth_issuer("https://api.quanttide.com/qtcloud-infra"),
            "https://api.quanttide.com/qtcloud-auth"
        );
    }

    #[test]
    fn 解析服务端错误体() {
        assert_eq!(
            describe_error(
                r#"{"error":{"code":"authorization_required","message":"未登录或凭据无效"}}"#
            ),
            "authorization_required：未登录或凭据无效"
        );
        assert_eq!(describe_error(""), "（无响应体）");
    }

    #[test]
    fn 空值参数不落进查询串() {
        assert_eq!(
            with_query(
                "/routes",
                &[("service", Some("qtcloud-infra")), ("x", None)]
            ),
            "/routes?service=qtcloud-infra"
        );
        assert_eq!(with_query("/drift", &[("service", None)]), "/drift");
        assert_eq!(
            with_query(
                "/changes",
                &[("status", Some("pending")), ("kind", Some("gateway_route"))]
            ),
            "/changes?status=pending&kind=gateway_route"
        );
    }

    #[test]
    fn 查询值会转义() {
        assert_eq!(encode_query("a b"), "a%20b");
        assert_eq!(encode_query("qtcloud-infra"), "qtcloud-infra");
    }
}
