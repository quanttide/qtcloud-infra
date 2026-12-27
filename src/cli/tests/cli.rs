//! 进程级测试：本机假 provider（std TcpListener），禁真实网络。
//!
//! 被测对象是构建出来的二进制：`whoami`、`routes`、`desired put`、`changes list`、`changes report`
//! 逐条核请求行、请求头与请求体；504 重试与 401 错误体单独钉。

use std::io::{Read, Write};
use std::net::TcpListener;
use std::path::PathBuf;
use std::process::{Command, Output};
use std::thread;
use std::time::Duration;

use qtcloud_infra_cli::client::{BASE_URL_ENV, CREDENTIALS_ENV};

/// 收到的一条请求：方法、目标（路径带查询串）、头块、体。
#[derive(Debug, Clone)]
struct Hit {
    method: String,
    target: String,
    headers: String,
    body: String,
}

impl Hit {
    fn header(&self, name: &str) -> Option<String> {
        let prefix = format!("{name}:");
        self.headers
            .lines()
            .find(|line| line.to_ascii_lowercase().starts_with(&prefix))
            .map(|line| line[prefix.len()..].trim().to_string())
    }
}

/// 起一个假 provider：按顺序回给定响应，把收到的请求交回来。
fn spawn_server(responses: Vec<(u16, String)>) -> (String, thread::JoinHandle<Vec<Hit>>) {
    let listener = TcpListener::bind("127.0.0.1:0").expect("应能绑定本机端口");
    let addr = listener.local_addr().expect("应能取本地地址");
    let handle = thread::spawn(move || {
        let mut hits = Vec::new();
        for (status, payload) in responses {
            let (mut stream, _) = listener.accept().expect("应能接到请求");
            stream.set_read_timeout(Some(Duration::from_secs(5))).ok();

            let mut raw = Vec::new();
            let mut buffer = [0u8; 1024];
            let head_end = loop {
                let read = stream.read(&mut buffer).expect("应能读请求");
                if read == 0 {
                    break raw.len();
                }
                raw.extend_from_slice(&buffer[..read]);
                if let Some(position) = raw.windows(4).position(|window| window == b"\r\n\r\n") {
                    break position;
                }
            };
            let head = String::from_utf8_lossy(&raw[..head_end]).to_string();
            let mut request_body =
                String::from_utf8_lossy(&raw[head_end.saturating_add(4)..]).to_string();

            let content_length = head
                .lines()
                .find_map(|line| {
                    let lower = line.to_ascii_lowercase();
                    lower
                        .strip_prefix("content-length:")
                        .and_then(|value| value.trim().parse::<usize>().ok())
                })
                .unwrap_or(0);
            while request_body.len() < content_length {
                let read = stream.read(&mut buffer).expect("应能读请求体");
                if read == 0 {
                    break;
                }
                request_body.push_str(&String::from_utf8_lossy(&buffer[..read]));
            }

            let mut lines = head.lines();
            let request_line = lines.next().unwrap_or_default().to_string();
            let mut parts = request_line.split_whitespace();
            let method = parts.next().unwrap_or_default().to_string();
            let target = parts.next().unwrap_or_default().to_string();
            hits.push(Hit {
                method,
                target,
                headers: head.clone(),
                body: request_body,
            });

            let reason = match status {
                200 => "OK",
                401 => "Unauthorized",
                404 => "Not Found",
                504 => "Gateway Timeout",
                _ => "Status",
            };
            let response = format!(
                "HTTP/1.1 {status} {reason}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{payload}",
                payload.len()
            );
            stream.write_all(response.as_bytes()).expect("应能回响应");
            stream.flush().ok();
        }
        hits
    });
    (format!("http://{addr}"), handle)
}

fn temp_path(name: &str) -> PathBuf {
    std::env::temp_dir().join(format!(
        "qtcloud-infra-cli-test-{}-{name}",
        std::process::id()
    ))
}

/// 写一份带令牌的凭据文件（按假 provider 的身份云地址分节）。
fn write_credentials(base: &str, name: &str) -> PathBuf {
    let path = temp_path(name);
    let key = qtcloud_infra_cli::client::auth_issuer(base);
    let creds = serde_json::json!({
        key: {"token": "qtpat_test_123", "name": "cli", "created_at": "2026-12-27T00:00:00Z"}
    });
    std::fs::write(&path, creds.to_string()).expect("应能写凭据文件");
    path
}

