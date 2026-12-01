# 个人事项管理系统 设计规格

- 日期：2026-12-01
- 状态：设计已确认，等待用户复核规格后进入实现
- 代码目录：`/home/lixuebo/00.project/personal-items/main`

## 1. 背景与目标

个人自用的账号与密钥保管工具，解决三件事：

1. 常用系统管理：记录日常要登录的系统及其地址、环境。
2. 常用账号管理：记录每个系统下的账号与密码。
3. PAT / API Key 管理：GitHub、GitLab、DeepSeek 等平台的令牌，与账号体系相互独立。

目标：单机可用、密码与令牌加密落库、打开页面用 Windows Hello（指纹/PIN）解锁，必要时用 GitHub 账号重新登录。

成功标准：

- 能在 Windows 侧浏览器打开并完成 GitHub 登录、绑定指纹、指纹解锁。
- 系统、账号、密钥的增删改查全部可用，密码/令牌默认掩码，点「查看」才解密。
- 数据库中不存在明文密码或令牌。

## 2. 范围

本期做：

- 系统 CRUD（名称、地址、环境、分类、备注）
- 账号 CRUD（隶属系统，用户名、密码、备注、常用标记）
- 密钥 CRUD（名称、类型、服务、令牌值、到期日、备注、可选关联系统）
- 搜索与筛选（系统名/账号用户名/密钥名；环境、密钥类型、即将到期）
- GitHub OAuth 登录 + 白名单校验
- WebAuthn（Windows Hello）绑定与解锁、解绑、退出
- AES-256-GCM 字段级加密、掩码查看

本期不做：

- 多用户、共享、权限角色
- 浏览器扩展与自动填充
- 密码强度分析、泄露检测、审计日志
- 移动端适配（先桌面优先）
- 数据同步/云备份

## 3. 技术选型

| 层 | 选型 | 说明 |
| --- | --- | --- |
| 前端 | Vue `3.6.0-rc.17` + Vite 8 + `@vitejs/plugin-vue@6.0.11` + TypeScript | Vapor 模式，逐个 SFC 用 `<script setup vapor>` 标记，不使用全局开关 |
| UI | 手写组件 + 原生 CSS（CSS 变量主题） | Ant Design Vue 等库无法编译为 Vapor |
| 状态 | `ref` / `computed`，不引 Pinia、不引 vue-router | 单页三视图切换 |
| 后端 | Go 1.23.4（`~/.local/go/bin/go`）+ `net/http`（Go 1.22 路由模式） | 无 Web 框架 |
| 存储 | MongoDB（复用本机 `jira-mongo` 容器，127.0.0.1:27017），库 `personal_items` | 与其他项目库隔离 |
| 驱动 | `go.mongodb.org/mongo-driver/v2` | |
| 认证 | `golang.org/x/oauth2`（GitHub）+ `github.com/go-webauthn/webauthn` | |

已知约束：

- Vue 3.6 目前只有 RC，版本必须锁死，升级前先跑通构建与浏览器验收。
- Vapor 不支持 Options API 与手写 `h()` 渲染函数，全部逻辑放 `<script setup>`。
- WebAuthn 的 RP ID 固定为 `localhost`，因此浏览器必须在 Windows 侧访问 WSL 转发的 `localhost`，不能用 `127.0.0.1` 之外的域名。

## 4. 目录结构

```
personal-items/main
├── docs/superpowers/specs/2026-12-01-personal-items-design.md
├── server/
│   ├── cmd/server/main.go
│   └── internal/
│       ├── api/          # 路由、中间件、各资源 handler
│       ├── store/        # Mongo 仓储接口与实现
│       ├── crypto/       # AES-256-GCM 加解密
│       ├── session/      # 签名 Cookie 会话
│       └── webauthn/     # WebAuthn 注册/断言
├── web/
│   ├── index.html
│   ├── vite.config.ts
│   ├── tsconfig.json
│   ├── package.json
│   └── src/
│       ├── main.ts
│       ├── App.vue
│       ├── styles.css
│       ├── api.ts
│       ├── types.ts
│       └── components/   # LoginView / SystemsView / SecretsView / SettingsView 等
├── .env.example
├── Makefile
└── README.md
```

