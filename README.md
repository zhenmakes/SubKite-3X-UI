# SubKite

**简体中文** · [English](#english)

SubKite 是一套自托管的订阅管理系统。用户可以选购套餐、查看订单、续费和管理订阅。运营人员可以管理用户与套餐，跟踪订单交付进度，并通过审计日志核对变更。

> **项目状态**　当前版本用于开发与评估。[PayKoi](https://github.com/zhenmakes/paykoi) 的支付渠道默认停用，支付宝和 Stripe 支持[沙箱与正式环境](deploy/README.md#支付环境)，[EPUSDT](deploy/README.md#epusdt) 仅支持正式收款。**正式付款会真实扣款。** 套餐默认交付本地直连样例。启用 [3X-UI 自动交付](deploy/README.md#主控自动交付)的套餐在正式入账或管理员确认赠送后创建客户端。尚未完成真实商户与节点联合验证。

## 选择入口

| Compose 默认入口 | 可登录账号 | 主要操作 |
| --- | --- | --- |
| [用户中心](http://localhost:8080/) `8080` | 普通用户、客服 | 注册、购买、管理本人订阅、查看通知、提交工单 |
| [管理后台](http://localhost:9090/) `9090` | 管理员、客服 | 首次安装、运营管理。客服仅可处理工单和查看关联进度 |

两端各自登录。客服可用同一账号分别登录两个入口，在用户中心办理个人业务，在后台处理工单。查看会话、退出登录和撤销其他设备仅影响当前端。改密会撤销两端的全部旧会话，并在当前端重新登录。

## 核心功能

| 模块 | 功能 |
| --- | --- |
| 用户中心 | 邮箱注册与登录、订单查询、订阅额度与有效期、下载链接签发、重置与撤销 |
| 账号安全 | 可选的注册邮箱验证和邮箱找回密码、修改密码、查看有效会话、退出单台设备或其他所有设备 |
| 通知 | 查看赠送、付款、交付、订阅状态和下载链接变更，筛选未读，单条或批量标记已读，按类别设置站内信与邮件 |
| 套餐与订单 | 比较固定天数与周期套餐、选择购买期限、续费、流量加购、取消待处理订单、管理员赠送权益、订单进度时间线 |
| 工单中心 | 提交问题、关联本人订单或订阅，查看回复和结单记录。客服与管理员可筛选、回复、关闭工单并查看关联业务进度 |
| 模拟用量 | 按线路核对累计计数，显示共享额度、可信采集时间和异常提示。额度用尽时停止订阅下载 |
| 付款核对 | 按订单和状态筛选异常回执，逐笔核对并登记退回结果，保留原有订阅权益 |
| [退款与补偿](deploy/README.md#退款与补偿) | 未使用且没有后续权益变更的支付宝新购订单可申请全额退款。管理员审核后，后台核实原交易和退款结果。已交付订单可按条件补时或补流量 |
| [自动查单](deploy/README.md#支付自动查单) | 用户关闭收银台后，后台仍会向支付宝或 Stripe 核实付款。管理员可查看进度并筛选需人工核实的订单 |
| 支付渠道 | 支付宝支持电脑网站、手机网站和扫码支付，Stripe 支持托管收银台一次性付款。EPUSDT 支持人民币计价、TRON 网络 USDT 付款，仅通过验签并匹配原单的通知入账。沙箱流水不计入实收 |
| 运营后台 | 运营总览、客服授权、用户禁用与恢复、套餐编辑与上下架、订阅暂停与恢复、按操作类型和日期查询审计历史 |
| 系统设置 | 站点名称与 Logo、自助注册开关、暂停与恢复下单、SMTP 测试邮件、邮件模板与发送记录 |
| 面板管理 | 登记多个 3X-UI 主控，手动测试连接、同步远程节点和入站，查看本地快照 |
| 线路管理 | 维护线路，可从已同步的清单选择入站。每个套餐可选择 1 至 16 条线路并调整顺序 |
| 3X-UI 交付 | 可按套餐启用自动交付。同一主控的多个 VLESS 入站共享一个客户端和额度。支持用量同步、暂停与恢复、Mihomo 和通用 Base64 下载 |
| 交付管理 | 逐条跟踪交付进度、失败重试与人工补单 |

新购订单保存下单时的价格、期限、额度和线路顺序。即使运营人员后来调整了套餐，已有订单仍按原约定交付，续费和加购流量也沿用原订阅的线路。赠送原因、权益变更、站内通知和交付任务在同一笔数据库事务中提交。重复确认和交付重试不会重复增加权益。赠送不产生付款流水，历史模拟订单不计入实收。

## 账号邮件

注册邮箱验证码和邮箱找回密码默认均关闭。管理员可在[系统设置](deploy/README.md#账号邮件)保存 SMTP 配置，先向自己的邮箱发送测试邮件，再按需分别开启。验证码为 6 位数字，10 分钟内有效。普通用户和客服通过用户中心找回密码。重置成功后，两端旧会话失效，须重新登录。管理员和已禁用账号无法通过此入口重置密码。

## 通知偏好

在用户中心的「通知偏好」中，可以为订阅到期、流量用量、工单回复或关闭、付款入账、交付完成分别选择站内信和邮件。默认只发站内信。站点启用 SMTP 并验证本人邮箱后，用户可按需开启邮件。停用 SMTP 会保留已有偏好。账号安全和异常通知仍通过站内信送达。

订阅到期前 7 天、3 天、1 天各提醒一次。本期流量达到 80%、90% 和 100% 时提醒，一次跨过多个阈值只提示最高一档。内置后台任务负责[检查与投递](deploy/README.md#通知偏好)，无需增加容器。目前仅使用本地隔离邮件服务完成验证。

## 套餐与流量

每笔购买和续费均为一次性交易，系统不会自动扣款。管理员创建套餐时选择计费方式，保存后不能切换。

| 计费方式 | 流量额度 | 有效期内续费 |
| --- | --- | --- |
| 固定天数 | 整个有效期共享一份累计额度。已有套餐沿用此规则 | 从原到期时间延长，并追加所购额度 |
| 周期套餐 | 1、3、6、12 个月可分别设置整期总价，流量每月重置 | 可改选在售期限，从原到期时间延长。保留首次开通的月额度，不提前重置 |

周期套餐按开通时的 UTC 日期和时间每月重置。遇到短月取当月末日，后续月份恢复原日期。未用完的流量（含加购）在下次重置或到期时失效，以先到者为准。详见[套餐配置与重置排查](deploy/README.md#周期套餐与流量重置)。

## 部署方式

SubKite 使用 React 与 TypeScript 分别构建用户中心和管理后台。同一个 Caddy 容器托管两套页面，并将各端的 API 请求分别转发到同一个 Go 进程的两个监听端口。Go 进程同时执行后台任务。两种数据库模式提供相同的业务功能。

| 数据库 | 适用场景 | Compose 服务 |
| --- | --- | --- |
| SQLite（默认） | 单机评估和轻量部署 | `app`、`web` |
| 内置 PostgreSQL | 由 Compose 一同管理数据库 | `app`、`web`、`postgres` |
| 外部 PostgreSQL | 连接已有的专用数据库 | `app`、`web` |

应用启动时自动迁移业务表和任务队列。迁移失败时，应用会停止启动。升级前请备份数据库并保留原应用密钥。如需回退到单入口或仅支持固定线路的旧版，请恢复升级前的备份。切换数据库模式不会自动转移已有数据。

## 快速开始

全新安装默认使用 SQLite，无需预先创建配置文件。安装 Docker 和 Docker Compose v2.20.2 或更高版本后，在仓库根目录执行以下命令。

```sh
docker compose up -d
docker compose ps
```

1. 等待应用就绪，在运行 Docker 的电脑上打开[管理后台](http://localhost:9090/)。
2. 按安装向导创建首位管理员，完成后自动登录后台。已有管理员的数据库会跳过向导。升级后，原管理员需在后台重新登录。
3. 使用预置套餐，或在[线路管理](deploy/README.md#线路管理)中新建模拟线路，再到「套餐管理」中选线并上架。另开[用户中心](http://localhost:8080/)注册普通测试账号，提交订单。在后台「订单管理」核对用户编号和订单号，选择「赠送权益」，填写原因并确认。回到用户中心查看交付进度。
4. 管理员可在[系统设置](deploy/README.md#系统设置)中调整站点信息和注册开关，无需修改 `.env`。
5. 本地交付无需主控。可在[面板管理](deploy/README.md#面板管理)登记 3X-UI 测试主控，手动测试连接或同步资源。查看清单和选择入站使用本地快照。

主控写入默认关闭。`SUBKITE_XUI_DELIVERY_PANEL_ID` 指定[自动交付主控](deploy/README.md#主控自动交付)，需在套餐管理中单独启用。自动交付订单不接受沙箱付款。若只需逐单批准测试赠送，请改用 `SUBKITE_XUI_TEST_PANEL_ID` 指定[隔离测试主控](deploy/README.md#主控测试交付)。两项互斥。清空变量或撤销下载链接都不会停用已导入的客户端。

所有部署方式共用 [compose.yaml](compose.yaml)。用户中心使用 `WEB_PORT`、`WEB_URL`，兼容旧的 `APP_PORT`、`APP_URL`。管理后台单独使用 `ADMIN_PORT`、`ADMIN_URL`，首次安装限制以管理端地址为准。可参考 [.env.example](.env.example) 配置可选的 `.env`。请勿提交实际环境配置、凭据或数据库文件。

**已有部署请先阅读[升级说明](deploy/README.md#升级已有部署)**，确认原数据库和存储卷。PostgreSQL 配置、反向代理和管理员初始化详见[部署指南](deploy/README.md)。

## 开发与贡献

- [更新日志](CHANGELOG.md)记录影响用户和部署的重要变更。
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

SubKite is a self-hosted subscription management system. Customers can compare plans side by side, track order timelines, renew subscriptions, and manage access. Operators can manage accounts and plans, track fulfillment, and review changes in the audit log.

> **Project status**　For development and evaluation. All [PayKoi](https://github.com/zhenmakes/paykoi) channels default to disabled. Alipay and Stripe support [sandbox and live payments](deploy/README.md#支付环境). [EPUSDT](deploy/README.md#epusdt) supports live payments only. **Live payments move real money.** Plans deliver local direct-connection samples by default. Plans with [automatic 3X-UI fulfillment](deploy/README.md#主控自动交付) provision clients after verified live payment or an explicit administrator grant. End-to-end checks with live merchants and nodes are pending.

### Choose a portal

| Default Compose address | Who can sign in | Main tasks |
| --- | --- | --- |
| [Customer portal](http://localhost:8080/) `8080` | Customers and support staff | Register, shop, manage personal subscriptions, read notifications and open tickets |
| [Staff portal](http://localhost:9090/) `9090` | Administrators and support staff | Set up the site and manage operations. Support staff can only handle tickets and check linked service status |

Each portal requires its own sign-in. Support staff can use the same account in both portals for personal purchases and support work. Viewing sessions, signing out and revoking devices affect only the current portal. A password change ends all existing sessions in both portals and signs you back in on the current one.

### Features

| Area | Capabilities |
| --- | --- |
| Customer portal | Email registration and sign-in, order history, subscription allowances and expiration dates, download link issuance, rotation and revocation |
| Account security | Optional email verification at signup and password recovery, password changes, session review and sign-out on other devices |
| Notifications | Follow grants, payments, fulfillment, subscription and download link updates, filter unread messages, mark one or all as read, and choose inbox or email delivery by category |
| Plans and orders | Compare fixed-day and monthly allowance plans, choose a term, renew, buy data top-ups, cancel unpaid orders and grant entitlements |
| Support tickets | Open a ticket about an order or subscription, follow replies and review the resolution. Support staff and administrators can review linked service status, filter, reply to and close tickets |
| Simulated usage | Check cumulative per-line readings against the shared allowance, show the last trusted sample and flag anomalies. Exhausted subscriptions cannot download a configuration |
| Payment review | Review unusual receipts and record completed returns without transferring funds or changing existing entitlements |
| [Refunds and service credits](deploy/README.md#退款与补偿) | Request a full refund for an unused initial Alipay purchase with no later entitlement changes. After approval, the worker verifies the original payment and refund outcome. Administrators can grant extra time or data on eligible fulfilled orders |
| [Automatic payment checks](deploy/README.md#支付自动查单) | The worker checks Alipay and Stripe payments even after the customer closes the checkout page. Administrators can track checks and filter orders that need investigation |
| Payment channels | Use Alipay desktop, mobile web or QR payments, Stripe-hosted Checkout, or EPUSDT for CNY orders paid in USDT on TRON. EPUSDT requires a verified callback matching the original quote. Revenue excludes sandbox transactions |
| Administration | Dashboard, support access controls, account suspension and reactivation, plan editing and publication, subscription controls, searchable audit history by action and date |
| System settings | Site name and logo, registration and ordering controls, SMTP test messages, email templates and delivery history |
| Panel management | Register multiple 3X-UI panels, test connections, manually sync remote nodes and inbounds, and view local snapshots |
| Line management | Manage lines, select inbounds from a synced inventory, and order 1 to 16 lines per plan |
| 3X-UI fulfillment | Enable automatic fulfillment per plan. One client shares an allowance across VLESS inbounds on the same panel. SubKite synchronizes usage and access, and offers Mihomo and Base64 downloads |
| Fulfillment | Track progress for each line, retry failed tasks automatically, and recover orders manually |

Each new purchase records the price, term, allowance, and ordered list of lines at checkout. Later plan changes leave existing orders intact. Renewals and top-ups keep the original subscription’s lines. Each grant commits the reason, entitlement, notification and fulfillment job in one transaction. Retries cannot issue the same entitlement twice. Grants create no payment records. Revenue excludes historical simulated receipts.

### Account email

Email verification at signup and password recovery are both off by default. Save the SMTP configuration in [System settings](deploy/README.md#账号邮件), send a test message to your administrator mailbox, then enable either feature as needed. Six-digit codes expire after 10 minutes. Customers and support staff can reset their passwords in the customer portal. A reset revokes all sessions on both portals and requires a new sign-in. Administrators and disabled accounts cannot use this flow.

### Notification preferences

Customers can choose inbox and email delivery independently for subscription expiry, data usage, staff replies and ticket closures, confirmed payments, and completed orders. Only inbox notifications are on by default. Email requires an enabled SMTP relay and a verified account address. Disabling SMTP preserves existing preferences. Account security and exception notices still go to the inbox.

Expiry reminders are due one week, three days and one day before a subscription ends. Usage alerts trigger at 80%, 90% and 100% of the current allowance. A reading that crosses several thresholds triggers only the highest one. The built-in worker [checks and sends reminders](deploy/README.md#通知偏好) without an additional container. Testing has used an isolated local mail server only.

### Plans and data allowances

Purchases and renewals are one-time transactions. SubKite does not charge customers automatically. Administrators choose the billing model when creating a plan. That choice is permanent.

| Billing model | Data allowance | Renewal before expiry |
| --- | --- | --- |
| Fixed days | One allowance for the entire term. Existing plans keep this model | Extend the current expiry date and add the purchased allowance |
| Monthly allowance | Set a full-term price for each offered term of 1, 3, 6 or 12 months. Data resets monthly | Choose any available term and extend the current expiry date. The original monthly allowance and reset schedule stay the same |

Monthly resets follow the activation day and time in UTC. Shorter months use their last day, then the schedule returns to the original day when possible. Unused data, including top-ups, expires at the next reset or the end of the subscription, whichever comes first. See the [setup and troubleshooting guide](deploy/README.md#周期套餐与流量重置).

### Deployment

The customer and staff portals have separate React and TypeScript builds. A single Caddy container serves both sites and forwards their API requests to separate ports on one Go process. The same process runs background jobs. Both database options support the same application features.

| Database | Recommended use | Compose services |
| --- | --- | --- |
| SQLite (default) | Single-host evaluation and lightweight deployments | `app`, `web` |
| Bundled PostgreSQL | Manage the database with the application in Compose | `app`, `web`, `postgres` |
| External PostgreSQL | Connect to an existing dedicated database | `app`, `web` |

The application checks and applies schema and job queue migrations at startup. A migration failure stops startup. Back up the database and retain the original application key before upgrading. To return to a version with a single portal or fixed lines, restore the pre-upgrade backup. Switching database engines does not transfer existing records.

### Quick start

A fresh installation uses SQLite without a configuration file. With Docker and Docker Compose v2.20.2 or later installed, run the following commands from the repository root.

```sh
docker compose up -d
docker compose ps
```

1. Wait for the application to become healthy, then open the [staff portal](http://localhost:9090/) on the Docker host.
2. Create the first administrator in the setup wizard. The wizard signs you in to the staff portal. Databases with an existing administrator skip this step. After upgrading, existing administrators must sign in again on the staff portal.
3. Use the sample plan or add simulated lines in [Line management](deploy/README.md#线路管理), then select them in the plan editor and publish the plan. Open the [customer portal](http://localhost:8080/) in another tab and register a separate test account to place an order. In the staff portal, verify the customer and order IDs, choose the grant action, enter a reason and confirm. Track fulfillment in the customer portal.
4. Administrators can change the site name, logo, and registration policy in [System settings](deploy/README.md#系统设置) without editing `.env`.
5. Local fulfillment works without a panel. You can add an authorized 3X-UI test panel in [Panel management](deploy/README.md#面板管理) to test the connection or sync resources manually. Viewing the inventory and selecting inbounds use the local snapshot.

Panel writes are disabled by default. Set `SUBKITE_XUI_DELIVERY_PANEL_ID` for [automatic fulfillment](deploy/README.md#主控自动交付) and opt in each plan. Automatic orders cannot use sandbox payments. For individually approved test grants, use `SUBKITE_XUI_TEST_PANEL_ID` with an [isolated test panel](deploy/README.md#主控测试交付). The two settings are mutually exclusive. Clearing either variable or revoking a download link leaves previously imported clients in place.

All deployment options use [compose.yaml](compose.yaml). Set `WEB_PORT` and `WEB_URL` for the customer portal. The legacy names `APP_PORT` and `APP_URL` still work. The staff portal uses `ADMIN_PORT` and `ADMIN_URL`. Its address determines the local access rules for setup. Use [.env.example](.env.example) as a template for an optional `.env` file. Keep environment files, credentials, and databases out of version control.

**For an existing installation, read the [upgrade instructions](deploy/README.md#升级已有部署) first.** Confirm the database and volumes before you start the new version. The [deployment guide](deploy/README.md) covers PostgreSQL, reverse proxies, and administrator setup.

### Development and contributions

- The [changelog](CHANGELOG.md) tracks important changes for users and operators.
- [Requirements](docs/01-项目需求.md) and [architecture](docs/02-概要设计.md) describe the scope and responsibilities of each module.
- [Order and subscription design](docs/03-交易与订阅设计.md) covers payment and fulfillment state transitions.
- The [OpenAPI specification](api/openapi.yaml) defines the shared API contract.
- The [development and testing guide](docs/07-本机开发与验证.md) and [coding agent guide](AGENTS.md) cover builds, code generation, and verification.

The detailed guides are in Chinese. When contributing, explain the problem, how you tested the change, and any impact on existing data. Use reproducible examples and redacted logs in bug reports.

### License

SubKite is distributed under the source-available [AGPLNC-1.0](LICENSE) license (PerryLink edition, revised 2026-12-21). Section 18 prohibits processing project materials with Claude, Claude Code, or other excluded services, including when preparing contributions. See [LICENSE](LICENSE) and [NOTICE](NOTICE) for the full terms and third-party attributions.

Copyright © 2026 zhenmakes
