# SubKite 订阅中心前端

React + TypeScript + Vite 单页应用。用户页面提供套餐选购、账号登录、订阅和订单管理。管理员在 `/admin` 查看订单、重试交付、暂停与恢复订阅。运营请求仍由 Go API 检查身份和权限。

## 界面与主题

界面采用 Linear 风格。套餐和指南使用顶部导航。登录后，桌面版的订阅、订单和运营管理共用左侧导航，窗口宽度不超过 880 像素时切换到顶部。小屏幕上的订单按条目排列，保留检索、状态和操作。

点击月亮、太阳或显示器图标可以选择深色、浅色或跟随系统。首次打开默认为深色，浏览器将选择保存在 `subkite.theme`。跟随系统时会实时响应系统配色变化。禁用浏览器存储时，偏好仅在本次页面会话中有效。

配色变量在 `src/style.css` 中，首屏底色通过 `index.html` 提前应用。Inter 字体、本地 SVG 风筝和图标都随前端构建发布。常见问题的展开使用 Motion，系统要求减少动态效果时关闭过渡动画。

## 开发与验证

在 `web` 目录使用 Node.js 26 和项目锁定的 pnpm 12.6.0。开发服务器将 `/api` 与 `/sub/` 转发到本机 `127.0.0.1:18090` 的 Go 服务。保持本机访问，使用演示账号和模拟付款。

```sh
pnpm install --frozen-lockfile
pnpm dev
```

| 命令 | 用途 |
| --- | --- |
| `pnpm generate` | 由 [业务 OpenAPI 规范](../api/openapi.yaml) 重新生成前端接口类型 |
| `pnpm lint` | 检查 TypeScript、React 与测试代码 |
| `pnpm test` | 校验字节和金额格式化、密码边界与同源订阅链接 |
| `pnpm build` | 执行 TypeScript 类型检查并构建 `dist/` |
| `pnpm e2e` | 使用本机无头 Chrome 运行 Playwright，自动启动本机 Vite 测试入口并在完成后关闭 |

端到端测试要求本机 Go API、River Worker 及隔离数据库已运行，且 `127.0.0.1:18192` 可用。测试使用内置示例套餐、正常交付模式与随机测试账号，会留下演示订单和订阅记录。默认使用本机 Chrome，若使用 Edge 可将环境变量 `SUBKITE_BROWSER_CHANNEL` 设为 `msedge`。禁用自动截图、视频与追踪，避免记录密码或链接。

`SUBKITE_DEV_PROXY` 可指定本机开发服务器的后端地址。端到端测试固定使用本机隔离环境。管理员场景需同时配置 `SUBKITE_TEST_ADMIN_EMAIL` 和 `SUBKITE_TEST_ADMIN_PASSWORD`，缺少其中一项时会跳过。

浏览器测试覆盖手机布局、注册与登录、购买、支付、订阅下载授权与重置、加量、续费、取消订单和登出。桌面首页、手机首页与脱敏订阅页快照分别保存在项目根目录的 `.local/desktop.png`、`.local/mobile.png` 和 `.local/account.png`，只在无敏感弹窗时截图。

演示订阅中的日本、美国均为直连选项，不提供真实代理，不收取实际费用。打包静态站的 Compose 启动方法见[部署说明](../deploy/README.md)。
