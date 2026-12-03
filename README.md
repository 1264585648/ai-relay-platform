# AI Relay Hub — 官Key / 订阅跑付号收单中转与结算平台 (MVP)

基于 **Go (Gin + GORM)** + **React 18 (Vite + Tailwind CSS)** 搭建的完整可运行 MVP，打通了从**用户注册 → 发展代理级差定价 → 多上游询价与比价路由 → 上号/上Key（加密去重） → 同步上游（支持轻反代虚拟Key / 直推） → 定时轮询消耗 → 复式账本自动分润与 T+N 提现结算**的完整闭环。

## 目录结构

```text
ai-relay-platform/
├── docs/
│   └── postgres_schema.sql      # 生产级 PostgreSQL DDL（NUMERIC(18,6) 金融精度）
├── backend/                     # Go 后端服务（内含 2 个真实 HTTP Mock 上游台子 + New-API 适配器）
│   ├── cmd/server/main.go
│   └── internal/
│       ├── adapter/             # UpstreamAdapter 接口：mock_http / new_api / local_proxy（阶段二直连大厂）
│       ├── crypto/              # AES-256-GCM 凭证加密 + HMAC-SHA256 查重指纹 + JWT
│       ├── database/            # 纯 Go SQLite（免 CGO）+ PostgreSQL 双支持 & 种子数据
│       ├── handler/             # RESTful API 控制器
│       ├── mockupstream/        # 内置 2 个模拟上游台子（动态报价、接单、模拟消耗、下架）
│       ├── model/               # 核心领域模型
│       └── service/             # 代理分销、比价路由、资源调度、复式账本、后台轮询引擎
└── frontend/                    # React + TypeScript + Tailwind 多角色工作台
```

## 快速启动

### 1. 启动后端（端口 8080）
```powershell
cd D:\projects\ai-relay-platform\backend
.\server.exe
# 或使用 go run ./cmd/server
```

### 2. 启动前端（端口 5173）
```powershell
cd D:\projects\ai-relay-platform\frontend
pnpm dev
```
打开浏览器访问 `http://localhost:5173`。

## 默认体验账号

| 角色 | 用户名 | 密码 | 邀请码 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| **平台运营** | `admin` | `admin123` | `ADMIN001` | 上游接入管理、T+N 结算解冻、提现打款审核、平台毛利看板 |
| **代理商** | `agent_alpha` | `agent123` | `AGENT888` | 发展下级、配置级差单价（每美元赚取差价佣金） |
| **供货商** | `supplier_demo` | `user123` | `SUP001` | 绑定在 `agent_alpha` 名下，提交官 Key / 订阅号并查看收益提现 |

## 推荐端到端体验路径
1. 用 `supplier_demo` 登录 → 进入 **「上号 / 资源池」** → 点击「生成测试凭证」→「提交并上号」（系统自动验活、查重、比价并同步至最优上游）。
2. 点击 **「手动轮询一次消耗金额」**（或等待后台 20 秒自动轮询），观察消耗 USD 与收益 CNY 实时增长。
3. 切换 `agent_alpha` 登录 → 进入 **「账本与结算」**，可以看到自动拆出的**代理级差佣金流水**。
4. 切换 `admin` 登录 → 进入 **「账本与结算」**，点击 **「运营一键执行 T+N 结算解冻」**，查看平台毛利，并审核下级提交的提现单。
