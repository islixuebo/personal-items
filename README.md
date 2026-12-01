# 个人事项管理系统

单机自用的账号与密钥保管工具：管理系统、系统下的账号、以及独立的 PAT / API Key。密码与令牌用 AES-256-GCM 加密后存入 MongoDB，列表只显示掩码，点「查看」才解密；登录支持 GitHub OAuth，绑定 Windows Hello 后可用指纹/PIN 解锁。

## 环境要求

- Go 1.23.4（`~/.local/go/bin/go`，Makefile 已自动加入 PATH）
- Node.js + pnpm
- MongoDB（复用本机 `jira-mongo` 容器，`127.0.0.1:27017`）

## 快速开始

```bash
cp .env.example .env
# 编辑 .env：设置 MASTER_KEY、SESSION_SECRET；没有 GitHub OAuth App 时先填 DEV_FAKE_USER=dev
set -a && . ./.env && set +a
make dev
```

打开 `http://localhost:38418`。Go API 在 `38417`，Vite 把 `/api` 代理过去，Cookie 同属 `localhost` 可跨端口共享。

首次运行会创建 `personal_items` 库和四个索引。若设置了 `DEV_FAKE_USER`，登录页可用本地开发账号；未设置时走 GitHub 登录，且只有 `GITHUB_ALLOWED_LOGIN` 指定的账号能通过。

## 配置

见 `.env.example`。关键项：

- `MASTER_KEY`：`openssl rand -base64 32` 生成，必须是 32 字节的 base64；缺失或非法服务直接退出。
- `SESSION_SECRET`：随机的会话签名密钥，至少 32 字节。
- `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET`：GitHub OAuth App 的回调地址填 `http://localhost:38417/api/auth/github/callback`。
- `WEBAUTHN_RP_ID=localhost`：必须在 Windows 侧浏览器用 `localhost` 访问，不能用 IP 或域名。
- `DEV_FAKE_USER`：非空时启用 `POST /api/auth/dev-login`，仅限本地开发。

## 生产构建（单端口）

```bash
make build
./server/bin/server
```

`make build` 会把 `web/dist` 拷入 `server/internal/web/dist` 并由 Go `//go:embed` 内嵌，产物只监听 `127.0.0.1:38417`，同时提供页面与 API。

## 验证

```bash
make test
```

依次运行 Go 全部单元测试、`vue-tsc --noEmit` 和前端生产构建。

## 备份提醒

`MASTER_KEY` 丢失后无法恢复已存的密码与令牌。备份 MongoDB 时必须同时备份 `.env` 中的主密钥，并分开存放。
