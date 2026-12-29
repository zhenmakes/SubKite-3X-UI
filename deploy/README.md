# SubKite 本机 Docker Compose 演示

在[项目根目录](../README.md)使用 Docker Compose v2 或更高版本执行命令。两种模式提供相同的演示功能，按使用场景选择其中一套即可。

| 数据库 | Compose 文件与项目名 | 本机入口 | 数据位置 |
| --- | --- | --- | --- |
| PostgreSQL 18（默认） | `compose.yaml` · `subkite` | [127.0.0.1:18091](http://127.0.0.1:18091/) | 原有卷 `subkite_devdata` |
| SQLite（单机轻量） | `compose.sqlite.yaml` · `subkite-sqlite` | [localhost:18092](http://localhost:18092/) | 独立卷 `subkite-sqlite_sqlite-data` |

两个项目可同时运行，账号、订单、订阅和任务相互独立，切换启动命令不会搬迁数据。请保持上表中的主机名，浏览器的会话 Cookie 按主机名区分，同一主机名使用不同端口仍会共用 Cookie。可用独立浏览器配置文件分别登录。

## 启动与数据库升级

两套 Compose 都由 `app` 在启动时初始化数据库。Go 应用先用 Goose 更新业务表，再用 River 更新任务队列表。首次启动会创建所需的表，后续启动只应用待执行的版本。任一步失败，应用进程都会退出，API 与 Worker 都不会开始工作。排查时查看 `app` 日志，修复问题后重新启动。首次初始化管理员请等应用健康检查通过。

升级已有环境前建议备份数据库。日常安装和升级无需手动执行迁移。如需在维护窗口提前更新表结构，可在配置好同一数据库连接的环境中运行 `subkite migrate`。此命令执行完迁移后退出，不启动业务服务。

从旧版 Compose 更新时，如果 Docker 提示有遗留容器，请先用 `docker ps -a --filter name=migrate` 核对。仅当确认属于本项目且状态为 `Exited (0)` 时，才按实际名称移除旧的 `subkite-migrate-1` 或 `subkite-sqlite-migrate-1`。保留数据卷。

## SQLite 快速启动

Windows 使用 Linux amd64 容器时，准备 Docker Desktop、Go、Node.js、pnpm 12.6.0、curl 和 tar。无需下载 PostgreSQL 镜像。使用 PowerShell 执行以下命令。

```powershell
.\deploy\build-local.ps1 -SQLite
.\deploy\demo-admin.ps1 -SQLite
```

打开 [SQLite 演示首页](http://localhost:18092/) 或 [运营管理](http://localhost:18092/admin)。本机管理员凭据单独写入 `.local/demo-admin-sqlite.xml`，在私密窗口执行 `.\deploy\demo-admin.ps1 -SQLite -Show` 查看。只构建镜像可执行 `.\deploy\build-local.ps1 -SQLite -BuildOnly`。在本机构建方式下，用下面的命令查看状态、停止或重新启动。

```powershell
docker compose -f compose.sqlite.yaml -f compose.local.yaml ps -a
docker compose -f compose.sqlite.yaml -f compose.local.yaml stop
docker compose -f compose.sqlite.yaml -f compose.local.yaml up -d --wait
```

使用标准 Dockerfile 从基础镜像构建时，根目录 `.env` 中只需设置 `SUBKITE_PAYMENT_KEY`，值为随机生成的 64 个十六进制字符。Windows 用户可用 `.\deploy\init-env.ps1` 初始化。已有文件会保留。使用以下命令时，单独指定 `compose.sqlite.yaml`，不要叠加 `compose.yaml`。

```sh
docker compose -f compose.sqlite.yaml config --quiet
docker compose -f compose.sqlite.yaml build app web
docker compose -f compose.sqlite.yaml up -d --wait
docker compose -f compose.sqlite.yaml ps -a
docker compose -f compose.sqlite.yaml logs --tail 50 app
```

SQLite 项目只运行 `app` 和 `web` 两个容器。`app` 使用 `SUBKITE_DB_DRIVER=sqlite` 和 `SUBKITE_DATABASE_URL=/data/subkite.db`，将数据库文件写入非 root 用户可写的 `/data` 卷。迁移成功后，应用以单实例运行 API 和 River Worker，Caddy 仅向本机提供服务。无需为 SQLite 开放数据库端口。

保留整个数据卷，包括 SQLite 可能生成的日志文件。备份前先停止应用，将卷内容备份到受保护的位置。日常停机使用 `stop`，`down -v` 会删除持久卷。保管好本机管理员凭据和 `.env`。

在已装好前端依赖、Chrome 和 Go 的 Windows 开发机上，运行 `.\deploy\verify.ps1 -SQLite` 可使用临时文件数据库进行验收，无需启动 Docker。脚本使用本机 18090 和 18192 端口，结束后清理本次 SQLite 数据库。PowerShell 版本与其他开发依赖见[本机开发与验证](../docs/07-本机开发与验证.md)。

## PostgreSQL 启动

默认只启动开发数据库，启用 `app` 配置后还会构建 Go 服务和静态网站。容器和开发机上的原生服务共用同一套 PostgreSQL 演示数据库，切换之前请停止另一种启动方式的 API 与 Worker。

### Windows 本机构建

此方式使用 Linux amd64 容器和本机编译的应用。先准备 `postgres:18-alpine` 镜像、Go、Node.js、pnpm 12.6.0、curl 和 tar。首次构建或更新代码后，在项目根目录的 PowerShell 中运行以下命令。脚本复用本地 `.env` 或在缺失时生成随机值，校验 Caddy 2.11.9 的官方 Linux amd64 压缩包，再将静态文件和二进制程序放入独立的精简镜像。该构建只用于本地模拟，不包含面向真实第三方的证书或连接配置。

```powershell
.\deploy\build-local.ps1
.\deploy\demo-admin.ps1
```

第二条命令初始化 `admin@subkite.test` 并检查同名账号，不会把普通用户提升为管理员。凭据写入受当前 Windows 用户保护的 `.local/demo-admin.xml`。在私密窗口用 `.\deploy\demo-admin.ps1 -Show` 查看。已有数据库时请保管对应的本地凭据，换机前单独备份。

如需提前构建镜像并保持现有服务运行，单独执行 `.\deploy\build-local.ps1 -BuildOnly`。准备好后再运行下方的 `up` 命令，首次启动后再初始化管理员。

打开[本地演示首页](http://127.0.0.1:18091/)。本机构建方式的状态查询、停止和重新启动命令如下。

```powershell
docker compose -f compose.yaml -f compose.local.yaml --profile app ps -a
docker compose -f compose.yaml -f compose.local.yaml --profile app stop
docker compose -f compose.yaml -f compose.local.yaml --profile app up -d --wait
```

### 从基础镜像构建

能访问 Docker Hub 时可单独使用 `compose.yaml`。Windows 用户可先运行 `.\deploy\init-env.ps1` 生成本地环境变量。以下命令针对标准构建，已使用本机编译方案的实例请沿用上方两个 Compose 文件的命令。

根目录的本地 `.env` 需设置 `SUBKITE_DB_PASSWORD` 与 `SUBKITE_PAYMENT_KEY`。建议分别随机生成，数据库密码使用十六进制文本以便嵌入连接地址，模拟支付密钥使用 64 个十六进制字符。已有开发数据卷时沿用该库的原密码。不要将这些值写进镜像或提交到仓库。默认数据库用户为 `subkite`，开发库为 `subkite_dev`，独立验收库为 `subkite_test`。

```sh
docker compose --profile app config --quiet
docker compose --profile app build app web
docker compose --profile app up -d
docker compose --profile app ps -a
```

首次构建需要访问镜像和依赖仓库。等 `app` 显示 healthy 且 `web` 已运行后，访问 [本地演示首页](http://127.0.0.1:18091/) 或 [健康检查](http://127.0.0.1:18091/healthz)。生成的订阅下载地址也使用此本机入口。仅用于同一台机器上的模拟联调。

| 服务 | 运行方式 | 入口 |
| --- | --- | --- |
| postgres | PostgreSQL 18，复用开发卷 `devdata` | 本机回环端口 15438，容器内使用 `postgres:5432` |
| app | 等待 PostgreSQL 就绪，运行 `all` 自动迁移，再在同一进程处理 API 和 River 任务 | 仅容器网络可访问 `app:18090` |
| web | Vite 构建文件由 Caddy 提供，代理 `/api/`、`/sub/` 和 `/healthz`，仅 HTML 页面使用单页应用回退 | 本机回环端口 18091 |

Go 镜像包含已嵌入二进制程序的迁移文件。修改迁移、Go 代码或前端后，重新运行上方构建与启动命令。为避免把订阅凭据写入请求日志，Caddy 未启用访问日志，默认日志还排除了 HTTP 模块。排查错误时先检查健康状态、迁移和业务进程。

### PostgreSQL 标准构建的状态查询与停止

```sh
docker compose --profile app ps -a
docker compose --profile app logs --tail 50 app
docker compose --profile app stop web app
```

最后一条命令会保留运行中的开发数据库。要暂停整个演示环境，包括数据库，可用 `docker compose --profile app stop`。停止服务保留开发卷和演示数据。

配置固定为 `SUBKITE_MODE=demo`。此处不对公网开放，不连接正式支付渠道、生产节点或线上业务数据库。
