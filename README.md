# SubKite

**简体中文** · [English](#english)

SubKite 是一套自托管的订阅管理系统。用户可以选购套餐、查看订单、续费和管理订阅。运营人员可以管理用户与套餐，跟踪订单交付进度，并通过审计日志核对变更。

> **项目状态**　当前版本用于开发与评估。付款和服务交付均为模拟流程，不会实际扣款或开通外部服务。请使用测试数据，并将演示环境限制在受信任的网络内。

## 核心功能

| 模块 | 功能 |
| --- | --- |
| 用户中心 | 邮箱注册与登录、订单查询、订阅额度与有效期、下载链接签发与重置 |
| 套餐与订单 | 多套餐选购、续费、流量加购、取消待付款订单、模拟支付 |
| 运营后台 | 运营总览、用户禁用与恢复、套餐编辑与上下架、订阅暂停与恢复、审计查询 |
| 交付管理 | 异步执行、进度跟踪、失败重试与人工补单 |

下单时，系统保存当时的价格、期限和额度。套餐调整不影响已生成的订单。付款确认和交付任务在同一笔数据库事务中提交。重复的付款通知或交付重试不会重复增加订阅权益。

## 部署方式

SubKite 使用 Go 提供 API 和后台任务，使用 React 与 TypeScript 构建前端。Caddy 托管静态资源，并将 API 请求转发给应用。两种数据库模式提供相同的业务功能。

| 数据库 | 适用场景 | Compose 服务 |
| --- | --- | --- |
| SQLite | 单机评估和轻量部署 | `app`、`web` |
| PostgreSQL | 需要独立数据库服务或较高写入并发的环境 | `app`、`web`、`postgres` |

应用在启动时检查并应用业务表和任务队列的迁移。迁移失败时，应用会停止启动。升级前请备份数据。切换数据库模式不会自动转移已有数据。

## 快速开始

以下步骤使用 Docker Compose v2、POSIX shell 和 OpenSSL 启动 SQLite 演示。在仓库根目录执行命令。首次运行会在缺少 `.env` 时创建该文件。若文件已存在，请确认其中的 `SUBKITE_PAYMENT_KEY` 是由 32 个随机字节编码而成的 64 位十六进制字符串。

```sh
if [ ! -e .env ]; then
  (umask 077 && printf 'SUBKITE_PAYMENT_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
fi
docker compose -f compose.sqlite.yaml build app web
docker compose -f compose.sqlite.yaml up -d --wait
docker compose -f compose.sqlite.yaml ps
```

通过 `ps` 输出中 `web` 服务发布的地址访问网站。注册测试账号后，可以选购套餐并完成模拟支付，在「我的订阅」中查看交付结果。管理员需单独初始化。

PostgreSQL 配置、管理员初始化和升级维护步骤见[部署指南](deploy/README.md)。请将环境配置、凭据和数据库文件保存在版本控制之外。

## 开发与贡献

- [项目需求](docs/01-项目需求.md)和[架构设计](docs/02-概要设计.md)说明功能范围与模块职责。
- [交易与订阅设计](docs/03-交易与订阅设计.md)说明订单、付款与交付的状态变化。
- [OpenAPI 规范](api/openapi.yaml)定义前后端共用的接口。
- [开发与测试指南](docs/07-本机开发与验证.md)和[编码代理指南](AGENTS.md)说明构建、代码生成与验证流程。

提交变更时，请说明解决的问题、验证方法以及对已有数据的影响。缺陷报告请使用可复现的示例和脱敏日志。

## 许可

SubKite 采用源码可用许可 [AGPLNC-1.0](LICENSE)（PerryLink 版，2026-12-21 修订）。第 18 条禁止通过 Claude、Claude Code 及条款所列其他受限服务处理本项目材料，准备贡献时同样适用。完整条款和第三方归属见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。

---

## English

[简体中文](#subkite) · **English**

SubKite is a self-hosted subscription management system. Customers can choose plans, review orders, renew subscriptions, and manage access. Operators can manage accounts and plans, track fulfillment, and review changes in the audit log.

> **Project status**　This release is intended for development and evaluation. It simulates payments and fulfillment. It does not collect funds or activate external services. Use test data and keep the demo on a trusted network.

### Features

| Area | Capabilities |
| --- | --- |
| Customer portal | Email registration and sign-in, order history, subscription allowances and expiration dates, download link issuance and rotation |
| Plans and orders | Plan selection, renewals, data top-ups, cancellation of unpaid orders, simulated checkout |
| Administration | Dashboard, account suspension and reactivation, plan editing and publication, subscription controls, audit log |
| Fulfillment | Background processing, progress tracking, automatic retries, and manual recovery |

Each order records the price, term, and allowance at checkout. Later plan changes leave existing orders intact. Payment confirmation and the fulfillment job commit in one database transaction. Duplicate payment notifications and retries do not grant the same entitlement twice.

### Deployment

Go runs the API and background jobs. React and TypeScript power the web interface. Caddy serves the static assets and forwards API requests. Both database options support the same application features.

| Database | Recommended use | Compose services |
| --- | --- | --- |
| SQLite | Single-host evaluation and lightweight deployments | `app`, `web` |
| PostgreSQL | Deployments that need a separate database server or more concurrent writes | `app`, `web`, `postgres` |

The application checks and applies schema and job queue migrations at startup. A migration failure stops startup. Back up your data before upgrading. Switching database engines does not transfer existing records.

### Quick start

Use Docker Compose v2, a POSIX shell, and OpenSSL to start the SQLite demo. Run these commands from the repository root. They create `.env` only if it is missing. If the file already exists, make sure `SUBKITE_PAYMENT_KEY` contains 32 random bytes encoded as 64 hexadecimal characters.

```sh
if [ ! -e .env ]; then
  (umask 077 && printf 'SUBKITE_PAYMENT_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
fi
docker compose -f compose.sqlite.yaml build app web
docker compose -f compose.sqlite.yaml up -d --wait
docker compose -f compose.sqlite.yaml ps
```

Open the address published by the `web` service in the `ps` output. Register a test account, select a plan, complete the simulated checkout, and review the result under **我的订阅** (My subscriptions). Administrator accounts require separate initialization.

See the [deployment guide](deploy/README.md) for PostgreSQL configuration, administrator setup, and upgrades. Keep environment files, credentials, and databases out of version control.

### Development and contributions

- [Requirements](docs/01-项目需求.md) and [architecture](docs/02-概要设计.md) describe the scope and responsibilities of each module.
- [Order and subscription design](docs/03-交易与订阅设计.md) covers payment and fulfillment state transitions.
- The [OpenAPI specification](api/openapi.yaml) defines the shared API contract.
- The [development and testing guide](docs/07-本机开发与验证.md) and [coding agent guide](AGENTS.md) cover builds, code generation, and verification.

The detailed guides are in Chinese. When contributing, explain the problem, how you tested the change, and any impact on existing data. Use reproducible examples and redacted logs in bug reports.

### License

SubKite is distributed under the source-available [AGPLNC-1.0](LICENSE) license (PerryLink edition, revised 2026-12-21). Section 18 prohibits processing project materials with Claude, Claude Code, or other excluded services, including when preparing contributions. See [LICENSE](LICENSE) and [NOTICE](NOTICE) for the full terms and third-party attributions.

Copyright © 2026 zhenmakes
