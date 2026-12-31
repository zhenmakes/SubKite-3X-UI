# SubKite HTTP 契约

[openapi.yaml](openapi.yaml) 在同一份规范中描述用户端和管理端的 JSON 接口。每个路径的 `x-portal` 标注可用入口。浏览器应向当前页面的同源地址请求 API。下载内容和渠道回调有独立的认证方式与报文格式，另见[数据与接口设计](../docs/04-数据与接口设计.md)。

## 入口矩阵

| `x-portal` | Compose 默认地址 | 接口范围 |
| --- | --- | --- |
| `user` | `http://localhost:8080` | `/api/auth/register`、`/api/plans`、`/api/orders`、`/api/subscriptions`、`/api/notifications`、`/api/tickets` 及其子路径 |
| `staff` | `http://localhost:9090` | `/api/setup`、`/api/admin/*` |
| `both` | 分别使用当前端地址 | `/api/site`、`/api/auth/login`、`/api/auth/logout`、`/api/me` 及 `/api/me/*` |

两个 Go 路由器按入口注册路径。请求另一端专属路径返回 404，登录后也不能跨端访问。两端均提供 `GET /healthz`。仅用户端提供 `GET /sub/{token}` 下载。原模拟付款、模拟回执与测试审批接口均已移除。

用户端允许普通用户和客服登录，管理端允许管理员和客服登录。登录时角色与入口不符返回 `401 unauthorized`，不会建立会话。用户端 Cookie 为 `subkite_session`，管理端为 `subkite_admin_session`。即使浏览器向同一主机的两个端口发送两枚 Cookie，后端也只读取本端名称，并验证数据库会话的 `scope`。更改 Cookie 名称无法跨端使用会话。

## 重新生成

在仓库根目录使用项目指定版本的 Go、Node.js 和 pnpm。首次运行需要下载依赖。Go 的工具版本固定在 [generate.go](generate.go)，前端生成器由 [pnpm 锁文件](../web/pnpm-lock.yaml) 固定。

```sh
pnpm --dir web install --frozen-lockfile
go generate ./api
go test -mod=readonly ./internal/contract ./internal/httpapi
```

更新规范后将以下文件与规范一起评审。生成命令会覆盖这两份文件。

- [Go 类型与 Chi 路由](../internal/contract/api.gen.go) 由 oapi-codegen 按 [Go 生成配置](oapi-codegen.yaml) 生成。路由已含 `/api` 前缀。
- [TypeScript 接口类型](../web/src/api/schema.ts) 由 openapi-typescript 生成。前端可从 `paths` 和 `components["schemas"]` 获取路径及数据类型。

## 接入约定

