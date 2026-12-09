# Auth 数据模型设计（Auth Data Model）

> 状态：**已实施（2026-12）：四张表已建 EF Core 实体并生成 InitialSchema migration；
> 若干字段/流程仍有缺口，见 auth-to-dotnet.md §8**
> 范围：**仅 Auth 域**；事实源：**重新设计，允许改列改类型**（不追求逐列兼容旧 GORM 模型）。
> 关联：[Auth 迁移方案](./auth-to-dotnet.md)（本文取代其 §5 的逐列映射）；
> 检索相关扩展（pgvector / River / CJK）不在本文范围，见 [SQL 目标架构](../sql/target-architecture.md)。

## 1. 结论（TL;DR）

1. **四张业务表**：`auth_devices`、`auth_refresh_tokens`、`auth_email_challenges`、
   **`auth_registration_intents`**（新增）。
2. **凭证隔离红线**：密码材料**只**存在于 `auth_registration_intents.password_hash`；
   验证码哈希**只**存在于 `auth_email_challenges.code_hash`。**禁止同表存储**——
   同表会把「验证码校验」与「密码哈希」的泄露面合并，放大凭证混用危害。
3. **`family_id`（refresh 重放检测）列为 future plan**，本期不建列（§8）。
4. Token 以 **SHA-256 hex** 存 `token_hash`（唯一索引）；验证码以 **PBKDF2 自描述串**
   存 `code_hash`；两者均禁止明文与日志输出。
5. 时间列统一 UTC，ID 统一 32 位 hex 字符串（varchar(64)），与 `users.id` 对齐。

## 2. 设计取舍记录

### 2.1 待注册数据载体 → 独立 intent 表（已否决同表 JSON 列）

| 方案 | 评价 |
|---|---|
| Valkey `register:{challenge_id}`（Go 旧方案） | .NET 侧无 Valkey client；双存储权威、多副本一致性风险 |
| challenge 表加 `payload_json` 列 | **否决**：同表放大凭证混用危害（密码哈希与验证码哈希共处一行） |
| **独立 `auth_registration_intents` 表（采用）** | 凭证物理隔离；与挑战 1:1 外键、同事务建删；清理随 challenge 级联 |

决策依据：凭证泄露面最小化优先于「表数量少」。Intent 表只服务注册验证，生命周期与
challenge 严格一致，成功后立即删除行。

### 2.2 Refresh token 存储 → SHA-256 hex + 唯一索引

Token 是 32 随机字节（256-bit 熵），SHA-256 足以抗离线推导且查询快；与 6 位验证码不同，
无需慢哈希。改用定长 `char(64)` + UNIQUE 后，可用哈希直接定位会话，避免明文入库。

### 2.3 验证码哈希 → PBKDF2 自描述串

6 位码仅约 20-bit 熵，必须抗离线爆破；沿用 `PasswordHasher` 的
`pbkdf2-sha256$<iterations>$<salt>$<hash>` 自描述格式（兼容旧 bcrypt 校验）。
不引入 pepper：密钥轮换会打断历史 challenge 验证，收益不抵成本。

### 2.4 轮换重放检测 → future plan（本期不建列）

原方案只有 `revoked_at` / `replaced_by_token_id`：重放已撤销 token 仅判「无效」。
安全增强方案是新增 `family_id`（会话族），检测到重放即撤销整族——**列入 §8，本期不实现**。

### 2.5 Challenge 唯一性与可空 user_id

- 不为 `(email, purpose)` 建唯一约束，否则无法重发挑战；改由 `resend_available_at` 限频。
- 注册前挑战没有用户：旧实现用空串 `user_id`，本设计改为 **nullable FK**。
- 每次验证**按 `challenge_id` 精确查询**（历史坑见 [评审](../review/2026.11.4.1.md) #10/#11）。

### 2.6 ID 与时间类型（双 provider 兼容）

| 项 | 约定 |
|---|---|
| ID | `varchar(64)`，存 32 位小写 hex（与 `users.id` / `Guid.NewGuid().ToString("N")` 一致） |
| 时间 | UTC `DateTime` + `UtcText` converter：SQLite 存文本、PostgreSQL 存 timestamptz |
| 枚举 | `varchar(32)` + EF `HasCheckConstraint`（purpose 等） |
| 文本 | PostgreSQL `text` / SQLite `TEXT`，统一由 EF fluent API 映射 |

## 3. 模型总览（ER）

```
users (1) ──< auth_devices            (user_id FK, CASCADE)
users (1) ──< auth_refresh_tokens      (user_id FK, CASCADE)
users (0..1) ──< auth_email_challenges (user_id FK 可空, CASCADE；注册挑战为 null)
auth_email_challenges (1) ──0..1 auth_registration_intents
                              (challenge_id FK, CASCADE；仅 purpose=register_with_email)
auth_devices (0..1) ──< auth_refresh_tokens (device_id FK, SET NULL)
```

