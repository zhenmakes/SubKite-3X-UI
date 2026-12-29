# SubKite 部署指南

[项目首页](../README.md) · [Compose 配置](../compose.yaml) · [环境变量示例](../.env.example) · [开发与验证](../docs/07-本机开发与验证.md)

> **已有部署请先阅读[升级说明](#升级已有部署)。** 当前版本仅供开发与评估，使用模拟支付和模拟交付。请使用测试数据并限制访问范围。

## 全新安装

准备 Docker 和 Docker Compose v2.20.2 或更高版本。首次构建需要下载基础镜像和依赖。在仓库根目录执行以下命令。

```sh
docker compose up -d
docker compose ps
```

1. 等待 `app` 健康检查通过、`web` 启动，打开 [SubKite](http://localhost:8080/)。
2. 在向导中填写首位管理员的邮箱和密码。完成后自动登录。已有管理员时，系统直接跳过向导。
3. 如需测试购买流程，退出管理员账号后注册普通用户。普通注册不会授予管理权限。

默认使用 SQLite，无需创建 `.env`，也无需安装 Go、Node.js 或 PostgreSQL。首次创建数据库、升级表结构和启动后台任务均由 `app` 完成。

## 系统设置

完成安装后，使用管理员账号进入「运营管理 → 系统设置」。设置保存在业务数据库中，无需修改启动配置或重启服务。

| 设置 | 使用说明 |
| --- | --- |
| 站点名称与 Logo | 站点名称默认为 SubKite。Logo 地址留空可恢复默认图标，也可填写公开可访问的 HTTPS 图片地址或以 `/` 开头的站内路径。站点名称和 Logo 地址会公开显示，请勿填入带访问凭据的地址 |
| 自助注册 | 默认开启。关闭后，服务端拒绝新用户注册，已有账号仍可登录 |
| SMTP | 可选择 STARTTLS 或 TLS。启用时填写服务器地址、端口和发件邮箱。若服务器需要认证，请同时提供用户名和密码 |

**当前仅校验并保存 SMTP 配置。** 保存成功不代表已连通邮件服务器。系统不会发送邮件，邮箱验证、密码找回和邮件提醒尚未开放。

已保存的 SMTP 密码不会回显。密码框留空会保留原密码，需要删除时选择清除密码。如果已保存密码，更改服务器地址、端口、加密模式或用户名时需重新填写或明确清除原密码。改用匿名方式时，请同时清空用户名。

保存时填写操作原因，系统会将其写入审计日志，请勿在原因中填写密码等敏感内容。若其他管理员已更新设置，请重新读取最新配置，核对差异后再保存。

## 面板管理

管理员可在「运营管理 → 面板管理」中登记多个 3X-UI 主控。此功能以 v3.13.0 为兼容目标，可按需读取状态。付款和交付继续使用模拟流程，面板记录不会绑定用户、套餐或线路。

1. 在获授权的测试主控中准备专用 [API 令牌](https://docs.sanaei.dev/zh/docs/reference/api/api-tokens/)。按部署版本核对权限，优先选择能读取[服务器状态](https://docs.sanaei.dev/zh/docs/reference/api/server/)的最小权限。若监控权限满足要求，使用监控令牌。
2. 点击「添加面板」，填写唯一的显示名称、完整的 HTTPS 基础地址和令牌。基础地址可包含自定义管理路径（`WebBasePath`），请勿附加 `/panel/api`、查询参数、片段或登录凭据。令牌框只需填写令牌本身。
3. 选择是否启用，填写操作原因后保存。应用启动、保存记录和打开列表都不会向主控发送请求。名称和操作原因中请勿包含管理路径或令牌。
4. 在已启用的记录上点击「测试连接」。SubKite 会访问该主控，并更新检查时间、耗时和结果。可用时，快照还会显示面板版本、Xray 状态、运行时长、CPU 和内存使用率。系统不在后台轮询，请结合检查时间判断结果是否仍然适用。

**连接要求**　填写主控最终使用的公网 HTTPS 地址。检查不跟随重定向，不访问回环、私网或保留地址。证书须与主机名匹配且受应用容器信任。自签名证书不能通过默认校验。若认证失败，请检查令牌权限和有效期。若响应格式异常，请检查基础地址、管理路径和反向代理配置。

**编辑记录**　保存后，界面仅显示地址中的协议、主机、端口以及是否配置了管理路径。管理路径与令牌加密保存，读取时不回显。编辑时地址和令牌留空会保留原值。可以单独更新令牌，重填地址时须一并提供令牌。修改地址、令牌或启用状态会清空上次检查结果。如果应用密钥丢失，可重新填写完整地址和令牌来恢复该面板的连接配置。

**停用与移除**　停用只会禁止从 SubKite 发起检查，移除只会删除本地记录。两项操作都不会停止远端服务或吊销令牌。停用集成后如需撤销访问，请在对应主控中吊销专用令牌。

## 配置文件和变量

所有模式共用根目录的 `compose.yaml`。需要调整默认值时，在同一目录创建 `.env`，可从 [.env.example](../.env.example) 复制并按需填写。请勿覆盖已有配置。Compose 读取文件并向容器传入所需变量。直接运行 Go 程序时，需将相应变量设置到进程环境中。

| 变量 | Compose 默认值 | 用途 |
| --- | --- | --- |
| `APP_PORT` | `8080` | 网站的宿主机端口，绑定回环地址。端口冲突时修改此项 |
| `APP_URL` | `http://localhost:<APP_PORT>` | 浏览器访问的站点根地址，留空时跟随端口。无需填写路径、查询参数或片段 |
| `TZ` | `UTC` | 应用时区，使用 IANA 时区名称 |
| `SETUP_TOKEN` | 空 | 首次安装令牌。设置后所有网页安装均需填写，长度为 16 至 256 字节，不含空白字符 |
| `APP_SECRET` | 自动生成 | 用于签名和保护 SMTP 密码、面板管理路径与令牌的应用密钥。留空时随机生成并保存在业务库中，后续启动复用。手动指定时使用 64 个十六进制字符 |
| `DB_DRIVER` | `sqlite` | 数据库引擎，可选 `sqlite` 或 `postgres` |
| `SQLITE_PATH` | `/data/subkite.db` | 容器内数据库路径，保存在 `/data` 持久卷下 |
| `COMPOSE_PROFILES` | 空 | 设为 `postgres` 时，Compose 同时管理 PostgreSQL 容器 |

修改配置后执行 `docker compose up -d` 以应用变更。不要提交实际的 `.env`、密码、数据库、备份或完整订阅地址。检查配置时使用 `docker compose config --quiet`，避免在终端或日志中显示敏感值。

### PostgreSQL

| 变量 | 默认值 | 用途 |
| --- | --- | --- |
| `DB_HOST` | `postgres` | 内置数据库服务名，外部部署改为应用容器可达的数据库主机名 |
| `DB_PORT` | `5432` | 应用连接数据库时使用的端口 |
| `DB_USER` | `subkite` | 数据库用户 |
| `DB_NAME` | `subkite` | 业务数据库名，升级时应使用原库名 |
| `DB_PASSWORD` | 无 | PostgreSQL 必填。新库使用独立随机密码，已有库沿用其有效密码 |
| `DB_SSLMODE` | 内置 `disable`，外部 `require` | 按数据库的 TLS 配置选择连接模式 |
| `PG_HOST_PORT` | `15438` | 仅用于内置 PostgreSQL 在宿主机上的回环端口，与 `DB_PORT` 分开配置 |

**内置 PostgreSQL** 由 Compose 创建并管理。如果从 `.env.example` 复制配置，保留 `COMPOSE_PROFILES=${DB_DRIVER}`，将 `DB_DRIVER` 改为 `postgres` 并填写 `DB_PASSWORD` 即可。也可使用下方最小配置，启动前填好密码。保持容器间连接使用 `postgres:5432`。

```dotenv
COMPOSE_PROFILES=postgres
DB_DRIVER=postgres
DB_PASSWORD=
```

**外部 PostgreSQL** 需要预先准备专用数据库，并为应用用户授予执行迁移所需的建表及读写权限。清空 `COMPOSE_PROFILES`，替换示例主机名并填写数据库密码，其他变量按实际连接参数修改。

```dotenv
COMPOSE_PROFILES=
DB_DRIVER=postgres
DB_HOST=db.example.org
DB_PORT=5432
DB_NAME=subkite
DB_USER=subkite
DB_PASSWORD=
DB_SSLMODE=require
```

密码含有 `$` 或 `#` 等特殊字符时，请在 `.env` 中用单引号包裹密码。配置后执行 `docker compose config --services` 核对服务，再执行 `docker compose up -d`。内置 PostgreSQL 模式包含 `app`、`web` 和 `postgres`。SQLite 和外部 PostgreSQL 仅包含 `app`、`web`。切换数据库不会迁移或合并数据。

## 反向代理和管理员初始化

`web` 仅通过宿主机的回环地址提供服务。Caddy 托管前端并将 `/api/`、`/sub/` 和 `/healthz` 转发至应用。Compose 内部的 `SUBKITE_LOCAL_PROXY=true` 仅适用于应用端口未发布、网络受信任且网站仅绑定宿主机回环地址的部署。若通过受信任的域名访问，将同机反向代理的上游设为 `http://127.0.0.1:<APP_PORT>`，将 `APP_URL` 设为实际 HTTPS 站点根地址，保留原始主机名。请避免在代理日志中记录完整的订阅路径。

非回环站点的首次安装需提前设置随机 `SETUP_TOKEN`，或在开放访问前从命令行初始化管理员。令牌仅用于网页安装，完成后可从 `.env` 删除并重新应用配置。若多人同时访问尚未初始化的本地站点，也建议设置该令牌。

使用命令行时，先等待 `app` 健康，再通过当前终端的环境变量安全提供 `SUBKITE_ADMIN_EMAIL` 和 `SUBKITE_ADMIN_PASSWORD`，运行以下命令。用完后清除这两个变量。

```sh
docker compose exec -T -e SUBKITE_ADMIN_EMAIL -e SUBKITE_ADMIN_PASSWORD app /app/subkite admin
```

此命令不会将已有普通用户提升为管理员。完成后从网页正常登录。

## 升级已有部署

**恢复 SMTP 密码和面板凭据需要原应用密钥。** 如果手动指定了 `APP_SECRET`，请将其与数据库备份分开保管，恢复时沿用原值。自动生成的密钥随业务库一起备份和恢复，请妥善保护备份文件。

1. **先核对并备份。** 在旧版本下记录 Compose 项目名、卷名、数据库连接及网站地址，保留原始环境配置和手动指定的密钥。停止写入后备份数据库。SQLite 应在应用停止后备份整个数据卷，包含可能存在的日志文件。PostgreSQL 请备份原业务库并检查恢复方式。
2. **沿用原数据。** 旧版默认使用 PostgreSQL，新版全新安装默认使用 SQLite。更新代码后按下表调整配置，再启动服务。自定义过项目名、卷、库名或端口的部署以实际值为准。
3. **核对后启动。** 使用相同项目名执行 `docker compose config --services`，再执行 `docker compose up -d --build` 和 `docker compose ps`。应用会自动执行尚未完成的迁移。确认原管理员可登录，核对订单和订阅。若原来已有管理员却再次出现向导，请先检查项目名、卷和数据库连接，避免在空库创建账号。

| 旧版默认部署 | 需要保留的配置 |
| --- | --- |
| PostgreSQL | 项目名 `subkite`，卷 `subkite_devdata`。设置 `COMPOSE_PROFILES=postgres`、`DB_DRIVER=postgres`、`DB_NAME=subkite_dev`、`APP_PORT=18091` 和 `APP_URL=http://127.0.0.1:18091`，保留原数据库密码与应用密钥 |
| SQLite | 项目名 `subkite-sqlite`，卷 `subkite-sqlite_sqlite-data`。设置 `COMPOSE_PROJECT_NAME=subkite-sqlite`、`COMPOSE_PROFILES=`、`DB_DRIVER=sqlite`、`APP_PORT=18092`，保留原文件路径和应用密钥 |

旧版的 `SUBKITE_DB_PASSWORD` 和 `SUBKITE_PAYMENT_KEY` 仍可使用，分别对应 `DB_PASSWORD`、`APP_SECRET`。更名时沿用原值。若旧版使用自定义站点地址，请同步设置 `APP_URL`。若通过命令行指定项目名，例如 `docker compose -p subkite-sqlite ps`，后续所有操作应使用同一项目名。

## 日常维护

```sh
docker compose ps -a
docker compose logs --tail 50 app
docker compose stop
docker compose up -d
```

前两条命令用于检查服务状态和迁移日志。后两条分别停止和启动服务，并保留数据卷。`down -v` 会删除持久卷，请勿用于日常停机。

Goose 先升级业务表，River 再升级任务队列。迁移失败时应用退出，API 与后台任务均不会启动。修复后重新启动服务即可。维护窗口如需预先迁移，可在相同数据库配置下运行 `subkite migrate`。常规启动无需手动执行该命令。

## Windows 本机构建

标准安装只需 Docker 和 Compose。若希望在 Windows 上自行编译 Linux amd64 镜像，可准备 Docker Desktop、Go、Node.js、pnpm、curl 和 tar，使用 PowerShell 执行 `.\deploy\build-local.ps1`。默认遵循当前配置，添加 `-BuildOnly` 可仅构建镜像。脚本将 Node.js 自带的公共根证书写入应用镜像，供面板连接校验证书使用。

`-SQLite` 和 `-Postgres` 分别针对旧版独立 SQLite 项目和本机 PostgreSQL 开发库，使用上表中的旧版项目名与端口。只有 `-Postgres` 构建会调用 `init-env.ps1`，缺少 `.env` 时为内置开发库生成配置，不会覆盖现有文件。

新装无需运行管理员脚本。需要通过脚本创建演示管理员时，可使用 `.\deploy\demo-admin.ps1` 并选取与构建时相同的模式。脚本用当前 Windows 用户的凭据保护机制保存演示密码，添加 `-Show` 可在私密窗口中查看脚本生成的凭据。开发工具版本和隔离验收步骤见[开发与验证](../docs/07-本机开发与验证.md)。
