# SubKite 本机 Docker Compose 演示

Compose 项目名为 `subkite`。在[项目根目录](../README.md)使用 Docker Compose v2 或更高版本执行命令。默认只启动开发数据库，启用 `app` 配置后还会构建 Go 服务和静态网站。容器和开发机上的原生服务共用同一套演示数据库，切换之前请停止另一种启动方式的 API 与 Worker。

## 启动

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
| migrate | 使用 app 构建的镜像，等待数据库就绪后执行一次 `migrate` | 退出码 0 表示成功。失败时应用不启动 |
| app | 运行 `all`，在同一进程处理 API 和 River 任务 | 仅容器网络可访问 `app:18090` |
| web | Vite 构建文件由 Caddy 提供，代理 `/api/`、`/sub/` 和 `/healthz`，仅 HTML 页面使用单页应用回退 | 本机回环端口 18091 |

Go 镜像包含已嵌入二进制程序的迁移文件。修改迁移、Go 代码或前端后，重新运行上方构建与启动命令。为避免把订阅凭据写入请求日志，Caddy 未启用访问日志，默认日志还排除了 HTTP 模块。排查错误时先检查健康状态、迁移和业务进程。

## 标准构建的状态查询与停止

```sh
docker compose --profile app ps -a
docker compose --profile app logs --tail 50 migrate app
docker compose --profile app stop web app
```

最后一条命令会保留运行中的开发数据库。要暂停整个演示环境，包括数据库，可用 `docker compose --profile app stop`。停止服务保留开发卷和演示数据。

配置固定为 `SUBKITE_MODE=demo`。此处不对公网开放，不连接正式支付渠道、生产节点或线上业务数据库。
