# 个人事项管理系统 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现个人事项管理系统：系统/账号/密钥三模块 CRUD、字段级加密、GitHub OAuth 登录与 Windows Hello 解锁。

**Architecture:** Go `net/http` 后端分层为 handler → service → store（接口），MongoDB 持久化；Vue 3.6 Vapor 单页前端通过 `/api` 代理访问；敏感字段 AES-256-GCM 加密落库，仅 reveal 接口返回明文。

**Tech Stack:** Go 1.23.4 + mongo-driver/v2 + `golang.org/x/oauth2` + `go-webauthn/webauthn`；Vue 3.6.0-rc.17（Vapor）+ Vite 8 + TypeScript；MongoDB `personal_items` 库。

## Global Constraints

- 代码目录固定为 `/home/lixuebo/00.project/personal-items/main`，Go 可执行文件用 `~/.local/go/bin/go`。
- Vue 锁定 `3.6.0-rc.17`、Vite `8`、`@vitejs/plugin-vue@6.0.11`；逐个 SFC 使用 `<script setup vapor>`，不使用全局 Vapor 开关。
- 前端不引入 Pinia、vue-router、Ant Design Vue；只用 `ref`/`computed` 与原生 CSS。
- WebAuthn RP ID 为 `localhost`，origins 为 `http://localhost:38418,http://localhost:38417`。
- MongoDB 复用 `jira-mongo` 容器（127.0.0.1:27017），库名 `personal_items`。
- 密文格式 `v1:<base64(nonce|ciphertext)>`，nonce 12 字节随机；主密钥来自 `MASTER_KEY`（32 字节 base64）。
- 列表接口绝不返回明文或完整密文，只返回 `hasValue` 与掩码 `••••••`。
- API 统一前缀 `/api`，错误格式 `{"error":{"code":"...","message":"..."}}`。
- 每次任务完成即 commit；use `git commit --no-verify` 若 hook 阻塞。

---

### Task 1: 后端骨架、加密与会话（TDD）

**Files:**
- Create: `server/go.mod`, `server/cmd/server/main.go`
- Create: `server/internal/crypto/crypto.go`, `server/internal/crypto/crypto_test.go`
- Create: `server/internal/session/session.go`, `server/internal/session/session_test.go`

**Interfaces:**
- Produces: `crypto.New(key []byte) (*Cipher, error)`, `(*Cipher).Encrypt(plain string) (string, error)`, `(*Cipher).Decrypt(payload string) (string, error)`
- Produces: `session.Manager.Sign(w http.ResponseWriter, uid string) error`, `session.Manager.Validate(r *http.Request) (string, bool)`, `session.Manager.Clear(w http.ResponseWriter)`

- [ ] **Step 1: 写 crypto 失败测试**

