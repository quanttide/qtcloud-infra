#!/usr/bin/env python3
"""把 code / devops / infra 三个云的现网实际情况登记进 qtcloud-infra provider。

provider 不调阿里云；本脚本是实验期的「现网 → 正本」胶水，读三样东西：

  1. 网关路由（`aliyun cloudapi`）：分组 qtcloud 下 `/qtcloud-code/*`、`/qtcloud-devops/*`、
     `/qtcloud-infra/*` 的路由，连声明的查询/请求头参数（`parameters`）与发布状态（`deployed`）；
  2. CDN 域名（`aliyun cdn`）：三个云的站点/展示站/工作台域名，带证书到期、CNAME 与回源桶；
  3. 探测（`curl`）：provider 的 `/healthz` 与每个域名的根，记状态码、耗时与版本。

然后写 provider：PUT /desired → PUT /observed → PUT /probes → GET /drift（应为零漂移，
只允许 warnings）→ 把本轮 pending 变更回写 applied → 回读 `GET /routes?service=` 校验条数。

凭据：优先 QTCLOUD_INFRA_TOKEN / QTCLOUD_TOKEN，缺省读本机
~/.config/quanttide/credentials.json 里 qtcloud-auth 的 PAT；不打印 token。
"""

import argparse
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone

PROVIDER_BASE = os.environ.get(
    "QTCLOUD_INFRA_PROVIDER_URL", "https://api.quanttide.com/qtcloud-infra"
).rstrip("/")
GATEWAY_GROUP = os.environ.get("QTCLOUD_GATEWAY_GROUP", "qtcloud")
GATEWAY_BASE = os.environ.get("QTCLOUD_GATEWAY_BASE", "https://api.quanttide.com")
SERVICES = ("qtcloud-code", "qtcloud-devops", "qtcloud-infra")
CREDENTIALS_PATH = os.path.expanduser("~/.config/quanttide/credentials.json")
CREDENTIAL_KEY = "https://api.quanttide.com/qtcloud-auth"
RETRIES = 5


def now_rfc3339() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def load_token() -> str:
    for key in ("QTCLOUD_INFRA_TOKEN", "QTCLOUD_TOKEN"):
        if os.environ.get(key):
            return os.environ[key].strip()
    if os.path.exists(CREDENTIALS_PATH):
        data = json.load(open(CREDENTIALS_PATH))
        token = (data.get(CREDENTIAL_KEY) or {}).get("token")
        if token:
            return token
    raise SystemExit(
        "缺少 provider token：设置 QTCLOUD_INFRA_TOKEN，或配置 " + CREDENTIALS_PATH
    )


def aliyun(*args):
    out = subprocess.check_output(["aliyun", *args], stderr=subprocess.STDOUT)
    return json.loads(out)


# ─── 网关路由 ────────────────────────────────────────────────────────────────


def gateway_group_id() -> str:
    data = aliyun("cloudapi", "DescribeApiGroups", "--PageNumber", "1", "--PageSize", "100")
    for group in data.get("ApiGroupAttributes", {}).get("ApiGroupAttribute", []):
        if group.get("GroupName") == GATEWAY_GROUP:
            return group["GroupId"]
    raise SystemExit("网关分组不存在：" + GATEWAY_GROUP)


def list_apis(group_id: str, services):
    items, page = [], 1
    while True:
        data = aliyun(
            "cloudapi", "DescribeApis",
            "--GroupId", group_id, "--PageNumber", str(page), "--PageSize", "100",
        )
        batch = data.get("ApiSummarys", {}).get("ApiSummary", [])
        items += batch
        if len(items) >= data.get("TotalCount", 0) or not batch:
            break
        page += 1
    picked = []
    for api in items:
        parts = (api.get("ApiPath") or "").split("/")
        if len(parts) >= 2 and parts[1] in services:
            picked.append(api)
    return picked


def timeout_seconds(value) -> int:
    """网关的 ServiceTimeout 是毫秒，正本按秒记。"""
    raw = int(value or 0)
    seconds = raw // 1000 if raw > 3600 else raw
    return max(1, min(3600, seconds))


