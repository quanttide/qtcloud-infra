# qtcloud-infra 基础设施（Terraform）

管理量潮基础设施云的云上资源：

| 端位 | 资源 | 入口 | 发布触发 |
|------|------|------|----------|
| provider（服务端） | FC 3.0 函数 `qtcloud-infra-provider`（`custom-container` + ACR 镜像） | API 网关 `https://api.quanttide.com/qtcloud-infra`（直连 HTTP 触发器 `terraform output provider_http_url`） | `provider/**` tag |

## provider（FC 容器）

按其它 app 的惯例走 ACR 镜像 + FC custom-container，流程见
`.github/workflows/deploy-provider.yml`：

```text
provider/** tag
  → go vet + go test + tag/version/CHANGELOG 对齐
  → docker build 推送 ACR（<版本>-<短 commit> 不可变 tag）
  → terraform apply -target=alicloud_fcv3_function.provider -target=alicloud_fcv3_trigger.http
  → 回读 HTTP 触发器 /healthz
```

- 前置：ACR 个人版仓库 `quanttide/qtcloud-infra-provider` 由主账号在控制台创建（PUBLIC，FC 免凭证直拉）；流水线只推镜像不建仓。
- FC 侧 `custom_container_config` 指向 ACR 镜像并监听 8080；
  环境变量：`QTCLOUD_INFRA_ADDR=:8080`、`QTCLOUD_INFRA_STORAGE_DRIVER=oss`、
  `QTCLOUD_INFRA_STORAGE_PATH=qtcloud-infra-provider`、`QTCLOUD_INFRA_API_BASE_URL=https://api.quanttide.com`
  及 `QTCLOUD_OSS_*`（凭证由 secrets 经 `TF_VAR_*` 注入，会明文落入 tfstate）。
- provider 桶 `qtcloud-infra-provider` 只存运行时数据（desired / observed / changes），代码走 ACR 不进数据桶。
- 远程状态与其它资源共用 `qtcloud-infra/terraform.tfstate`；CI apply 只带 provider 的 `-target`。

## API 网关

provider 对外统一走系统级 API 网关 `https://api.quanttide.com/qtcloud-infra`
（网关组 `qtcloud` 的 `/qtcloud-infra/*` 前缀转发到 provider 根路径；路由按「方法 + 路径」逐条登记，
网关默认丢弃未声明的 Header 与 query）。登记与发布由本仓 `scripts/api-gateway/deploy.sh` 幂等完成：

```bash
export ALIYUN_ACCESS_KEY_ID=... ALIYUN_ACCESS_KEY_SECRET=...
QTCLOUD_INFRA_FC=<terraform output provider_http_url> bash scripts/api-gateway/deploy.sh
```

- 脚本建缺失 / 全量改漂移 / 发布到 `RELEASE`，透传 `Authorization` 头与
  `service`（/routes）、`status` / `kind` / `resource`（/changes）查询参数。
- 网关配置不在 terraform state 里，`terraform apply` 不会带上路由；路由清单在 `outputs.tf`
  （`apigateway_domain` / `apigateway_apis`）留审计记录。
- provider 新增或删除路由时同步改脚本，再跑一次即可。

## 远程状态

```bash
terraform init \
  -backend-config="bucket=quanttide-terraform-state" \
  -backend-config="key=qtcloud-infra/terraform.tfstate" \
  -backend-config="region=cn-hangzhou"
```

## 本地执行

```bash
export ALICLOUD_ACCESS_KEY=... ALICLOUD_SECRET_KEY=...
terraform init -backend-config=... # 见上
terraform apply
```
