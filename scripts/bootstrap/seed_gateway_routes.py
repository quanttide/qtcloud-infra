#!/usr/bin/env python3
"""自举实验：把现网网关的 qtcloud-infra / qtcloud-devops 路由纳管进 qtcloud-infra provider。

流程（provider 不调阿里云；本脚本是实验期的网关读写胶水）：

  1. 用 aliyun cloudapi 读网关组 qtcloud 下 /qtcloud-infra/* 与 /qtcloud-devops/* 的现网路由；
  2. 构造 desired / observed 两份路由清单（observed 带 deployed）；
  3. 认证调 qtcloud-infra provider：PUT /desired → PUT /observed → GET /drift 必须为 0；
  4. 把本轮产生的 pending 变更回写执行结果（applied）；
  5. 回读 GET /routes?service= 校验跨仓路由单一来源。

只纳管正本计划里的字段（网关分组 / 方法 / 路径 / 后端服务 / 鉴权 / 超时 / 可见性）；
网关的查询参数映射（如 /changes 的 status / kind / resource）不在当前 Route 模型内，
脚本不改网关配置，只把现网配置纳管为 provider 的 desired / observed。

凭据：优先 QTCLOUD_INFRA_TOKEN / QTCLOUD_TOKEN，缺省读本机
~/.config/quanttide/credentials.json 里 qtcloud-auth 的 PAT；不打印 token。
"""

import argparse
import collections
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request

PROVIDER_BASE = os.environ.get(
    "QTCLOUD_INFRA_PROVIDER_URL", "https://api.quanttide.com/qtcloud-infra"
).rstrip("/")
GROUP_NAME = os.environ.get("QTCLOUD_GATEWAY_GROUP", "qtcloud")
DEFAULT_SERVICES = ("qtcloud-infra", "qtcloud-devops")
CREDENTIALS_PATH = os.path.expanduser("~/.config/quanttide/credentials.json")
CREDENTIAL_KEY = "https://api.quanttide.com/qtcloud-auth"


def load_token():
    for key in ("QTCLOUD_INFRA_TOKEN", "QTCLOUD_TOKEN"):
        if os.environ.get(key):
            return os.environ[key].strip()
    if os.path.exists(CREDENTIALS_PATH):
        data = json.load(open(CREDENTIALS_PATH))
        token = (data.get(CREDENTIAL_KEY) or {}).get("token")
        if token:
            return token
    raise SystemExit(
        "缺少 provider token：设置 QTCLOUD_INFRA_TOKEN，或配置 "
        "~/.config/quanttide/credentials.json"
    )


def aliyun(*args):
    out = subprocess.check_output(
        ["aliyun", "cloudapi", *args], stderr=subprocess.STDOUT
    )
    return json.loads(out)


def gateway_group_id():
    data = aliyun("DescribeApiGroups", "--PageNumber", "1", "--PageSize", "100")
    for g in data.get("ApiGroupAttributes", {}).get("ApiGroupAttribute", []):
        if g.get("GroupName") == GROUP_NAME:
            return g["GroupId"]
    raise SystemExit(f"网关分组不存在：{GROUP_NAME}")


def list_gateway_apis(gid, services):
    items = []
    page = 1
    while True:
        data = aliyun(
            "DescribeApis", "--GroupId", gid, "--PageNumber", str(page), "--PageSize", "100"
        )
        batch = data.get("ApiSummarys", {}).get("ApiSummary", [])
        items += batch
        total = data.get("TotalCount", 0)
        if len(items) >= total or not batch:
            break
        page += 1
    selected = []
    for api in items:
        parts = (api.get("ApiPath") or "").split("/")
        if len(parts) >= 2 and parts[1] in services:
            selected.append(api)
    return selected


def build_routes(gid, selected):
    desired, observed = [], []
    for api in selected:
        detail = aliyun("DescribeApi", "--GroupId", gid, "--ApiId", api["ApiId"])
        req = detail["RequestConfig"]
        svc = detail["ServiceConfig"]
        path = req["RequestPath"]
        service = path.split("/")[1]
        route = {
            "id": detail["ApiName"],
            "service": service,
            "gateway_group": GROUP_NAME,
            "method": req["RequestHttpMethod"],
            "path": path,
            "backend_service": svc["ServiceAddress"],
            "auth_type": detail["AuthType"].lower(),
            "timeout": int(svc["ServiceTimeout"]),
            "visibility": detail["Visibility"].lower(),
        }
        deployed = any(
            info.get("StageName") == "RELEASE"
            and info.get("DeployedStatus") == "DEPLOYED"
            for info in detail.get("DeployedInfos", {}).get("DeployedInfo", [])
        )
        desired.append(route)
        observed.append({**route, "deployed": deployed})
    desired.sort(key=lambda r: r["id"])
    observed.sort(key=lambda r: r["id"])
    return desired, observed