## 5. 架构与运行

- 开发：Go 监听 `127.0.0.1:38417`，Vite 监听 `38418` 并把 `/api` 代理到 38417；Cookie 同属 `localhost`，跨端口共享。
- 生产：`pnpm build` 产物由 Go `//go:embed` 内嵌，单端口 38417 提供页面与接口。
- 分层：handler（HTTP 校验）→ service（业务流程）→ store（Mongo 仓储接口）。handler 只依赖仓储接口，便于用假实现做单元测试。
- 启动时自动创建索引：`users.githubId` 唯一、`accounts.systemId`、`secrets.type`、`secrets.expiresAt`。

## 6. 数据模型

库名 `personal_items`。

### users

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| _id | ObjectID | |
| githubId | int64 | 唯一索引 |
| githubLogin | string | |
| avatarUrl | string | |
| createdAt / updatedAt | time | |

### webauthn_credentials

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| _id | ObjectID | |
| userId | ObjectID | 指向 users |
| credentialId | string | base64url |
| publicKey | binary | COSE 公钥 |
| signCount | uint32 | 防重放 |
| transports | []string | |
| createdAt / lastUsedAt | time | |

### systems

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| _id | ObjectID | |
| name | string | 必填，≤64 |
| url | string | 可选，≤255 |
| env | string | 枚举：生产/测试/开发/其他 |
| category | string | 可选，≤32 |
| remark | string | 可选，≤500 |
| createdAt / updatedAt | time | |

### accounts

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| _id | ObjectID | |
| systemId | ObjectID | 必填，须存在 |
| username | string | 必填，≤128 |
| passwordEnc | string | 必填（新建时），密文 |
| remark | string | 可选，≤500 |
| favorite | bool | 默认 false |
| createdAt / updatedAt | time | |

### secrets

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| _id | ObjectID | |
| name | string | 必填，≤64 |
| type | string | 枚举：PAT / API Key / 其他 |
| service | string | 可选，≤64，如 GitHub、DeepSeek |
| systemId | ObjectID | 可选，允许为空 |
| valueEnc | string | 必填（新建时），密文 |
| expiresAt | time | 可选 |
| remark | string | 可选，≤500 |
| createdAt / updatedAt | time | |

账号与密钥是两条独立主线，密钥可选择性关联系统，不绑定具体账号。

## 7. API

统一前缀 `/api`。请求与响应均为 JSON；错误格式：

```json
{ "error": { "code": "invalid_argument", "message": "名称不能为空" } }
```

除 `/api/auth/*` 外全部要求有效会话，未登录返回 401。