fn run_cli(base_url: &str, creds_path: &std::path::Path, args: &[&str]) -> Output {
    let mut command = Command::new(env!("CARGO_BIN_EXE_qtcloud-infra"));
    command.current_dir(env!("CARGO_MANIFEST_DIR"));
    for key in [
        "HTTP_PROXY",
        "HTTPS_PROXY",
        "ALL_PROXY",
        "http_proxy",
        "https_proxy",
        "all_proxy",
    ] {
        command.env_remove(key);
    }
    command.env(BASE_URL_ENV, base_url);
    command.env(CREDENTIALS_ENV, creds_path);
    command.args(args);
    command.output().expect("应能启动 qtcloud-infra")
}

#[test]
fn version_flag_prints_package_version() {
    let output = Command::new(env!("CARGO_BIN_EXE_qtcloud-infra"))
        .arg("--version")
        .output()
        .expect("应能启动 qtcloud-infra");

    assert_eq!(output.status.code(), Some(0));
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert_eq!(
        stdout.trim(),
        format!("qtcloud-infra {}", env!("CARGO_PKG_VERSION"))
    );
}

#[test]
fn whoami带令牌打me并打印账号() {
    let body = r#"{"sub":"u1","username":"alice","email":"alice@example.com"}"#.to_string();
    let (base, server) = spawn_server(vec![(200, body)]);
    let creds = write_credentials(&base, "whoami.json");

    let output = run_cli(&format!("{base}/"), &creds, &["whoami"]);
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert!(stdout.contains("\"username\": \"alice\""), "{stdout}");
    assert_eq!(hits.len(), 1);
    assert_eq!(hits[0].method, "GET");
    assert_eq!(hits[0].target, "/me");
    assert!(
        hits[0]
            .header("authorization")
            .is_some_and(|value| value.starts_with("Bearer ")),
        "应带 Bearer 令牌：{}",
        hits[0].headers
    );
}

#[test]
fn 无令牌直接报错且不发请求() {
    let creds = temp_path("empty.json");
    std::fs::write(&creds, "{}").expect("应能写空凭据文件");

    let output = run_cli("http://127.0.0.1:1", &creds, &["whoami"]);
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(1));
    let stderr = String::from_utf8_lossy(&output.stderr);
    assert!(stderr.contains("取令牌失败"), "{stderr}");
    assert!(stderr.contains("qtcloud-auth login"), "{stderr}");
    // 基址指向不可达端口：若真发了请求，报错会是「请求失败」而不是取令牌失败。
    assert!(!stderr.contains("请求失败"), "{stderr}");
}

#[test]
fn routes按service过滤走查询串() {
    let body = r#"[{"id":"qtcloud-infra-healthz","service":"qtcloud-infra"}]"#.to_string();
    let (base, server) = spawn_server(vec![(200, body)]);
    let creds = write_credentials(&base, "routes.json");

    let output = run_cli(&base, &creds, &["routes", "--service", "qtcloud-infra"]);
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert!(stdout.contains("qtcloud-infra-healthz"), "{stdout}");
    assert_eq!(hits[0].method, "GET");
    assert_eq!(hits[0].target, "/routes?service=qtcloud-infra");
}

#[test]
fn desired_put整份替换走put并带请求体() {
    let payload = r#"{"routes":[{"id":"r1","service":"qtcloud-infra"}]}"#;
    let (base, server) = spawn_server(vec![(
        200,
        r#"{"routes":[],"updated_at":"2026-12-27T00:00:00Z"}"#.to_string(),
    )]);
    let creds = write_credentials(&base, "desired.json");
    let file = temp_path("desired-payload.json");
    std::fs::write(&file, payload).expect("应能写待发文件");

    let output = run_cli(
        &base,
        &creds,
        &["desired", "put", file.to_str().expect("路径应是 UTF-8")],
    );
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);
    let _ = std::fs::remove_file(&file);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    assert_eq!(hits[0].method, "PUT");
    assert_eq!(hits[0].target, "/desired");
    assert_eq!(hits[0].body, payload, "应把文件原文整份发出去");
    assert!(
        hits[0]
            .header("content-type")
            .is_some_and(|value| value.contains("application/json")),
        "应声明 JSON 请求体：{}",
        hits[0].headers
    );
}

#[test]
fn desired_put非json文件本地就退1不发请求() {
    let creds = temp_path("desired-bad.json");
    std::fs::write(&creds, "{}").expect("应能写凭据文件");
    let file = temp_path("desired-bad-payload.json");
    std::fs::write(&file, "{oops").expect("应能写坏文件");

    let output = run_cli(
        "http://127.0.0.1:1",
        &creds,
        &["desired", "put", file.to_str().expect("路径应是 UTF-8")],
    );
    let _ = std::fs::remove_file(&creds);
    let _ = std::fs::remove_file(&file);

    assert_eq!(output.status.code(), Some(1));
    let stderr = String::from_utf8_lossy(&output.stderr);
    assert!(stderr.contains("不是合法 JSON"), "{stderr}");
}