def provider_call(method, path, token, body=None, retries=5):
    data = json.dumps(body).encode() if body is not None else None
    last = None
    for attempt in range(1, retries + 1):
        request = urllib.request.Request(
            PROVIDER_BASE + path,
            data=data,
            method=method,
            headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
        )
        try:
            with urllib.request.urlopen(request, timeout=90) as resp:
                raw = resp.read()
                return resp.status, json.loads(raw) if raw else None
        except urllib.error.HTTPError as exc:
            raw = exc.read()
            try:
                payload = json.loads(raw)
            except Exception:
                payload = raw.decode(errors="replace")
            if exc.code < 500:
                return exc.code, payload
            last = (exc.code, payload)
        except Exception as exc:  # 网络抖动 / 冷启动 504
            last = (0, str(exc))
        if attempt < retries:
            time.sleep(1.5 * attempt)
    return last


def get_existing_domains(path, token):
    status, body = provider_call("GET", path, token)
    if status == 404:
        return []
    if status != 200:
        raise SystemExit(f"GET {path} 失败：{status} {body}")
    return (body or {}).get("cdn_domains") or []


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--services",
        default=",".join(DEFAULT_SERVICES),
        help="参与自举的 service（逗号分隔，默认 qtcloud-infra,qtcloud-devops）",
    )
    parser.add_argument("--dry-run", action="store_true", help="只读现网并打印清单，不写 provider")
    args = parser.parse_args()
    services = tuple(s.strip() for s in args.services.split(",") if s.strip())

    gid = gateway_group_id()
    selected = list_gateway_apis(gid, services)
    counts = collections.Counter((a.get("ApiPath") or "").split("/")[1] for a in selected)
    print(f"网关现网路由：{len(selected)} 条 {dict(counts)}")
    if not selected:
        raise SystemExit("没有匹配的网关路由")

    desired, observed = build_routes(gid, selected)
    if args.dry_run:
        print(json.dumps(desired[:3], ensure_ascii=False, indent=2))
        return

    token = load_token()

    cdn_desired = get_existing_domains("/desired", token)
    status, body = provider_call(
        "PUT", "/desired", token, {"routes": desired, "cdn_domains": cdn_desired}
    )
    if status != 200:
        raise SystemExit(f"PUT /desired 失败：{status} {body}")
    print(f"PUT /desired：{len(body.get('routes', []))} 条路由，updated_at={body.get('updated_at')}")

    cdn_observed = get_existing_domains("/observed", token)
    status, body = provider_call(
        "PUT", "/observed", token, {"routes": observed, "cdn_domains": cdn_observed}
    )
    if status != 200:
        raise SystemExit(f"PUT /observed 失败：{status} {body}")
    print(f"PUT /observed：{len(body.get('routes', []))} 条路由，observed_at={body.get('observed_at')}")

    status, drift = provider_call("GET", "/drift", token)
    if status != 200:
        raise SystemExit(f"GET /drift 失败：{status} {drift}")
    summary = (drift or {}).get("summary", {})
    print(f"GET /drift：summary={summary}")
    if summary.get("routes", 0) != 0:
        raise SystemExit(f"drift 非零：{json.dumps(drift, ensure_ascii=False)[:500]}")

    route_ids = {r["id"] for r in desired}
    status, pending = provider_call("GET", "/changes?status=pending&kind=gateway_route", token)
    if status != 200:
        raise SystemExit(f"GET /changes 失败：{status} {pending}")
    applied = 0
    for ch in pending or []:
        if ch.get("resource_id") not in route_ids:
            continue
        code, resp = provider_call(
            "PATCH",
            f"/changes/{ch['id']}",
            token,
            {
                "status": "applied",
                "result": "bootstrap: 现网网关已存在本条路由，自举纳管",
                "reported_by": "bootstrap",
            },
        )
        if code != 200:
            raise SystemExit(f"PATCH /changes/{ch['id']} 失败：{code} {resp}")
        applied += 1
    print(f"PATCH /changes：applied {applied} 条")

    for service in services:
        status, routes = provider_call("GET", f"/routes?service={service}", token)
        if status != 200:
            raise SystemExit(f"GET /routes?service={service} 失败：{status} {routes}")
        got = len(routes or [])
        print(f"GET /routes?service={service}：{got} 条")
        if got != counts[service]:
            raise SystemExit(f"{service} 路由数不一致：provider={got} 网关={counts[service]}")

    print("自举纳管完成：desired == observed == 现网网关，drift=0")


if __name__ == "__main__":
    sys.exit(main())
