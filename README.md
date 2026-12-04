# AI Relay Hub v2 — 官Key / 云IAM / 订阅号 收单中转、比价与结算平台

Go (Gin + GORM) + React 18 (Vite + Tailwind)。打通：用户注册 → 多级代理级差定价 → 多上游询价比价 → 上号（加密、去重、测活）→ 同步上游（轻反代虚拟 Key / 直推）→ 计量与轮询 → 对账 → 复式账本分润 → T+N 解冻 → 提现。

## 快速启动

```powershell
# 后端 (8080)：内置 SQLite + 2 个仿真上游 + 仿真 LLM，零配置
cd backend; go run ./cmd/server

# 前端 (5173)
cd frontend; pnpm install; pnpm dev
```

| 角色 | 用户名 / 密码 | 说明 |
| :--- | :--- | :--- |
| 平台运营 | `admin` / `admin123` | 上游配置与连通测试、T+N 解冻、冲正扣款、提现审核、代理探活 |
| 代理商 | `agent_alpha` / `agent123` | 邀请码 `AGENT888`，配置下级级差单价 |
| 供货商 | `supplier_demo` / `user123` | 批量上号、查看收益与提现 |

## 核心设计

### 计量口径（避免重复入账）
| 同步模式 | 权威计量来源 | 上游上报数据的作用 |
| :--- | :--- | :--- |
| `proxy` 轻反代（官 Key） | 本平台 `/v1` 网关逐请求计量（Token → USD） | **只做对账**：存入 `upstream_reported_usd`，少报超阈值即 `reconcile_alert` 并写审计日志 |
| `push` 直推（订阅号/IAM/上游不支持反代） | 定时轮询上游累计消耗快照 | 直接入账 |

- 所有入账都在事务内对资源行加锁后计算增量（`RecordIncrementalUsage` / 快照模式自动求差），并发请求不会丢更新或重复记账；支持幂等键（网关可透传客户端 `Idempotency-Key`）。
- SQLite 下连接池限制为 1（单写者），生产使用 PostgreSQL（`SELECT ... FOR UPDATE`）。
- 改派到新上游时记录 `reconcile_base_usd`，避免累计值与新上游计数器比较产生误报。

### 轻反代网关
`POST /v1/chat/completions` · `/v1/responses` · `/v1/messages`（`Authorization: Bearer sk-relay-...` 或 `x-api-key`）。网关解密真实 Key、经资源绑定代理（HTTP/SOCKS5）转发，支持 SSE 流式（Anthropic 的 input/output token 分散在不同事件中，已合并计量）。真实 Key 不会离开本平台。

开发模式（`ENABLE_MOCK_SERVERS=true` 且未设置 `RELAY_PROXY_BASE_URL`）下网关流量走内置仿真 LLM `/mock-llm/v1/*`；仿真上游 A 会真的拿虚拟 Key 调用网关，并**故意少报 10%**，用于演示对账告警。

### 上游适配器
| Adapter | 对接对象 | 能力 |
| :--- | :--- | :--- |
| `lk999_openapi` | token.lk999.ai `/api/v1/openapi` | 官 Key / Vertex ADC / Bedrock / Azure 上号，metrics 状态同步，bill 账单 |
| `g1_supplier` | gm.agentdata.vip `/api/supplier`（`yfp_` Key） | RT / 文件导入、Kiro 多凭证、diagnose、用量、下架 |
| `starcalc_004` | 004.console.gold | 登录会话缓存、空位查询、SK 上号、树状结算对账（拒绝 SOCKS5） |
| `new_api` | New-API / One-API | 渠道创建、`used_quota/500000` 计量 |
| `local_proxy` | 阶段二自营号池 | 直连大厂预留 |

种子数据中的真实上游为 `standby` 模板：运营在「上游台子」卡片点 **配置** 填入 Base URL 与凭证（AES-256-GCM 加密存储）→ **测连通** → **启用**。

## 主要配置（`.env` 或环境变量）
| 变量 | 默认 | 说明 |
| :--- | :--- | :--- |
| `APP_ENV` | development | `production` 时强制校验密钥强度 |
| `DB_DRIVER` / `DB_DSN` | sqlite / ai_relay.db | 生产用 `postgres`，DDL 见 `docs/postgres_schema.sql` |
| `JWT_SECRET` / `MASTER_ENCRYPT_KEY` / `FINGERPRINT_SECRET` | 开发默认值 | 生产必须替换（加密主密钥 32 字节） |
| `RELAY_PROXY_BASE_URL` | 空 | 网关统一转发地址；空则按厂商默认官方地址 |
| `RELAY_USE_MOCK_LLM` | true | 开发模式下无转发地址时使用仿真 LLM |
| `RECONCILE_TOLERANCE_PCT` / `RECONCILE_TOLERANCE_USD` | 3 / 0.5 | 少报超过 max(百分比, 金额) 告警 |
| `ENABLE_CREDENTIAL_PROBE` | false | 上号时真实测活 |
| `ENABLE_PROXY_HEALTH_CHECK` | false | 代理定时探活与故障迁移 |
| `POLL_INTERVAL_SEC` / `QUOTE_INTERVAL_SEC` | 20 / 30 | 轮询 / 询价周期 |

## 测试
```powershell
cd backend; go test ./...
```
包含：适配器协议、网关计量与流式合并、幂等重试、并发入账无丢失、快照去重、对账阈值、T+N 到期解冻、冲正、代理故障迁移、测活，以及一个启动完整服务的端到端用例（上号 → 轻反代派单 → 仿真上游经网关跑量 → 对账告警）。