#[test]
fn changes_list把过滤条件交给provider() {
    let (base, server) = spawn_server(vec![(200, "[]".to_string())]);
    let creds = write_credentials(&base, "changes-list.json");

    let output = run_cli(
        &base,
        &creds,
        &[
            "changes",
            "list",
            "--status",
            "pending",
            "--kind",
            "gateway_route",
        ],
    );
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    assert_eq!(hits[0].method, "GET");
    assert_eq!(hits[0].target, "/changes?status=pending&kind=gateway_route");
}

#[test]
fn changes_report走patch并把结果写进请求体() {
    let body = r#"{"id":"chg-1","status":"applied"}"#.to_string();
    let (base, server) = spawn_server(vec![(200, body)]);
    let creds = write_credentials(&base, "changes-report.json");

    let output = run_cli(
        &base,
        &creds,
        &[
            "changes",
            "report",
            "chg-1",
            "--status",
            "applied",
            "--result",
            "网关已发布",
            "--by",
            "hermes",
        ],
    );
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    assert_eq!(hits[0].method, "PATCH");
    assert_eq!(hits[0].target, "/changes/chg-1");
    let sent: serde_json::Value = serde_json::from_str(&hits[0].body).expect("请求体应是 JSON");
    assert_eq!(sent["status"], "applied");
    assert_eq!(sent["result"], "网关已发布");
    assert_eq!(sent["reported_by"], "hermes");
}

#[test]
fn drift接口回504时重试一次即通() {
    let drift = r#"{"routes":[],"cdn_domains":[],"summary":{"routes":0,"cdn_domains":0}}"#;
    let (base, server) = spawn_server(vec![(504, String::new()), (200, drift.to_string())]);
    let creds = write_credentials(&base, "drift-retry.json");

    let output = run_cli(&base, &creds, &["drift"]);
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    assert_eq!(hits.len(), 2, "504 应重试：{}", hits.len());
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert!(stdout.contains("\"routes\": 0"), "{stdout}");
}

#[test]
fn 服务端四百零一按错误体打印并退1() {
    let (base, server) = spawn_server(vec![(
        401,
        r#"{"error":{"code":"authorization_required","message":"未登录或凭据无效"}}"#.to_string(),
    )]);
    let creds = write_credentials(&base, "unauth.json");

    let output = run_cli(&base, &creds, &["drift"]);
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(hits.len(), 1, "401 不该重试");
    assert_eq!(output.status.code(), Some(1));
    let stderr = String::from_utf8_lossy(&output.stderr);
    assert!(stderr.contains("HTTP 401"), "{stderr}");
    assert!(
        stderr.contains("authorization_required：未登录或凭据无效"),
        "{stderr}"
    );
}

#[test]
fn probes_get读探测快照() {
    let body = r#"{"probes":[{"id":"qtcloud-code-healthz","url":"https://api.quanttide.com/qtcloud-code/healthz","status":200,"checked_at":"2026-12-27T07:00:00Z"}],"reported_at":"2026-12-27T07:00:01Z"}"#.to_string();
    let (base, server) = spawn_server(vec![(200, body)]);
    let creds = write_credentials(&base, "probes-get.json");

    let output = run_cli(&base, &creds, &["probes", "get"]);
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert!(stdout.contains("qtcloud-code-healthz"), "{stdout}");
    assert_eq!(hits[0].method, "GET");
    assert_eq!(hits[0].target, "/probes");
}

#[test]
fn probes_put整份上报走put并带请求体() {
    let payload = r#"{"probes":[{"id":"p1","url":"https://example.com/healthz","status":200,"checked_at":"2026-12-27T07:00:00Z"}],"collected_by":"hermes","source":"curl"}"#;
    let (base, server) = spawn_server(vec![(
        200,
        r#"{"probes":[{"id":"p1"}],"reported_at":"2026-12-27T07:00:01Z"}"#.to_string(),
    )]);
    let creds = write_credentials(&base, "probes-put.json");
    let file = temp_path("probes-payload.json");
    std::fs::write(&file, payload).expect("应能写待发文件");

    let output = run_cli(
        &base,
        &creds,
        &["probes", "put", file.to_str().expect("路径应是 UTF-8")],
    );
    let hits = server.join().expect("假 provider 线程应正常结束");
    let _ = std::fs::remove_file(&creds);
    let _ = std::fs::remove_file(&file);

    assert_eq!(output.status.code(), Some(0), "{output:?}");
    assert_eq!(hits[0].method, "PUT");
    assert_eq!(hits[0].target, "/probes");
    assert_eq!(hits[0].body, payload, "应把文件原文整份发出去");
}