### 认证

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/auth/github/start` | 生成 state 并 302 到 GitHub 授权页（scope `read:user`） |
| GET | `/auth/github/callback` | 校验 state，换取 token，读取 GitHub 用户，校验白名单，写会话后 302 到 `/` |
| GET | `/auth/session` | 返回 `{login, avatarUrl, hasWebAuthn}` |
| POST | `/auth/logout` | 清除会话 Cookie |
| POST | `/auth/webauthn/register/begin` | 需会话，返回注册选项 |
| POST | `/auth/webauthn/register/finish` | 需会话，校验并落库凭据 |
| POST | `/auth/webauthn/login/begin` | 无需会话，返回带 allowCredentials 的断言选项 |
| POST | `/auth/webauthn/login/finish` | 校验断言，通过后写会话 |
| DELETE | `/auth/webauthn/credentials` | 解绑当前用户全部 Hello 凭据 |
| POST | `/auth/dev-login` | 仅当 `DEV_FAKE_USER` 非空时可用，否则 404 |

### 业务

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/systems?keyword=` | 列表，附 `accountCount` |
| POST | `/systems` | 新建 |
| PUT | `/systems/{id}` | 更新 |
| DELETE | `/systems/{id}?cascade=1` | `cascade=1` 时连同账号一起删除，否则有账号时返回 409 |
| GET | `/systems/{id}/accounts` | 该系统的账号列表（密码掩码） |
| POST | `/accounts` | 新建账号 |
| PUT | `/accounts/{id}` | 更新，`password` 为空表示不改 |
| DELETE | `/accounts/{id}` | 删除 |
| GET | `/accounts/{id}/reveal` | 解密返回密码 |
| GET | `/secrets?type=&keyword=&expiring=30` | 列表，附 `expired`/`expiringSoon` |
| POST | `/secrets` | 新建，`value` 必填 |
| PUT | `/secrets/{id}` | 更新，`value` 为空表示不改 |
| DELETE | `/secrets/{id}` | 删除 |
| GET | `/secrets/{id}/reveal` | 解密返回令牌 |

列表接口永不返回明文与完整密文，只返回 `hasValue: true` 与掩码 `••••••`。

## 8. 认证流程

### GitHub 登录

1. 前端点击「使用 GitHub 登录」，浏览器跳转 `/api/auth/github/start`。
2. 服务端生成随机 `state`，写入 10 分钟有效的临时 Cookie，302 到 `https://github.com/login/oauth/authorize`。
3. 回调 `/api/auth/github/callback`：校验 `state`，用 code 换取 access token，请求 `https://api.github.com/user`。
4. `login` 不等于 `GITHUB_ALLOWED_LOGIN` 时返回 403，不建会话。
5. 通过则按 `githubId` upsert 用户，写会话 Cookie `pi_session`（HMAC-SHA256 签名，载荷含 uid、exp、jti，有效期 7 天，HttpOnly、SameSite=Lax、Path=/），302 到 `/`。

### Windows Hello 绑定与解锁

1. 已登录用户在「设置」点「绑定 Windows Hello」，前端调用注册 begin，拿到 `PublicKeyCredentialCreationOptions`。
2. 浏览器交给 Windows Hello 完成 PIN/指纹验证，返回 attestation，前端提交 finish；服务端校验后把凭据写入 `webauthn_credentials`。
3. 后续打开页面若检测到 401，登录页展示「用 Windows Hello 解锁」与「使用 GitHub 登录」两个入口。
4. 解锁 begin 返回该用户已绑定凭据的 `allowCredentials`，finish 校验签名与 signCount 后写会话。
5. 退出登录只清会话；解绑需已登录，删除该用户全部凭据。

限制：未绑定凭据、浏览器不支持 WebAuthn 或用户取消时，一律回退 GitHub 登录，不阻塞使用。

## 9. 加密方案

- 算法：AES-256-GCM。
- 主密钥：环境变量 `MASTER_KEY`，32 字节的 base64 编码；启动时校验长度，缺失或非法直接退出并打印原因。
- 密文格式：`v1:<base64(nonce|ciphertext)>`，nonce 12 字节随机，每次加密重新生成。
- 解密失败（密钥变更或数据被篡改）返回 500，并提示「密钥不匹配，无法解密」。
- 明文只存在于 `reveal` 接口的响应中，不写日志、不缓存到前端持久化存储。
- `MASTER_KEY` 丢失即无法恢复已存密码与令牌，备份数据库时必须同时备份 `.env`。

## 10. 前端页面与交互

单页，顶部导航三栏：系统、密钥、设置。未登录时整页显示登录视图。

