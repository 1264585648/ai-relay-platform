-- Production PostgreSQL DDL for AI Relay & Sourcing Platform (v2.0)
-- Currency amounts use NUMERIC(18, 6) for exact financial precision.

CREATE TABLE users (
    id              BIGSERIAL PRIMARY KEY,
    username        VARCHAR(64) NOT NULL UNIQUE,
    password_hash   VARCHAR(255) NOT NULL,
    role            VARCHAR(24) NOT NULL DEFAULT 'supplier', -- admin | agent | supplier
    parent_id       BIGINT REFERENCES users(id),
    ancestor_path   VARCHAR(255) NOT NULL DEFAULT '0/',
    invite_code     VARCHAR(32) NOT NULL UNIQUE,
    status          VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_users_parent ON users(parent_id);
CREATE INDEX idx_users_ancestor_path ON users(ancestor_path);

CREATE TABLE platform_pricings (
    id              BIGSERIAL PRIMARY KEY,
    resource_type   VARCHAR(32) NOT NULL UNIQUE,
    display_name    VARCHAR(64) NOT NULL,
    category        VARCHAR(24) NOT NULL, -- api_key | cloud_iam | sub_account
    pricing_mode    VARCHAR(24) NOT NULL DEFAULT 'cny_per_usd',
    discount_pct    NUMERIC(8, 4) NOT NULL DEFAULT 0,
    exchange_rate   NUMERIC(10, 4) NOT NULL DEFAULT 6.72,
    base_buy_price  NUMERIC(18, 6) NOT NULL,
    guide           TEXT,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE price_change_logs (
    id              BIGSERIAL PRIMARY KEY,
    scope           VARCHAR(24) NOT NULL DEFAULT 'platform', -- platform | agent
    agent_id        BIGINT REFERENCES users(id),
    resource_type   VARCHAR(32) NOT NULL,
    old_price       NUMERIC(18, 6) NOT NULL,
    new_price       NUMERIC(18, 6) NOT NULL,
    reason          VARCHAR(255),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_price_change_logs_rt ON price_change_logs(resource_type, created_at DESC);

CREATE TABLE announcements (
    id              BIGSERIAL PRIMARY KEY,
    title           VARCHAR(128) NOT NULL,
    content         TEXT NOT NULL,
    level           VARCHAR(16) NOT NULL DEFAULT 'info', -- info | warning | urgent
    active          BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE agent_pricing_rules (
    id              BIGSERIAL PRIMARY KEY,
    agent_id        BIGINT NOT NULL REFERENCES users(id),
    resource_type   VARCHAR(32) NOT NULL,
    sub_price       NUMERIC(18, 6) NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (agent_id, resource_type)
);

CREATE TABLE upstreams (
    id                      BIGSERIAL PRIMARY KEY,
    name                    VARCHAR(64) NOT NULL UNIQUE,
    adapter_type            VARCHAR(32) NOT NULL, -- mock_http | new_api | local_proxy | lk999_openapi | g1_supplier | starcalc_004
    sync_mode               VARCHAR(24) NOT NULL DEFAULT 'proxy', -- proxy | push
    endpoint                VARCHAR(255) NOT NULL,
    encrypted_credential    TEXT,
    credit_limit            NUMERIC(18, 6) NOT NULL DEFAULT 10000,
    unsettled_amount        NUMERIC(18, 6) NOT NULL DEFAULT 0,
    credit_score            NUMERIC(5, 2) NOT NULL DEFAULT 90,
    settlement_cycle_days   INT NOT NULL DEFAULT 1,
    status                  VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE upstream_quotes (
    id              BIGSERIAL PRIMARY KEY,
    upstream_id     BIGINT NOT NULL REFERENCES upstreams(id),
    upstream_name   VARCHAR(64),
    resource_type   VARCHAR(32) NOT NULL,
    pricing_mode    VARCHAR(24) NOT NULL DEFAULT 'cny_per_usd',
    discount_pct    NUMERIC(8, 4) NOT NULL DEFAULT 0,
    exchange_rate   NUMERIC(10, 4) NOT NULL DEFAULT 6.72,
    buy_price       NUMERIC(18, 6) NOT NULL,
    demand_quota    INT NOT NULL DEFAULT 0,
    filled_quota    INT NOT NULL DEFAULT 0,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (upstream_id, resource_type)
);

CREATE TABLE proxy_nodes (
    id                BIGSERIAL PRIMARY KEY,
    user_id           BIGINT NOT NULL REFERENCES users(id),
    protocol          VARCHAR(16) NOT NULL DEFAULT 'socks5',
    address           VARCHAR(255) NOT NULL UNIQUE,
    region            VARCHAR(32) NOT NULL DEFAULT 'US',
    status            VARCHAR(24) NOT NULL DEFAULT 'idle', -- idle | bound | unhealthy
    bound_resource_id BIGINT,
    last_checked_at   TIMESTAMPTZ,
    failure_count     INT NOT NULL DEFAULT 0,
    last_error        VARCHAR(255),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE resources (
    id                   BIGSERIAL PRIMARY KEY,
    user_id              BIGINT NOT NULL REFERENCES users(id),
    username             VARCHAR(64),
    resource_type        VARCHAR(32) NOT NULL,
    category             VARCHAR(24) NOT NULL,
    masked_credential    VARCHAR(64) NOT NULL,
    fingerprint_hash     VARCHAR(64) NOT NULL UNIQUE, -- HMAC-SHA256 dedup
    encrypted_payload    TEXT NOT NULL,               -- AES-256-GCM encrypted key/token
    credential_file_name VARCHAR(255),
    declared_quota_usd   NUMERIC(18, 6) NOT NULL DEFAULT 0,
    tier                 VARCHAR(32),
    tpm                  INT NOT NULL DEFAULT 100000,
    rpm                  INT NOT NULL DEFAULT 60,
    concurrency          INT NOT NULL DEFAULT 8,
    account_mode         VARCHAR(24) NOT NULL DEFAULT 'normal',
    proxy_type           VARCHAR(24) NOT NULL DEFAULT 'bind_multi',
    proxy_region         VARCHAR(32) DEFAULT 'US',
    proxy_url            VARCHAR(255),
    upstream_method      VARCHAR(24) DEFAULT 'direct',
    remark               VARCHAR(255),
    status               VARCHAR(24) NOT NULL DEFAULT 'submitted',
    status_message       VARCHAR(255),
    current_upstream_id  BIGINT REFERENCES upstreams(id),
    upstream_name        VARCHAR(64),
    upstream_channel_id  VARCHAR(128),
    virtual_key          VARCHAR(128),
    sync_mode            VARCHAR(24),
    matched_up_price     NUMERIC(18, 6) NOT NULL DEFAULT 0,
    total_consumed_usd   NUMERIC(18, 6) NOT NULL DEFAULT 0,
    total_earned_cny     NUMERIC(18, 6) NOT NULL DEFAULT 0,
    last_polled_at       TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_resources_user_status ON resources(user_id, status);
CREATE INDEX idx_resources_upstream ON resources(current_upstream_id, status);
CREATE INDEX idx_resources_virtual_key ON resources(virtual_key);

CREATE TABLE resource_dispatch_logs (
    id              BIGSERIAL PRIMARY KEY,
    resource_id     BIGINT NOT NULL REFERENCES resources(id),
    upstream_id     BIGINT NOT NULL REFERENCES upstreams(id),
    upstream_name   VARCHAR(64),
    action          VARCHAR(24) NOT NULL,
    matched_price   NUMERIC(18, 6),
    router_score    NUMERIC(10, 4),
    reason          VARCHAR(255),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE usage_records (
    id                  BIGSERIAL PRIMARY KEY,
    resource_id         BIGINT NOT NULL REFERENCES resources(id),
    user_id             BIGINT NOT NULL REFERENCES users(id),
    upstream_id         BIGINT NOT NULL REFERENCES upstreams(id),
    idempotency_key     VARCHAR(128) NOT NULL UNIQUE,
    prev_total_usd      NUMERIC(18, 6) NOT NULL,
    curr_total_usd      NUMERIC(18, 6) NOT NULL,
    delta_usd           NUMERIC(18, 6) NOT NULL,
    upstream_price      NUMERIC(18, 6) NOT NULL,
    gross_cny           NUMERIC(18, 6) NOT NULL,
    supplier_cny        NUMERIC(18, 6) NOT NULL,
    agent_commission    NUMERIC(18, 6) NOT NULL,
    platform_profit     NUMERIC(18, 6) NOT NULL,
    input_tokens        BIGINT NOT NULL DEFAULT 0,
    output_tokens       BIGINT NOT NULL DEFAULT 0,
    cache_tokens        BIGINT NOT NULL DEFAULT 0,
    clawback_cny        NUMERIC(18, 6) NOT NULL DEFAULT 0,
    settlement_status   VARCHAR(24) NOT NULL DEFAULT 'pending', -- pending | settled | clawed_back
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE ledger_accounts (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL, -- 0 = platform
    account_type    VARCHAR(24) NOT NULL, -- pending | available | withdrawing | platform
    balance         NUMERIC(18, 6) NOT NULL DEFAULT 0,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, account_type)
);

CREATE TABLE ledger_entries (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL,
    account_type    VARCHAR(24) NOT NULL,
    direction       VARCHAR(12) NOT NULL, -- credit | debit
    amount          NUMERIC(18, 6) NOT NULL,
    balance_after   NUMERIC(18, 6) NOT NULL,
    biz_type        VARCHAR(32) NOT NULL,
    ref_id          VARCHAR(64),
    remark          VARCHAR(255),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_ledger_entries_user ON ledger_entries(user_id, created_at DESC);

CREATE TABLE withdrawals (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id),
    username        VARCHAR(64),
    amount          NUMERIC(18, 6) NOT NULL,
    channel         VARCHAR(32) NOT NULL,
    payout_address  VARCHAR(255) NOT NULL,
    status          VARCHAR(24) NOT NULL DEFAULT 'pending',
    tx_hash         VARCHAR(128),
    remark          VARCHAR(255),
    reviewed_by     BIGINT REFERENCES users(id),
    reviewed_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
