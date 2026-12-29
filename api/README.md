# SubKite HTTP 契约

[openapi.yaml](openapi.yaml) 描述用户端和运营后台共用的同源 JSON 接口。下载内容和渠道回调有独立的认证方式与报文格式，另见[数据与接口设计](../docs/04-数据与接口设计.md)。

## 重新生成

在仓库根目录使用项目指定版本的 Go、Node.js 和 pnpm。首次运行需要下载依赖。Go 的工具版本固定在 [generate.go](generate.go)，前端生成器由 [pnpm 锁文件](../web/pnpm-lock.yaml) 固定。

```sh
pnpm --dir web install --frozen-lockfile
go generate ./api
go test -mod=readonly ./internal/contract
```

更新规范后将以下文件与规范一起评审。生成命令会覆盖这两份文件。

- [Go 类型与 Chi 路由](../internal/contract/api.gen.go) 由 oapi-codegen 按 [Go 生成配置](oapi-codegen.yaml) 生成。路由已含 `/api` 前缀。
- [TypeScript 接口类型](../web/src/api/schema.ts) 由 openapi-typescript 生成。前端可从 `paths` 和 `components["schemas"]` 获取路径及数据类型。

## 接入约定

- 进入网站时先查询 `GET /api/setup`。若 `initialized` 为真，跳过向导。否则根据 `webSetupAllowed` 决定是否可以在当前入口安装，`database` 用于展示数据库模式。
- 使用 `POST /api/setup` 提交邮箱、密码。若 `tokenRequired` 为真，还需提交 `token`。成功后返回管理员信息并建立会话。若返回 `409 setup_complete`，刷新状态并使用已有账号登录。安装令牌不得写入 URL、日志或持久化缓存。
- 首次安装、登录和注册成功后由浏览器管理 `subkite_session` Cookie。所有网站 POST 请求统一发送 `X-Requested-With: XMLHttpRequest`，不要将后台服务凭据交给浏览器。
- 金额与字节数在 JSON 中均为十进制整数字符串。显示时再换算为对应币种或 GiB。
- 同一购买动作重试时复用 `requestId`，续费与加量需额外提供 `subscriptionId`。支付接口仅用于本地模拟。前端下单携带公开套餐的 `revision` 作为 `planRevision`。套餐变更时返回 409，请获取最新价格后重新确认。
- 订阅地址仅在签发时返回。重新签发会撤销旧地址，不要将地址或密码写入日志和持久化缓存。
- 管理端 `/api/admin/` 的总览、账号、套餐、订单、订阅和审计接口仅限管理员。用户禁用、恢复以及套餐变更必须给出原因。更新套餐时需携带当前 `revision`，防止覆盖其他管理员的操作。
- Go 处理函数负责解析请求体，并检查身份、权限、数据归属及业务规则。出错时使用相应 HTTP 状态码和 `Error` 结构。