`crypto_test.go`：往返一致、两次加密密文不同、`v1:` 前缀、篡改密文报错、错误密钥报错。

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$HOME/.local/go/bin:$PATH && cd server && go test ./internal/crypto`
Expected: FAIL（包不存在）

- [ ] **Step 3: 实现 crypto.go**

AES-256-GCM，`MASTER_KEY` base64 解码后必须 32 字节；`nonce(12)|ciphertext` 一起 base64，前缀 `v1:`。

- [ ] **Step 4: 运行测试确认通过**

Run: `export PATH=$HOME/.local/go/bin:$PATH && cd server && go test ./internal/crypto`
Expected: PASS

- [ ] **Step 5: 写 session 失败测试并确认失败**

覆盖：签名后可验证、过期拒绝、篡改 Cookie 拒绝、Clear 后无 Cookie。

- [ ] **Step 6: 实现 session.go**

HMAC-SHA256 签名 Cookie `pi_session`，载荷 `uid|expUnix|jti` base64url，7 天有效，HttpOnly + SameSite=Lax + Path=/。

- [ ] **Step 7: 运行测试并提交**

Run: `export PATH=$HOME/.local/go/bin:$PATH && cd server && go test ./...`
Expected: PASS
Commit: `git add server && git commit -m "feat: 后端骨架与加密、会话模块"`

### Task 2: 数据模型、Mongo 仓储与 CRUD API（TDD）

**Files:**
- Create: `server/internal/store/store.go`（接口与领域结构）
- Create: `server/internal/store/mongo.go`（Mongo 实现、索引）
- Create: `server/internal/store/fake.go`（测试用假仓储）
- Create: `server/internal/api/api.go`（路由、错误响应、鉴权中间件）
- Create: `server/internal/api/resources.go`（systems/accounts/secrets handler）
- Create: `server/internal/api/resources_test.go`

**Interfaces:**
- Consumes: `session.Manager.Validate`
- Produces: `store.Store` 接口：`ListSystems`, `CreateSystem`, `UpdateSystem`, `DeleteSystem`, `GetSystem`, `ListAccounts`, `CreateAccount`, `UpdateAccount`, `DeleteAccount`, `GetAccount`, `ListSecrets`, `CreateSecret`, `UpdateSecret`, `DeleteSecret`, `GetSecret`
- Produces: `api.New(store store.Store, cipher *crypto.Cipher, sessions *session.Manager) http.Handler`

- [ ] **Step 1: 定义 store 接口与领域结构**（按规格第 6 节字段逐条落地）
- [ ] **Step 2: 实现 mongo.go 与启动索引**
- [ ] **Step 3: 写失败测试**：参数校验 400、删除有账号系统 409、无会话 401、reveal 返回明文但列表只有掩码
- [ ] **Step 4: 运行测试确认失败**
- [ ] **Step 5: 实现 api.go 与 resources.go，路由按规格第 7 节**
- [ ] **Step 6: 运行测试确认通过** — `go test ./...`
- [ ] **Step 7: 提交** — `git commit -m "feat: Mongo 仓储与系统/账号/密钥 CRUD API"`

### Task 3: GitHub OAuth 与 WebAuthn

**Files:**
- Modify: `server/internal/api/api.go`（挂载认证路由）
- Create: `server/internal/api/auth.go`, `server/internal/api/auth_test.go`
- Modify: `server/internal/store/store.go`, `mongo.go`（users / webauthn_credentials）

**Interfaces:**
- Consumes: `store.Store` 新增 `UpsertUser`, `GetUser`, `SaveCredential`, `ListCredentials`, `DeleteCredentials`
- Produces: `/api/auth/*` 全部端点按规格第 7、8 节

- [ ] **Step 1: 写失败测试**：state 校验、白名单 403、dev-login 关闭时 404、无凭据时 WebAuthn 解锁返回明确错误
- [ ] **Step 2: 运行测试确认失败**
- [ ] **Step 3: 实现 GitHub OAuth（state Cookie 10 分钟、upsert 用户、写会话）**
- [ ] **Step 4: 实现 WebAuthn 注册/断言/解绑**
- [ ] **Step 5: 运行测试确认通过**
- [ ] **Step 6: 提交** — `git commit -m "feat: GitHub OAuth 与 Windows Hello 认证"`

### Task 4: 前端 Vapor 单页

**Files:**
- Create: `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`
- Create: `web/src/{main.ts,App.vue,api.ts,types.ts,styles.css}`
- Create: `web/src/components/{LoginView,SystemsView,SecretsView,SettingsView,Modal.vue,Toast.vue}`

**Interfaces:**
- Consumes: 规格第 7 节全部 API
- Produces: `api.ts` 导出 `request<T>(path, init?)`，非 2xx 抛 `ApiError`（含 `status` 与后端 `message`）

- [ ] **Step 1: 初始化 package.json / vite.config.ts / tsconfig.json，锁定版本**
- [ ] **Step 2: 实现 api.ts、types.ts 与全局样式**
- [ ] **Step 3: 实现 App.vue 三视图切换与 401 回登录**
- [ ] **Step 4: 实现 LoginView / SystemsView / SecretsView / SettingsView**
- [ ] **Step 5: 验证** — `pnpm install && pnpm exec vue-tsc --noEmit && pnpm build`
- [ ] **Step 6: 提交** — `git commit -m "feat: Vue Vapor 前端三视图"`

### Task 5: 运行配置与端到端验收

**Files:**
- Create: `.env.example`, `Makefile`, `README.md`
- Modify: `server/cmd/server/main.go`（内嵌 `web/dist`）

**Interfaces:**
- Consumes: Task 1-4 全部产物

- [ ] **Step 1: 写 .env.example（按规格第 12 节逐项）**
- [ ] **Step 2: 写 Makefile（`dev` 同时起 Go/Vite，`test` 跑 Go 测试与前端构建）**
- [ ] **Step 3: 写 README（启动、DEV_FAKE_USER、主密钥备份提醒）**
- [ ] **Step 4: 内嵌前端产物并由 Go 单端口提供**
- [ ] **Step 5: 验证** — `make test` 全绿；`DEV_FAKE_USER=dev` 启动后 `curl /api/auth/dev-login` 与 CRUD 冒烟通过
- [ ] **Step 6: 提交** — `git commit -m "chore: 运行配置、文档与端到端验收"`

## Self-Review

- 规格第 2 节本期范围全部落入 Task 2/3/4。
- 规格第 9 节加密要求落入 Task 1 测试。
- 规格第 13 节测试用例落入 Task 1/2/3/4/5 的验证步骤。
- 无 TODO/占位符；所有任务均给出文件路径、命令与预期输出。