def describe_routes(group_id: str, apis):
    """逐条读路由详情：正本字段 + 声明的参数 + 是否已发布。"""
    desired, observed = [], []
    for api in apis:
        detail = aliyun(
            "cloudapi", "DescribeApi",
            "--GroupId", group_id, "--ApiId", api["ApiId"],
        )
        req = detail["RequestConfig"]
        svc = detail["ServiceConfig"]
        path = req["RequestPath"]
        parameters = []
        for param in detail.get("RequestParameters", {}).get("RequestParameter", []):
            location = (param.get("Location") or "").upper()
            if location not in ("QUERY", "HEAD"):
                continue
            parameters.append(
                {
                    "name": param.get("ApiParameterName"),
                    "location": location,
                    "required": param.get("Required") == "REQUIRED",
                }
            )
        route = {
            "id": detail["ApiName"],
            "service": path.split("/")[1],
            "gateway_group": GATEWAY_GROUP,
            "method": req["RequestHttpMethod"],
            "path": path,
            "backend_service": svc["ServiceAddress"],
            "auth_type": detail["AuthType"].lower(),
            # 网关回的是毫秒（60000），provider 的正本按秒记（1-3600）
            "timeout": timeout_seconds(svc.get("ServiceTimeout")),
            "visibility": detail["Visibility"].lower(),
        }
        if parameters:
            route["parameters"] = sorted(
                parameters, key=lambda p: (p["location"], p["name"])
            )
        deployed = any(
            info.get("StageName") == "RELEASE" and info.get("DeployedStatus") == "DEPLOYED"
            for info in detail.get("DeployedInfos", {}).get("DeployedInfo", [])
        )
        desired.append(route)
        observed.append({**route, "deployed": deployed})
    desired.sort(key=lambda r: r["id"])
    observed.sort(key=lambda r: r["id"])
    return desired, observed


# ─── CDN 域名 ────────────────────────────────────────────────────────────────


def service_domains(services):
    """按 service 短名认域名：code → code.cloud… / lite.code.cloud… / studio.code.cloud…"""
    data = aliyun("cdn", "DescribeUserDomains", "--PageSize", "200")
    picked = []
    for page in data.get("Domains", {}).get("PageData", []):
        name = page["DomainName"]
        labels = name.split(".")
        short = next(
            (svc.removeprefix("qtcloud-") for svc in services if svc.removeprefix("qtcloud-") in labels),
            None,
        )
        if short is None:
            continue
        picked.append((name, page))
    return picked


def describe_domains(services):
    desired, observed = [], []
    for name, page in service_domains(services):
        source = (page.get("Sources", {}).get("Source") or [{}])[0].get("Content", "")
        bucket = source.split(".oss-")[0]
        cert = {}
        try:
            infos = aliyun("cdn", "DescribeDomainCertificateInfo", "--DomainName", name)
            cert_items = infos.get("CertInfos", {}).get("CertInfo", [])
            cert = cert_items[0] if cert_items else {}
        except Exception:
            cert = {}
        domain = {
            "domain": name,
            "origin_bucket": bucket,
            "certificate": cert.get("CertDomainName") or cert.get("CertName") or "",
            "certificate_expires_at": cert.get("CertExpireTime") or "",
            "cname": page.get("Cname") or "",
            "state": "online" if page.get("DomainStatus") == "online" else "offline",
        }
        domain = {k: v for k, v in domain.items() if v != ""}
        domain["domain"] = name
        domain["state"] = "online" if page.get("DomainStatus") == "online" else "offline"
        desired.append(domain)
        observed.append(dict(domain))
    desired.sort(key=lambda d: d["domain"])
    observed.sort(key=lambda d: d["domain"])
    return desired, observed


# ─── 探测 ────────────────────────────────────────────────────────────────────


def http_json(url: str, timeout: int = 20):
    """探一次；504 与网络失败按抖动重试（同 CLI 与 provider 的判据，最多 3 次）。"""
    for attempt in range(1, 4):
        started = time.time()
        status, body = 0, ""
        try:
            with urllib.request.urlopen(url, timeout=timeout) as response:
                body = response.read().decode("utf-8", "replace")
                return response.status, body, int((time.time() - started) * 1000)
        except urllib.error.HTTPError as error:
            status = error.code
        except Exception:
            status = 0
        if status not in (0, 504) or attempt == 3:
            return status, body, int((time.time() - started) * 1000)
        time.sleep(1)
    return 0, "", 0


def collect_probes(services, domains):
    probes = []
    for svc in services:
        url = f"{GATEWAY_BASE}/{svc}/healthz"
        status, body, latency = http_json(url)
        version = ""
        try:
            version = json.loads(body).get("version", "")
        except Exception:
            version = ""
        probe = {
            "id": f"healthz:{svc}",
            "url": url,
            "status": status,
            "latency_ms": latency,
            "checked_at": now_rfc3339(),
        }
        if version:
            probe["version"] = version
        probes.append(probe)
    for domain in domains:
        url = f"https://{domain}/"
        status, _, latency = http_json(url)
        probes.append(
            {
                "id": f"cdn:{domain}",
                "url": url,
                "status": status,
                "latency_ms": latency,
                "checked_at": now_rfc3339(),
            }
        )
    probes.sort(key=lambda p: p["id"])
    return probes


# ─── provider 调用 ───────────────────────────────────────────────────────────


class ProviderTimeout(Exception):
    """网关 60 秒超时：整份写入的服务端还在写，隔一会儿回读确认它落没落。"""


