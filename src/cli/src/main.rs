//! qtcloud-infra CLI 入口：参数解析在这一层，命令与请求在库里。
//!
//! 所有命令都经 provider 的 HTTP 接口执行（默认 `https://api.quanttide.com/qtcloud-infra`，
//! 可用 `--api-base` 或环境变量 `QTCLOUD_INFRA_API_BASE_URL` 覆盖，本地开发指
//! `http://localhost:8080`），不读写本地数据文件。

use std::path::PathBuf;

use clap::{Parser, Subcommand};
use qtcloud_infra_cli::{changes, client, drift, probes, routes, state, whoami};

#[derive(Parser)]
#[command(
    name = "qtcloud-infra",
    version,
    about = "量潮基础设施云 CLI：读写 provider 的期望状态、观测快照、漂移与变更"
)]
struct Cli {
    /// provider API 基址（默认生产；也可用 QTCLOUD_INFRA_API_BASE_URL）
    #[arg(long, global = true)]
    api_base: Option<String>,

    #[command(subcommand)]
    command: Commands,
}

#[derive(Subcommand)]
enum Commands {
    /// 账号查询：GET /me，打印身份云里的登录人
    Whoami,
    /// 期望路由清单：GET /routes（跨仓路由单一来源），可 --service 过滤
    Routes {
        /// 只列某个 service 的路由（如 qtcloud-infra / qtcloud-devops）
        #[arg(long)]
        service: Option<String>,
    },
    /// 期望状态：get 读整份，put 整份替换（漏一条等于删一条）
    Desired {
        #[command(subcommand)]
        command: StateCommands,
    },
    /// 观测快照：get 读最近一次上报，put 整份替换（路由带 deployed）
    Observed {
        #[command(subcommand)]
        command: StateCommands,
    },
    /// 漂移：GET /drift，desired 与最近观测的差异
    Drift,
    /// 变更记录：list 查（--status/--kind/--resource 过滤），report 回写执行结果
    Changes {
        #[command(subcommand)]
        command: ChangesCommands,
    },
    /// 探测快照：get 读最近一次（非 200 会进 drift 的 warnings），put 整份上报
    Probes {
        #[command(subcommand)]
        command: ProbesCommands,
    },
}

#[derive(Subcommand)]
enum ProbesCommands {
    /// 读最近一次探测快照（未上报时 404）
    Get,
    /// 整份替换探测快照：一条条 URL + 状态码 + 检查时间
    Put {
        /// JSON 文件路径（`{probes:[...], collected_by?, source?}`）
        file: PathBuf,
    },
}

#[derive(Subcommand)]
enum StateCommands {
    /// 读整份
    Get,
    /// 整份替换：整份 PUT，清单里漏一条等于删一条
    Put {
        /// JSON 文件路径（`{routes?, cdn_domains?}`）
        file: PathBuf,
    },
}

#[derive(Subcommand)]
enum ChangesCommands {
    /// 列出变更记录（按创建时间倒序）
    List {
        /// 按执行状态过滤：pending / applied / failed
        #[arg(long)]
        status: Option<String>,
        /// 按种类过滤：gateway_route / cdn_domain
        #[arg(long)]
        kind: Option<String>,
        /// 按资源标识过滤（路由 id 或域名）
        #[arg(long)]
        resource: Option<String>,
    },
    /// 回写一条变更的执行结果：PATCH /changes/{id}
    Report {
        /// 变更 id（记录里的 id）
        id: String,
        /// 执行结果：applied 或 failed
        #[arg(long)]
        status: String,
        /// 结果说明（可选）
        #[arg(long)]
        result: Option<String>,
        /// 回写人（可选，如 ci / hermes）
        #[arg(long)]
        by: Option<String>,
    },
}

fn state_command(command: StateCommands) -> state::StateCommand {
    match command {
        StateCommands::Get => state::StateCommand::Get,
        StateCommands::Put { file } => state::StateCommand::Put { file },
    }
}

fn main() -> std::process::ExitCode {
    let cli = Cli::parse();
    let base = client::base_url(cli.api_base.as_deref());

    let outcome = match cli.command {
        Commands::Whoami => whoami::run(&base),
        Commands::Routes { service } => routes::run(&base, service.as_deref()),
        Commands::Desired { command } => state::desired(&base, &state_command(command)),
        Commands::Observed { command } => state::observed(&base, &state_command(command)),
        Commands::Drift => drift::run(&base),
        Commands::Changes { command } => match command {
            ChangesCommands::List {
                status,
                kind,
                resource,
            } => changes::list(
                &base,
                status.as_deref(),
                kind.as_deref(),
                resource.as_deref(),
            ),
            ChangesCommands::Report {
                id,
                status,
                result,
                by,
            } => changes::report(&base, &id, &status, result.as_deref(), by.as_deref()),
        },
        Commands::Probes { command } => match command {
            ProbesCommands::Get => probes::get(&base),
            ProbesCommands::Put { file } => probes::put(&base, &file),
        },
    };

    finish(outcome)
}

/// 成功退 0，失败把原因打到 stderr 并退 1（用法错由 clap 退 2）。
fn finish(result: Result<(), String>) -> std::process::ExitCode {
    match result {
        Ok(()) => std::process::ExitCode::SUCCESS,
        Err(message) => {
            eprintln!("错误：{message}");
            std::process::ExitCode::FAILURE
        }
    }
}