- 登录视图：产品名、一句说明、「使用 GitHub 登录」按钮；已绑定过 Hello 时额外显示「用 Windows Hello 解锁」。
- 系统视图：搜索框 + 环境筛选 + 「新建系统」；表格列（名称、地址、环境、分类、账号数、操作）；点击行展开账号子列表（用户名、密码掩码、查看、复制、编辑、删除）；账号在此处新建与编辑。
- 密钥视图：搜索 + 类型筛选 + 「仅看即将到期」开关 + 「新建密钥」；表格列（名称、类型、服务、到期、状态、操作），已过期红色、30 天内到期橙色。
- 设置视图：GitHub 账号信息、绑定/解绑 Windows Hello、退出登录。
- 通用：新增/编辑用模态框；删除二次确认；复制成功 toast；列表为空显示空状态与引导按钮；接口 401 自动回登录视图。

Vapor 实现要点：每个组件 `<script setup vapor>`；列表用 `v-for` + `ref` 数组；模态框用 `v-if`；不使用 Options API、`h()`、第三方组件库。

## 11. 错误处理

- 参数校验在 handler 层完成，返回 400 与中文字段级消息。
- 资源不存在 404，状态冲突 409（如有账号时删除系统）。
- 未登录 401，白名单不通过 403。
- 加解密失败、Mongo 异常 500，日志只记录操作与 id，不记录密文与明文。
- 前端统一在 `api.ts` 处理非 2xx：401 跳登录，其余显示后端 message。

## 12. 配置项（`.env`）

```
PORT=38417
MONGO_URI=mongodb://127.0.0.1:27017
MONGO_DB=personal_items
MASTER_KEY=            # 32 字节 base64
SESSION_SECRET=        # 随机 32 字节
GITHUB_CLIENT_ID=
GITHUB_CLIENT_SECRET=
GITHUB_ALLOWED_LOGIN=islixuebo
WEBAUTHN_RP_ID=localhost
WEBAUTHN_RP_ORIGINS=http://localhost:38418,http://localhost:38417
DEV_FAKE_USER=         # 非空时启用 /api/auth/dev-login，仅供本地开发
```

## 13. 测试与验收

自动化：

- `crypto`：加解密往返、随机 nonce 不同、篡改密文报错、错误密钥报错。
- `session`：签名校验、过期拒绝、篡改拒绝。
- `api`：用假仓储测试参数校验、409、401/403、reveal 掩码行为。
- 前端：`vue-tsc --noEmit` 与 `pnpm build` 通过。

手动验收（Windows 侧 Edge 打开 `http://localhost:38418`）：

1. GitHub 登录成功，非白名单账号被拒。
2. 新建系统、账号、密钥，刷新后数据仍在，列表中看不到明文。
3. 点查看/复制能拿到正确明文。
4. 绑定 Windows Hello 后退出，用指纹解锁可进入。
5. 解绑后指纹入口消失，GitHub 登录仍可用。
6. 删除有账号的系统时提示冲突，勾选连带删除后账号一并消失。

## 14. 风险与依赖

- Vue 3.6 仅 RC：锁定 `3.6.0-rc.17`，出现编译问题时可临时改用 `<script setup>` 非 Vapor 组件排查。
- GitHub OAuth App 需用户创建，回调地址填 `http://localhost:38417/api/auth/github/callback`；未提供前用 `DEV_FAKE_USER` 开发。
- Windows Hello 依赖 Windows 侧浏览器与 WSL 端口转发；如代理异常，需在 Windows 用 `localhost:38417` 访问生产模式验证。
- 主密钥与数据库必须分开备份。

## 15. 当前进度与下一步

已完成：

- 需求澄清：三个模块、账号与密钥互不隶属、Vapor + Go + Mongo、加密、GitHub 登录 + Windows Hello 解锁。
- 目录创建与 git 初始化。

待办：

1. 用户复核本规格。
2. 生成实现计划（writing-plans）。
3. 搭建后端骨架与加密、会话模块，补单元测试。
4. 实现 CRUD 接口与 Mongo 仓储。
5. 实现 GitHub OAuth 与 WebAuthn。
6. 搭建前端 Vapor 骨架与三个视图。
7. 联调与手动验收。