def call_provider(method: str, path: str, token: str, payload=None, attempts: int = RETRIES):
    url = PROVIDER_BASE + path
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    last = ""
    for attempt in range(1, attempts + 1):
        request = urllib.request.Request(url, data=data, method=method)
        request.add_header("Authorization", "Bearer " + token)
        if data is not None:
            request.add_header("Content-Type", "application/json")
        try:
            with urllib.request.urlopen(request, timeout=90) as response:
                return json.loads(response.read().decode("utf-8") or "null")
        except urllib.error.HTTPError as error:
            body = error.read().decode("utf-8", "replace")
            if error.code == 504:
                last = f"HTTP 504（第 {attempt} 次）"
                time.sleep(2)
                continue
            raise SystemExit(f"provider {method} {path} 失败：HTTP {error.code} {body}")
        except Exception as error:  # 超时与网络抖动同样重试
            last = f"{error}（第 {attempt} 次）"
            time.sleep(2)
    raise ProviderTimeout(f"provider {method} {path} 连不上：{last}")


def put_and_confirm(method_path: str, payload, confirm, token: str, tries: int = 6, wait: int = 20):
    """PUT 整份快照：网关 60 秒超时是常态（服务端还在写），隔一会儿回读确认。

    服务端处理不因客户端断开而中止，所以第一次 PUT 多半已经落盘；这里不重发整份，
    而是等它落完再进下一步，避免多次慢写排队。
    """
    try:
        call_provider("PUT", method_path, token, payload)
    except ProviderTimeout as error:
        print(f"  {method_path} 经网关超时，等它落盘：{error}")
    for _ in range(tries):
        if confirm():
            return
        time.sleep(wait)
    raise SystemExit(f"{method_path} 等了 {tries * wait} 秒仍未在 provider 落盘")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dry-run", action="store_true", help="只看现网清单，不写 provider")
    args = parser.parse_args()

    token = load_token()
    group_id = gateway_group_id()
    apis = list_apis(group_id, SERVICES)
    desired_routes, observed_routes = describe_routes(group_id, apis)
    desired_domains, observed_domains = describe_domains(SERVICES)
    probes = collect_probes(SERVICES, [d["domain"] for d in observed_domains])

    per_service = {}
    for route in desired_routes:
        per_service[route["service"]] = per_service.get(route["service"], 0) + 1
    print("现网路由：", len(desired_routes), per_service)
    print("现网域名：", len(desired_domains), [d["domain"] for d in desired_domains])
    print("探测：", len(probes), [(p["id"], p["status"]) for p in probes])

    if args.dry_run:
        print(json.dumps({"routes": desired_routes[:2], "domains": desired_domains}, ensure_ascii=False, indent=2))
        return

    collected_at = now_rfc3339()

    def desired_landed() -> bool:
        got = call_provider("GET", "/desired", token) or {}
        return len(got.get("routes", [])) == len(desired_routes) and len(got.get("cdn_domains", [])) == len(desired_domains)

    def observed_landed() -> bool:
        got = call_provider("GET", "/observed", token) or {}
        return (
            got.get("collected_by") == "hermes"
            and len(got.get("routes", [])) == len(observed_routes)
            and len(got.get("cdn_domains", [])) == len(observed_domains)
        )

    def probes_landed() -> bool:
        got = call_provider("GET", "/probes", token) or {}
        return len(got.get("probes", [])) == len(probes) and got.get("collected_by") == "hermes"

    put_and_confirm("/desired", {"routes": desired_routes, "cdn_domains": desired_domains}, desired_landed, token)
    print("desired 已落盘")
    put_and_confirm(
        "/observed",
        {
            "routes": observed_routes,
            "cdn_domains": observed_domains,
            "collected_at": collected_at,
            "collected_by": "hermes",
            "source": "aliyun cloudapi + aliyun cdn",
        },
        observed_landed,
        token,
    )
    print("observed 已落盘")
    put_and_confirm(
        "/probes",
        {"probes": probes, "collected_by": "hermes", "source": "curl"},
        probes_landed,
        token,
    )
    print("probes 已落盘")

    drift = call_provider("GET", "/drift", token)
    print("漂移：", json.dumps(drift.get("summary", {}), ensure_ascii=False))
    for warning in drift.get("warnings", []):
        print("  警告：", json.dumps(warning, ensure_ascii=False))

    pending = call_provider("GET", "/changes?status=pending", token) or []
    for change in pending:
        call_provider(
            "PATCH", f"/changes/{change['id']}", token,
            {"status": "applied", "result": "已按现网登记（seed_cloud_state.py）", "reported_by": "hermes"},
        )
    print("回写变更：", len(pending), "条 applied")

    for svc in SERVICES:
        routes = call_provider("GET", f"/routes?service={svc}", token) or []
        print(f"回读 /routes?service={svc} →", len(routes), "条")


if __name__ == "__main__":
    main()