写入权：迁移期与切流后 Auth 相关表**只允许 .NET 写入**；Go 引擎不再写这些表
（Go Auth 代码已清空）。

## 4. 表定义

### 4.1 `auth_devices`

| 列 | 类型 | 约束 | 说明 |
|---|---|---|---|
| `id` | varchar(64) | PK | 32-hex |
| `user_id` | varchar(64) | NOT NULL, FK→`users(id)` ON DELETE CASCADE | 所属用户 |
| `device_fingerprint` | varchar(255) | NOT NULL | 客户端指纹（非秘密） |
| `device_name` | varchar(255) | NULL | |
| `user_agent` | text | NULL | 审计 |
| `ip_address` | varchar(64) | NULL | 审计 |
| `last_seen_at` | datetime | NOT NULL | 每次登录更新 |
| `trusted_at` | datetime | NULL | null=未信任 |
| `created_at` / `updated_at` | datetime | NOT NULL | 新增 `updated_at` |

**索引**：`UNIQUE (user_id, device_fingerprint)`（防重复设备）、`INDEX (user_id)`。

### 4.2 `auth_refresh_tokens`

| 列 | 类型 | 约束 | 说明 |
|---|---|---|---|
| `id` | varchar(64) | PK | |
| `user_id` | varchar(64) | NOT NULL, FK→`users(id)` CASCADE | |
| `token_hash` | char(64) | NOT NULL, **UNIQUE** | SHA-256 hex，禁止明文 |
| `device_id` | varchar(64) | NULL, FK→`auth_devices(id)` SET NULL | 可空（无设备上下文的 token） |
| `expires_at` | datetime | NOT NULL | 30 天 |
| `created_at` | datetime | NOT NULL | |
| `revoked_at` | datetime | NULL | 轮换/登出写入 |
| `replaced_by_token_id` | varchar(64) | NULL | 轮换链；不加外键以避免环 |

**索引**：`(user_id)`、`(expires_at)`（过期清理）。
**本期不含 `family_id`**（见 §8）。

### 4.3 `auth_email_challenges`

| 列 | 类型 | 约束 | 说明 |
|---|---|---|---|
| `id` | varchar(64) | PK | 对外暴露的 `challenge_id` |
| `user_id` | varchar(64) | **NULL**, FK→`users(id)` CASCADE | 注册挑战为 null |
| `email` | varchar(320) | NOT NULL | 已 Trim+Lower 归一化 |
| `purpose` | varchar(32) | NOT NULL, CHECK ∈ {`register_with_email`, `login_new_device`} | |
| `code_hash` | text | NOT NULL | PBKDF2 自描述串（**仅此处存验证码哈希**） |
| `device_fingerprint` | varchar(255) | NULL | 仅登录挑战写入 |
| `attempt_count` | int | NOT NULL DEFAULT 0 | 上限 5 在代码层 |
| `cooldown_until` | datetime | NULL | 第 5 次失败置 now+15min |
| `resend_available_at` | datetime | NULL | 重发限频 |
| `expires_at` | datetime | NOT NULL | 15 分钟 |
| `verified_at` | datetime | NULL | 成功校验标记 |
| `created_at` | datetime | NOT NULL | |

**索引**：`(email, purpose)`、`(user_id)`、`(expires_at)`、`(device_fingerprint)`。
**不含 `payload_json`**（见 §2.1）。

### 4.4 `auth_registration_intents`（新增，凭证隔离）

| 列 | 类型 | 约束 | 说明 |
|---|---|---|---|
| `id` | varchar(64) | PK | |
| `challenge_id` | varchar(64) | NOT NULL, **UNIQUE**, FK→`auth_email_challenges(id)` CASCADE | 与挑战 1:1 |
| `username` | varchar(64) | NOT NULL | 待创建账号名 |
| `email` | varchar(320) | NOT NULL | 与挑战同值（冗余便于核对） |
| `password_hash` | text | NOT NULL | **仅此处存密码材料**；PBKDF2 / 兼容 bcrypt |
| `created_at` | datetime | NOT NULL | |

**生命周期**：随 `register/with-email` 与挑战同事务创建 → `verify-email` 按 `challenge_id`
读回、建用户后**立即删除** → challenge 过期清理时级联删除。
**禁止操作**：日志/接口/遥测输出 `password_hash`；不得把该列复制到其他表。

## 5. 数据生命周期与流程映射

