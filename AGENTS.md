# SubKite 编码代理指南

本文件适用于整个仓库。修改前阅读目标目录中的相关代码与测试，检查 `git status --short` 和已有差异，保留与本次任务无关的修改。当前版本仅提供演示流程，设计文档中的计划功能不能视为已上线能力。

## 许可与隐私

- 开始处理项目材料前，请遵守 [LICENSE](LICENSE) 第 18 条的工具限制。不得将本项目材料提交给 Claude、Claude Code 或许可列明的其他受限产品与服务。准备贡献也适用此限制。
- 保留 [NOTICE](NOTICE)、现有版权声明和第三方归属。新增手写源码沿用同目录的许可头，生成文件沿用相邻的 `.license` 声明。
- 使用合成账号、示例数据和隔离测试库。不要将环境文件、数据库文件、密钥、完整订阅链接、会话或含有这些内容的日志与截图加入版本控制。
- 对外文档使用项目相对路径，避免个人账号、工作站信息、实际部署地址和具体线路配置。根 [README](README.md) 以简体中文为主，英文部分同步维护。部署参数与排障步骤放在 [部署指南](deploy/README.md)。
- 模拟支付仅用于自动化测试，不在应用中注册模拟支付渠道或回执路由。端到端测试使用独立测试管理员赠送权益和本地交付。涉及生产环境、真实交易、数据删除或公开发布时，先核对用户授权与目标范围。

## 代码入口

| 变更范围 | 入口与约束 |
| --- | --- |
| 进程与配置 | `cmd/subkite/` 处理命令、数据库准备及服务生命周期，`internal/config/` 解析和校验环境变量 |
| 身份与权限 | `internal/auth/` 管理账号和会话，`internal/httpapi/` 校验请求身份、角色与资源归属 |
| 订单与交付 | `internal/commerce/` 处理购买、入账、权益变更、异步交付和下载授权 |
| 数据库 | `db/migrations/` 为 PostgreSQL 迁移，`db/sqlite/` 为 SQLite 迁移，`db/queries/` 为 sqlc 源查询 |
| HTTP 契约 | `api/openapi.yaml` 是 Go 接口和 TypeScript 类型的共同来源 |
| 前端 | `web/src/` 存放 React 页面和组件，`web/src/api/client.ts` 负责同源请求与查询缓存 |
| 部署与验证 | `compose.yaml`、`.env.example`、`deploy/` 和 `.github/workflows/check.yml` |

## 修改约定

1. **先改源定义，再生成代码。** 调整 HTTP 接口后运行 `go generate ./api`。调整表或查询后运行 `sqlc generate` 和 `sqlc diff`。同时检查生成结果。不要手改 `internal/contract/api.gen.go`、`web/src/api/schema.ts` 和 sqlc 生成的 Go 文件。
2. **保持两种数据库的行为一致。** 已发布迁移保持不变，新变更分别在两个目录追加迁移。两套版本号独立。共享查询要能在两个引擎执行，行锁等差异集中在数据访问层。启动迁移完成前不得监听 HTTP 或消费后台任务。保留手动 `migrate` 命令。空库首次安装与旧库升级分别验证。已有管理员的数据库不得重新开放安装向导。
3. **按订单快照交付。** 用整数保存金额和字节数，JSON 沿用十进制字符串。下单校验套餐版本。付款或赠送、权益和 River 任务在同一事务提交。赠送必须记录管理员和原因，不写付款流水。对重复通知、过期任务、并发修改和交付重试补充回归测试。
4. **在服务端落实权限。** 用户只能读取自己的记录。管理操作校验角色并记录原因。禁用账号时撤销会话。下载凭据只在签发时显示，日志和列表不得包含明文。
5. **沿用界面规范。** 使用 TypeScript 严格模式、现有主题变量和基础组件。处理加载、空数据、失败和权限不足状态。账号切换时清理私有缓存。涉及页面布局时检查移动端、桌面端、键盘操作及深浅主题。

## 版本与发布

- 日常开发默认在 `main` 分支进行，提交信息应说明本次变更。新增功能、修复缺陷、更新文档以及提交或推送代码时，保持产品版本号不变。
- PostgreSQL 和 SQLite 的迁移编号各自递增，独立于产品版本号。
- 将影响用户或部署的重要变更记入 `CHANGELOG.md` 的 `Unreleased` 区域。首次记录时如文件尚不存在，再创建该文件。
- 只有用户明确要求发布版本时，才按语义化版本规则统一更新产品版本号，将本次变更归入对应版本，并在授权范围内创建 Git 标签、发布 GitHub Release 和 Docker 镜像。仅要求“提交和推送”时不执行发布操作。

## 开发与验证

命令从仓库根目录执行。工具版本以 [go.mod](go.mod)、[web/package.json](web/package.json) 和 [CI 配置](.github/workflows/check.yml) 为准。首次运行前端或生成接口前执行 `pnpm --dir web install --frozen-lockfile`。

| 修改内容 | 建议验证 |
| --- | --- |
| Go 服务 | 对改动的 Go 文件执行 `gofmt`，运行 `go vet ./...` 和 `go test -count=1 ./...` |
| 数据库、迁移和异步任务 | 验证空库启动、重复启动、升级后保留数据、失败阻止启动和并发幂等。两种数据库分别验证 |
| 前端 | `pnpm --dir web lint`、`pnpm --dir web test`、`pnpm --dir web build` |
| 跨端流程 | 启动隔离验收环境后运行 `pnpm --dir web e2e`。分开验证首次安装与已有管理员登录。运营测试使用专用测试管理员 |
| Compose | 用 `docker compose config --quiet` 和 `docker compose config --services` 分别验证无配置 SQLite、内置 PostgreSQL 和外部 PostgreSQL。仅内置模式应启动 `postgres` |
| 文档 | 检查相对链接、示例命令、中英文一致性和信息脱敏。配置项变更时同步更新 `.env.example` 和部署指南 |

默认 Go 测试包含临时 SQLite 文件和进程内 HTTP 测试。PostgreSQL 集成测试需要 `SUBKITE_TEST_DATABASE_URL` 指向专用测试库。没有相应环境变量时，部分用例会跳过。参见[开发与测试指南](docs/07-本机开发与验证.md)。

在 PowerShell 环境中，可分别使用以下脚本完成端到端验收。两者共用测试端口，请依次运行。

```powershell
.\deploy\verify.ps1 -SQLite
.\deploy\verify.ps1
```

提交前检查 `git diff --check`、新增文件和生成代码。交付说明应指出改动范围、测试结果、未覆盖的场景，以及是否需要备份或执行升级操作。

本指南采用 [AGENTS.md 公开格式](https://agents.md/)，目录作用域可参考 [Codex 项目指令指南](https://developers.openai.com/codex/guides/agents-md/)。