- 用户端通过 `GET /api/site` 判断安装状态。返回 `initialized: false` 表示等待管理员初始化。完成安装后该字段可以省略。未完成安装时注册会返回 `403 setup_required`。
- 管理端先查询 `GET /api/setup`。若 `initialized` 为真，跳过向导。否则根据 `webSetupAllowed` 决定是否可以在管理端安装，`database` 用于展示数据库模式。
- 在管理端使用 `POST /api/setup` 提交邮箱、密码。若 `tokenRequired` 为真，还需提交 `token`。成功后返回管理员信息并建立管理端会话。若返回 `409 setup_complete`，刷新状态并使用已有账号登录。安装令牌不得写入 URL、日志或持久化缓存。
- 所有网站 JSON 接口的 POST 请求统一发送 `X-Requested-With: XMLHttpRequest`。由浏览器管理 Cookie，避免在日志或应用存储中记录凭据。
- 金额与字节数在 JSON 中均为十进制整数字符串。显示时再换算为对应币种或 GiB。
- 同一购买动作重试时复用 `requestId`，续费与加量需额外提供 `subscriptionId`。用户可查看或取消未过期的待处理订单。前端下单携带公开套餐的 `revision` 作为 `planRevision`。套餐变更时返回 409，请获取最新价格后重新确认。
- 订阅地址仅在签发时返回。重新签发会撤销旧地址，不要将地址或密码写入日志和持久化缓存。
- 管理端 `/api/admin/` 下的接口默认仅限管理员，[客服授权](#客服授权)仅开放指定的工单操作。用户禁用、恢复以及套餐变更必须给出原因。更新套餐时需携带当前 `revision`，防止覆盖其他管理员的操作。
- Go 处理函数负责解析请求体，并检查身份、权限、数据归属及业务规则。出错时使用相应 HTTP 状态码和 `Error` 结构。

## 系统设置

| 接口 | 可见范围与行为 |
| --- | --- |
| `GET /api/site` | 两端均可匿名读取 `siteName`、`logoUrl`、`registrationEnabled`、`orderingPaused` 和可选的 `initialized`。关闭注册时，用户端 `POST /api/auth/register` 返回 `403 registration_closed`，已有账号仍可登录 |
| `GET /api/admin/settings` | 管理员读取当前设置及 `revision`。邮件密码仅通过 `smtp.hasPassword` 标识是否已设置 |
| `POST /api/admin/settings` | 管理员提交完整设置、当前 `revision` 和 2 至 300 字的操作原因 `reason`。成功后返回更新后的设置并记录审计日志。收到 `409 settings_conflict` 时应重新读取配置并核对差异，避免直接重试覆盖他人变更 |

提交时省略只读的 `smtp.hasPassword`。保持原密码时省略 `smtp.password`，更换密码时提交新值，清除时传 `smtp.clearPassword=true`。如已保存密码，更改 `host`、`port`、`tlsMode` 或 `username` 时须同时更换或清除密码。不要将密码放入操作原因、日志或前端缓存。

SMTP 模式支持 `starttls` 和 `tls`。保存只校验配置，不执行连接测试或发信。

## 面板管理

以下接口均要求管理员会话。地址和令牌仅在写入时提交。返回的 `Panel` 以 `origin` 表示 HTTPS 源站，`hasBasePath` 表示是否配置了管理路径。客户端不得把完整地址或令牌写入日志、持久化缓存、显示名称或操作原因。

| 接口 | 请求与结果 |
| --- | --- |
| `GET /api/admin/panels` | 返回本地记录、最近一次检查结果与可选的同步摘要 `inventory`。读取列表不会触发远端请求 |
| `POST /api/admin/panels` | 提交唯一的 `name`、完整的 `baseUrl`、`token`、`enabled`、`revision: 0` 和 `reason`，创建一条本地记录 |
| `POST /api/admin/panels/{id}` | 提交 `name`、`enabled`、当前 `revision` 和 `reason`。省略或留空 `baseUrl`、`token` 可保留原值。可单独轮换令牌，提交新地址时必须同时提交令牌 |
| `POST /api/admin/panels/{id}/check` | 提交当前 `revision`。仅对已启用的记录执行只读检查，返回更新后的 `Panel` |
| `POST /api/admin/panels/{id}/sync` | 提交当前 `revision`。仅对已启用的记录手动同步节点和入站。返回更新后的 `Panel`，用 `inventory.status` 判断结果 |
| `GET /api/admin/panels/{id}/inventory` | 读取本地快照，返回 `panelId`、面板当前 `revision`、远程节点 `nodes` 和全部入站 `inbounds`。无成功快照时两个数组均为空 |
| `POST /api/admin/panels/{id}/remove` | 提交当前 `revision` 和 `reason`，删除本地记录，不操作远端服务 |

名称限 1 至 48 字，操作原因限 2 至 300 字。检查和同步使用同一面板修订号。只要结果已记录，成功或失败都会递增 `revision`。后续操作请使用响应中的新值。收到 `409 panel_conflict` 时重新读取列表并核对差异。面板已停用时返回 `409 panel_disabled`。同一面板有检查或同步正在进行时，重复发起会收到 `429 panel_busy`。

仍有关联线路的主控不可移除。存在客户端绑定或有效的待付款自动交付订单时，还禁止停用及更换地址或管理路径，违反限制返回 `409 panel_in_use`。允许单独更换令牌，之后请重新同步资源。

**检查结果**　HTTP 200 表示已取得检查结果。请读取 `checkStatus` 判断是否成功。`online` 表示主控返回了有效状态，仍需单独查看 `snapshot.xrayState`。线路连通性和订阅交付情况不在检查范围内。`checkedAt` 使用 UTC，`latencyMs` 表示本次检查耗时。快照中缺失的数值用 `-1` 表示。

| `checkStatus` | 含义 |
| --- | --- |
| `unchecked` | 尚未检查或配置已变更 |
| `denied` | 认证或权限检查失败 |
| `timeout`、`unreachable` | 请求超时或主控不可达 |
| `tls`、`blocked` | TLS 校验失败或目标地址受限 |
| `invalid` | 未取得有效的主控状态 |
| `key_error` | 无法读取加密配置，请检查原应用密钥。重新填写面板令牌无法恢复已加密的客户端身份 |

### 资源同步

`POST /api/admin/panels/{id}/sync` 返回 HTTP 200 表示已记录本次尝试。只有 `inventory.status` 为 `ready` 时才会同时替换两份列表，包括同步成功但资源为零的情况。检查连接的 `checkStatus` 与同步结果相互独立。

- `attemptedAt` 和 `syncedAt` 分别表示最近尝试时间与最近成功时间，均为 UTC。若从未成功同步，`syncedAt` 为空字符串。`nodeCount` 和 `inboundCount` 分别为最近成功同步的远程节点数与全部入站数。
- `denied`、`timeout`、`tls`、`blocked`、`unreachable`、`key_error` 的含义同上。任一列表格式异常、编号重复或超限会返回 `invalid`。两次上游 GET 共用 7 秒。节点响应上限为 256 KiB 和 512 条，入站响应上限为 4 MiB 和 2048 条。
- 同步失败保留上次成功的快照和数量，所有入站均标记为不可选。更换地址或令牌、切换启用状态后，检查结果、同步摘要和清单一起清空。仅修改显示名称会保留快照。
- `nodeId` 为 0 表示主控本机，为 -1 表示无法确认所属远程节点。正数引用的节点也可能已不存在。只有面板启用、最近同步成功、入站启用且属于本机或已启用节点时，`selectable` 才为真。节点的 `online`、`offline`、`unknown` 仅用于展示。线路占用情况在保存时另行校验。

## 线路和套餐

管理员通过 `GET /api/admin/lines` 查询线路、已关联的面板名以及引用该线路的套餐数。用 `POST /api/admin/lines` 创建线路，`POST /api/admin/lines/{code}` 更新，`POST /api/admin/lines/{code}/remove` 移除。写入携带操作原因与修订号，新建时传 0。线路代码创建后不可更改。不关联面板时将 `panelId` 和 `inboundId` 分别设为空字符串和 0。关联仅记录映射，不触发面板写入。

新增或变更映射时，从 `GET /api/admin/panels/{id}/inventory` 选择可用入站，提交 `panelId`、`inboundId` 和 `panelRevision`。其中 `panelRevision` 取自清单的 `revision`，线路自身的 `revision` 仍需单独提交。只有启用且还没有同步摘要的面板才兼容手填入站 ID，此时省略 `panelRevision`。保持原映射或解除关联也无需提交该字段。

清单修订号过期或缺少必填的 `panelRevision` 时返回 `409 line_conflict`，请重新载入并选择。入站不可用时返回 `409 invalid_binding`。客户端不应丢弃修订号后将旧快照中的选项改作手填值。同步本身不会改写旧线路。

套餐写入接口接受按展示顺序排列的 `lineCodes`，需包含 1 至 16 个不重复的代码。编辑时省略该字段会保留既有选择。旧客户端创建套餐时省略该字段会尝试使用初始线路。线路变更会递增关联套餐的修订号。收到 409 后请重新读取目录并核对变更。公开套餐仅返回线路名称，用户订单和订阅只返回下单时保存的线路代码、名称和当前交付进度。

## 周期套餐

| 场景 | 接入约定 |
| --- | --- |
| 创建与编辑固定天数套餐 | `periods` 省略或传空数组，`days` 填 1 至 3660，`priceMinor` 为整期价格，`quotaBytes` 为整期额度 |
| 创建与编辑周期套餐 | `days` 填 0，`periods` 至少一项。`months` 可选 1、3、6、12，不可重复。每项 `priceMinor` 填整期总价，顶层 `priceMinor` 填最短期限的总价。`quotaBytes` 为每月基础额度。创建后不能更改计费方式 |
| 新购与续费 | `POST /api/orders` 提交所选 `months`，取值须来自当前在售套餐的 `periods`。固定天数套餐和所有加购订单均省略 `months`。改选其他期限需要新的 `requestId` |
| 订单 | 周期新购及续费返回 `months` 和 `monthlyQuotaBytes`。续费金额按所选期限计价，月额度沿用原订阅 |
| 订阅 | `totalBytes` 包括当期加购，`usedBytes` 是本期已用量，下载响应头 `Subscription-Userinfo` 使用同一口径。周期订阅另有 `monthlyQuotaBytes`。到期前还有重置时返回 `nextResetAt`，时间采用 RFC 3339 格式 |

例如月付 20 元、季付 54 元、每月 100 GiB 的套餐，管理端提交以下计费字段。创建时还要提供名称、加购价格和额度、上架状态及操作原因。

```json
{
  "days": 0,
  "priceMinor": "2000",
  "quotaBytes": "107374182400",
  "periods": [
    {"months": 1, "priceMinor": "2000"},
    {"months": 3, "priceMinor": "5400"}
  ]
}
```

`GET /api/plans` 按月数升序返回 `periods`。上例选季付时提交 `"months": 3`，应付金额为 5400 分。续费只延长期限，加购只增加当期额度。详见[月度重置规则](../docs/03-交易与订阅设计.md#周期套餐如何重置流量)。

## 支付环境

管理端 `GET /api/admin/payments/{alipay|stripe}` 返回当前配置版本、渠道开关 `enabled` 和环境开关 `sandbox`。若另一个环境已有凭据，`alternate` 返回其非敏感摘要。POST 保存时提交原版本号、开关和原因。省略密钥只复用该环境的历史配置。启用正式支付还须提交 `confirmLive=true`。旧客户端省略 `sandbox` 时只允许继续使用沙箱。

用户端 `GET /api/site` 通过 `alipaySandbox`、`alipayLive`、`stripeSandbox`、`stripeLive`、`epusdtLive` 标明可用入口。每个渠道只能启用一种环境。订单 `alipayAttempt`、`stripeAttempt` 或 `epusdtAttempt` 标记已发起交易，`paymentLive` 为真表示正式付款。续费和加购的 `targetLive` 表示原订阅要求的支付环境。

`POST /api/orders/{id}/checkout` 使用 `method=desktop|wap|qr|stripe|epusdt`。只有付款人确认后才附加 `live=true`。省略时只能发起沙箱付款。环境不符返回 409，重复或无效参数返回 400。正式收银台响应带 `live=true`。查单和验签按原始配置版本处理，不使用浏览器回跳参数。

Stripe 使用 `GET` 和 `POST /api/admin/payments/stripe`。生产环境要求对应的 Webhook 签名密钥。用户端 `POST /api/payments/stripe/webhook` 接收原始 JSON 请求体和签名头，处理细节见[部署指南](../deploy/README.md#可选的-stripe-webhook)。

EPUSDT 的管理配置使用 `GET` 和 `POST /api/admin/payments/epusdt`。该渠道仅提供正式支付。收银台跳转必须匹配站点配置返回的 `epusdtOrigin`。用户端 `POST /api/payments/epusdt/notify` 接收签名通知，公开查单不触发入账。

## 支付宝

| 入口 | 操作 | 结果 |
| --- | --- | --- |
| 管理端 | `GET /api/admin/payments/alipay` | 返回配置版本、开关、应用和商户编号、是否已配置密钥以及通知和返回地址 |
| 管理端 | `POST /api/admin/payments/alipay` | 管理员提交当前版本、开关、应用和商户编号及原因。两个密钥同时提交或一起省略，不回显。配置版本冲突返回 409 |
| 用户端 | `POST /api/orders/{id}/checkout` | 仅限本人符合条件的订单，无请求体。按快照签名并返回对应环境的收银台 URL 或二维码。重复请求沿用商户订单号。配置已更新时先核对原交易 |
| 用户端 | `POST /api/orders/{id}/check-payment` | 按原配置查询本人发起的交易，无请求体。返回订单，未确认返回 409，5 秒内重复请求返回 429，暂时无法核实返回 502 |
| 用户端 | `POST /api/payments/alipay/notify` | 只接收支付宝签名表单，独立于 OpenAPI 的网站 JSON 接口。无需浏览器登录或 AJAX 请求头 |

`GET /api/site` 的 `alipaySandbox=true` 表示允许发起沙箱支付。订单的 `alipayAttempt=true` 表示已绑定支付宝交易，不能作为付款成功依据。关闭后仍可查询已有交易。

异步通知使用 `application/x-www-form-urlencoded`，不接受 URL 查询参数。PayKoi 核对 RSA2 签名、应用和卖家，订单服务核对交易归属和金额。已处理、重复或验签通过的非付款状态返回纯文本 `success`。签名错误、未知交易或处理异常返回 `failure`。浏览器回跳参数不参与入账。

## 管理员赠送权益

管理员可在 `GET /api/admin/orders` 中核对订单的 `ownerId`。续费和加购待处理时，管理员列表的 `subscriptionId` 为目标订阅。只有订单归属人可以通过用户端查询自己的订单。

向 `POST /api/admin/orders/{id}/grant` 提交两个必填字段。默认前端选择本地交付，提交时必须明确指定交付方式。

```json
{"reason":"试用体验","xuiDelivery":false}
```

- `reason` 去除首尾空白后须为 2 至 300 字。接收账号、套餐、期限和额度由服务端从订单快照读取。客服和用户不能执行此操作。
- 只允许未过期且未发起支付的 `pending` 订单。已发起支付、已取消、已赠送或已处理订单返回 409。续费与加购锁定原订阅并检查状态，不能改变交付方式。
- 成功返回 `Order`，通常处于 `processing`。审计、通知与进度均记录 `order.granted`，操作原因仅向管理端审计开放。重复操作不会再次发放。
- `gifted=true` 表示管理员免费赠送，`amountMinor` 保留原价。历史模拟记录带 `legacyPayment=true`。两者均不计入实收。

## 主控自动交付

管理端的主控、线路和套餐对象通过 `autoDelivery` 分别标记当前获授权主控、可供选择的入站和套餐交付方式。保存自动套餐时显式传入 `autoDelivery: true`。修改已有自动套餐时不能省略该字段。用户下单不能指定主控或改写模式。

自动交付订单和订阅同时带有 `autoDelivery=true` 和 `xuiDelivery=true`。新购保存套餐选择，续费与加购沿用原订阅的模式与绑定。正式付款必须附加 `live=true`。管理员赠送时须提交 `xuiDelivery=true` 和原因。付款或赠送成功后等待交付状态变为 `delivered`，通过订阅接口签发下载地址。

## 主控测试交付

仅在[隔离测试配置](../deploy/README.md#主控测试交付)指定唯一主控后，管理员才可逐笔选择测试交付。检查资源和提交批准使用本地快照，Worker 在赠送事务提交后访问主控。

| 接口或字段 | 调用约定 |
| --- | --- |
| `GET /api/admin/orders` | 仅在符合条件的 `pending` 订单上返回 `xuiTestPanel`。它是主控显示名，仅供管理员核对。所有线路须来自指定主控最近成功同步的可选 VLESS 入站 |
| `POST /api/admin/orders/{id}/grant` | 选择 `xuiDelivery=true` 时，后端重新检查主控、订单与入站。通过后额外记录 `order.xui_approved` 审计，交付任务复用赠送事务 |
| `Order.xuiDelivery` | 测试交付和自动交付均为真。没有 `autoDelivery` 标记的测试订阅续费、加购只能等待管理员确认赠送或取消 |
| `Subscription.xuiDelivery` | 为真时多个入站共享一个客户端和额度，`usedBytes` 为本期上传与下载总和，`usageCounters` 为空数组。不接受管理员手工录入用量 |
| `Subscription.xuiSyncPending` | 为真表示远端状态尚未确认。暂停、恢复、禁用账号和月度额度重置异步同步，客户端应刷新订阅状态。等待同步或 `usageReview` 为真时，主控订阅暂停签发、下载、续费和加购，仍可撤销链接 |

仅管理员能为新购订单选择真实测试交付。续费和加购沿用原订阅的交付方式。收到 409 或提交结果不明时，先重新查询订单状态，核对主控与线路。用户端的订单与订阅 JSON 不包含主控名、管理地址、客户端身份或赠送原因。

## 站内通知

通知接口仅在用户端开放，登录后只能读取本人收件箱。客服需在用户端查看个人通知。管理端不提供收件箱或代查他人通知的接口。所有通知编号均为十进制字符串，客户端应原样传回，避免转换为 JavaScript 数字时损失精度。

| 接口 | 行为 |
| --- | --- |
| `GET /api/notifications` | 按编号倒序，每页最多 20 条。使用 `unread=true` 仅查看未读。下一页传 `before=上一页的 nextBefore`，空字符串表示没有更多记录 |
| `GET /api/notifications/unread` | 返回当前账号的未读总数 `unreadCount` |
| `POST /api/notifications/{id}/read` | 将指定通知标为已读，重复请求保留首次已读时间 |
| `POST /api/notifications/read-all` | 请求体中的 `throughId` 取自页面最新通知。该通知及更早的记录标为已读，后续新增记录保留未读状态 |

通知的 `resourceId` 指向订单、订阅、本人账号或工单。用 `kind` 区分事件，`label` 仅展示套餐名或事件类别，不含工单正文。付款入账、待核对和交付提醒按订单及事件类型去重，登记退回按异常回执逐条提醒，暂停、恢复、签发下载链接等独立操作分别记一条。通知与触发事件同事务提交。升级前的事件不补发。

## 账号安全

账号安全接口要求当前端的有效会话。设备名称由登录时浏览器声明的系统和浏览器类别组成，仅用于帮助用户辨认会话。接口不会返回原始 User-Agent、IP、Cookie 或凭据摘要。

| 接口 | 行为 |
| --- | --- |
| `GET /api/me/sessions` | 仅列出本人在当前端的有效会话，当前会话置顶。管理编号独立于登录令牌 |
| `POST /api/me/sessions/{id}/revoke` | 退出当前端指定的其他会话。当前会话请使用 `POST /api/auth/logout`。过期、已撤销、属于另一端或他人的记录均返回 404 |
| `POST /api/me/sessions/revoke-others` | 保留当前登录，仅退出本端其他有效会话，返回退出数量，重复提交可以返回 0 |
| `POST /api/me/password` | 提交 `currentPassword` 和 `newPassword`。验证成功后撤销两端所有旧会话，仅为当前端签发新 Cookie，写入审计及站内通知 |

新密码至少 8 个字符，最多 72 个 UTF-8 字节，须与当前密码不同。当前密码错误返回 403，客户端应允许重新输入。返回 401 表示会话已经失效。修改密码不会重置订阅下载链接。

## 工单中心

用户端的 `/api/tickets` 仅限本人。客服和管理员登录管理端后使用 `/api/admin/tickets` 处理全站工单。两者共用列表、详情和回复的数据结构。客服办理个人业务时需在用户端单独登录，管理员要体验用户流程需另行注册普通测试账号。

| 操作 | 参数和行为 |
| --- | --- |
| `GET` 基础路径 | 返回最近活动的 20 条工单。用 `before` 传回上一页的非空 `nextBefore`。可按 `status` 筛选。用户的 `waitingCount` 表示待本人回复的数量，后台表示等待工作人员处理的数量，均不受筛选影响 |
| `POST /api/tickets` | 提交 `subject`、`body`、`resourceType`、`resourceId`、`requestId`。不关联业务时选择 `none` 并传空编号，选择 `order` 或 `subscription` 时须传本人的资源编号 |
| `GET /{id}` | 返回工单概要与按修订号升序排列的消息，含提交、回复和结单记录 |
| `POST /{id}/reply` | 带上当前 `revision`、`requestId`、正文 `body` 和布尔值 `close`。结单也须填写说明。已关闭的工单保留历史记录，不接受新回复 |

标题为 2 至 80 个字符，正文为 2 至 2000 个字符的纯文本。请勿提交密码、私钥、令牌或订阅链接。服务器会拦截部分常见的敏感格式，无法识别所有凭据。工单内容会保存到数据库，并对提交人和处理人员可见。

每次新操作使用独立的 `requestId`。网络中断后以相同编号和原参数重试，服务端返回工单最新详情。同一编号对应不同内容、工单版本落后或已关闭时返回 409。遇到冲突先核对最新消息，避免直接覆盖他人的处理结果。

## 客服授权

账号接口使用 `user`、`support`、`admin` 区分普通用户、客服和管理员。客服在两端均返回 `support`，可在用户端办理本人业务。管理端的 `/api/admin/*` 仅向客服开放工单列表、详情、关联进度和回复（含结单）。客服无法查询后台用户列表、全站订单、全部订阅、审计、配置或凭据。授权或撤权会撤销两端的旧会话。

- 管理员从用户列表读取目标账号的 `supportRevision`。提交 `POST /api/admin/users/{id}/support` 时传入 `enabled`、`revision` 和 `reason`。只能为启用中的普通用户授权。撤权或授权后，该账号必须重新登录。禁用账号会同时撤销客服权限，重新启用后需单独授权。
- `GET /api/admin/tickets/{id}/context` 只接受工单编号。服务端根据原始关联和归属查询订单或订阅，返回资源编号、套餐名、状态、时间和线路进度。不返回账号信息、价格、支付明细、面板映射或下载凭据。工单未关联业务时返回 404。

## 模拟用量采集

管理员调用 `POST /api/admin/subscriptions/{id}/usage` 提交整组线路计数。输入包含订阅权益版本 `version`、采集时间 `observedAt`、请求编号 `requestId`、操作原因 `reason` 和 `counters`。时间使用带时区的 RFC 3339 格式，每条线路提供 `code` 和累计字节数 `bytes`。字节数是十进制整数字符串，不能带单位或符号。所有线路须各出现一次。该接口仅操作演示库，不会连接面板。

- 初次采样从零起算，已有订阅保留迁移前的用量。以后各线路只累加相对上一次可信计数的增量。月度重置、加购和续费均保留 `usageCounters` 中的累计读数。请勿将本期 `usedBytes` 作为累计读数提交。
- 服务器拒绝版本过期、采集时间未递增和明显超前的样本。同一请求编号和相同内容重试时不会重复计量。使用全新参数请更换请求编号。
- 返回 HTTP 200 时仍要检查 `usageReview`。任一线路的累计值回退，整批进入待核对状态，`usageCheckedAt` 记录该样本时间，`usageAt` 和 `usageCounters` 保留最后可信值。更晚的样本全部达到或超过原值后恢复计算。
- `usageAt` 为空表示尚无可信样本。最后可信样本超过 24 小时则 `usageStale` 为真。额度耗尽后无法签发或下载。周期套餐可加购或等待下次重置，提前续费不会恢复当期已耗尽的额度。

## 付款核对

管理员调用 `GET /api/admin/payment-reviews`，按异常记录编号倒序查询。可组合使用 `orderId` 和 `state`。每页最多 20 条，将非空的 `nextBefore` 作为下一页的 `before`。全局 `pendingCount` 按尚未退回的回执计数，运营总览的待处理数按订单计数。金额为最小货币单位的十进制字符串，异常币种格式显示为 `OTHER`。接口不返回渠道交易号和签名。

向 `POST /api/admin/payment-reviews/{id}` 提交 `action`、当前 `revision` 和 2 至 300 字的 `reason`。先用 `start` 将 `open` 转为 `checking`，再用 `record_return` 将 `checking` 转为 `returned`。状态不符或版本过期返回 HTTP 409 和 `review_conflict`，重新读取后再确认。两步均记录审计。仅在已核实款项退回后登记结果，接口不触发资金操作。历史模拟记录会标注 `legacyPayment`，不涉及真实资金。

订单的 `reviewPending` 包括待核对和核对中两类，`reviewReturned` 为已登记退回数。已交付的订单可以同时有额外回执待核对。

## 订单进度

`GET /api/orders/{id}/events` 仅限本人。访问他人的订单和不存在的订单均返回 HTTP 404。管理员可通过 `GET /api/admin/orders/{id}/events` 查询指定订单。客服授权不包含这个接口。

两个接口均按事件写入顺序倒序返回，每页最多 30 条。将非空的 `nextBefore` 原样传给 `before` 获取更早的记录。每条记录只含 `kind` 和 `createdAt`，覆盖下单、取消、赠送、入账、付款核对和交付进度。没有历史记录时返回空数组，不用订单现状推断过去事件。订单是否已经超时以订单接口返回的状态为准。

## 暂停下单

管理员保存系统设置时可以传入 `orderingPaused`。省略该字段时保留原值，提交 `false` 恢复下单。此开关和注册开关互相独立，共用设置版本与审计记录。

暂停期间，`POST /api/orders` 创建新购、续费和加购订单均返回 HTTP 409 和 `ordering_paused`。客户端应刷新 `GET /api/site` 并提示用户。已成功创建的订单用同一请求号和原参数重放时仍返回原订单，不增加新订单。更改同一请求号的购买内容仍返回冲突。

## 签发与撤销下载链接

订阅列表中的下载授权信息只含 `hasLink` 和十进制字符串 `linkRevision`。链接版本与交付版本 `version` 各自独立。

- `POST /api/subscriptions/{id}/link` 提交当前 `password` 和 `linkRevision`。首次签发提交 `"0"`，每次成功签发使版本递增，旧地址失效。旧客户端仍可省略版本，但无法检测其他设备刚刚重置过地址的情况。
- `POST /api/subscriptions/{id}/link/revoke` 要求当前密码与正整数链接版本。撤销后 `hasLink` 变为 `false`，版本保留。同一版本重复撤销不会重复提醒。只有订阅本人可以撤销，已暂停、到期或流量用尽时也可操作。
- HTTP 401 和 `wrong_password` 表示本次密码确认失败，已登录会话仍然有效。HTTP 409 和 `link_conflict` 表示链接版本已变动，请刷新订阅并重新确认操作。不要自动重试重置或撤销。

用户端 `GET /sub/{token}` 根据订阅的交付方式返回配置。模拟订阅只提供直连样例。测试和自动交付订阅默认或传 `?format=mihomo` 时返回 `application/yaml`，手动选择组为 `PROXY`。传 `?format=base64` 时返回 `text/plain`，内容为按购买顺序排列、换行分隔的 VLESS 链接的 Base64 编码。两种格式使用同一凭据，无需再次签发。任一入站不匹配或分享链接无效时，整个下载失败，不返回部分配置。

撤销立即阻止旧地址再次下载，不影响已下载的副本。服务不会自动签发替代链接，也不会停用已导入的客户端。

## 查询审计历史

管理员可以在 `POST /api/admin/audit/search` 的 JSON 请求体中组合以下可选条件。使用请求体可以避免在浏览器地址和常见访问日志中留下搜索词。传入 `{}` 查询最新一页。原 `GET /api/admin/audit` 仍按编号倒序返回最近 100 条记录。

| 字段 | 匹配方式 |
| --- | --- |
| `query` | 在操作码、对象标识、操作人邮箱和详情中按子串查找。去除首尾空格后最多 128 字。`%` 和 `_` 按普通字符匹配 |
| `action` | 完整操作码，例如 `order.created` 或 `payment.returned` |
| `subject` | 完整对象标识，区分大小写，例如订单号或订阅号 |
| `from`、`until` | RFC 3339 时间，可单独使用。包含开始时间，排除结束时间。按本地日期查一天时，传入当天和次日的零点及其时区 |
| `before` | 上一页的 `nextBefore`，保留其他条件不变。更改条件后从第一页查询 |

每页最多 20 条，按写入编号倒序排列。末页的 `nextBefore` 为空字符串。操作人邮箱为空表示系统任务。查询不会写入审计记录，客服和普通用户不能调用这两个接口。