| 流程 | 读/写 |
|---|---|
| `register/with-email` | 查重 → 写 `auth_email_challenges`（code_hash）+ `auth_registration_intents`（password_hash）→ 发信 |
| `register/verify-email` | 按 ID 读 challenge → 过期/已验证/尝试次数校验 → 比对 code_hash → 读 intent → 建 users → 删 intent → 标记 verified → 签 token（写 refresh 表） |
| `login` | 密码校验 → 信任设备查 `auth_devices` → 新设备则建 `login_new_device` challenge（**不建 intent**）；否则 upsert 设备 + 签 token |
| `login/verify-email` | 按 ID 校验 challenge → 更新 `trusted_at` → 签 token |
| `refresh` | 按 `token_hash` 查 → 旧 token 写 `revoked_at`/`replaced_by_token_id` → 新 token 入库 |
| `logout` / `logout-all` | 按 token / user_id 写 `revoked_at`（用索引，禁止 KEYS 式全扫） |
| 清理任务 | 删除过期 challenge（级联 intent）、过期 refresh、久未使用设备 |

## 6. EF Core 落地要点

1. `VerseDbContext` 注册 4 个 `DbSet`；实体放置 `Verse.Data.Entities`（或 Auth 模块内由
   Data 引用），用 `[Table]`/`[Column]` 或 Fluent API 固定 snake_case 列名。
2. 补齐现有 `Models.cs` 缺口：`RefreshToken.TokenHash`、`EmailChallenge.CodeHash` 已存在需
   在新实体中保留；**移除**旧的载荷字段设想，改由 Intent 实体承载。
3. `EnsureCreated` **不会改写既有表**——新增表/列/索引必须走显式 EF migration。
4. 双 provider：SQLite（lite）与 PostgreSQL（production）必须使用同一套 converter 与
   CHECK 定义，单测分别跑一遍。
5. 安全约束：token 明文只在签发瞬间存在内存；验证码明文只在发信瞬间存在内存；
   任何持久化列不得出现明文；日志脱敏沿用现有规约。

## 7. 测试与验收

- 约束测试：`token_hash` 唯一、`(user_id, device_fingerprint)` 唯一、intent↔challenge 1:1、
  cascade 删除有效。
- 凭证隔离测试：challenge 表实体**不含**密码字段；intent 表实体**不含**验证码字段。
- 流程测试：注册验证成功即删 intent；5 次失败冷却；按 ID 隔离并发 challenge 不串号；
  refresh 轮换旧 token 立废；logout-all 撤销该用户全部会话。
- Provider 一致性：同一套 EF migration 在 SQLite 与 PostgreSQL 均可应用（PG 需测试库）。

## 8. Future Plan（入选设计、本期不实施）

### 8.1 `auth_refresh_tokens.family_id`（重放检测）

| 项 | 计划 |
|---|---|
| 列 | `family_id varchar(64) NOT NULL` + `INDEX (family_id)`；首次登录生成，轮换继承 |
| 规则 | 出示已撤销 token → 视为重放 → 撤销该 family 全部 token + 强制重新登录 |
| 触发条件 | refresh 轮换链路出现「旧 token 二次使用」告警，或安全评审要求提升会话等级 |
| 验收 | 重放单 token 只失效该 family，不影响其他设备会话；审计日志记录 family_id |

### 8.2 `auth_event_outbox`（事件最终一致）

预留 `id` / `aggregate_type` / `aggregate_id` / `event_type` / `payload_json` /
`created_at` / `published_at`（nullable）+ `(published_at, created_at)` 索引；
用于 `user.registered` / `auth.login` / `auth.refresh` 可靠投递到 Go EventBus。
待事件桥接方案拍板后建表。

### 8.3 不在本文范围

pgvector 向量列、River 队列表、CJK FTS 配置见 [SQL 目标架构](../sql/target-architecture.md)
与 [迁移路线](../sql/migration.md)；这些表与 Auth 无字段关联，另案设计。

## 9. 风险与未决项

1. **旧数据迁移**：若生产已有 refresh/challenge 行，明文 token → SHA-256 回填需可读到
   明文；challenge 的 `code_hash` 可原样沿用（bcrypt/PBKDF2 双格式兼容）。
2. **共用库期单写**：Auth 表只能 .NET 写；Go `user` 模块不得改 `users` 的密码/邮箱字段。
3. **Intent 留存**：验证失败/过期 challenge 的 intent 行必须有清理任务，避免密码哈希长期滞留。
4. **时钟**：所有比较用 UTC；`expires_at` / `cooldown_until` 禁止用本地时间写入。

## 10. 相关文档

- [Auth 迁移方案（§4 写入权、§6 流程）](./auth-to-dotnet.md)
- [技术栈审计（S5/S5b 路线）](../architecture/tech-stack-audit.md)
- [SQL 现状盘点](../sql/current-state.md) · [候选评估](../sql/options.md) · [目标架构](../sql/target-architecture.md) · [迁移路线](../sql/migration.md)
- [shen 安全修复评审（challenge 按 ID 查询）](../review/2026.11.4.1.md)
- [VerseDbContext](../../core/src/Verse.Data/VerseDbContext.cs) · [Auth Models](../../core/src/Verse.Modules/Verse.Module.Auth/Models.cs)
