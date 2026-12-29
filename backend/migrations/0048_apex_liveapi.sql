-- 与启动时 AutoMigrate 的两个新表一致。仅供采用手工迁移的已有站点使用。
-- 不导入测试数据，不保存完整的游戏连接地址、房间标识或选手身份。
CREATE TABLE IF NOT EXISTS apex_clients (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL,
    label varchar(48) NOT NULL,
    token_hash varchar(64) NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz,
    updated_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_apex_clients_token_hash ON apex_clients (token_hash);
CREATE INDEX IF NOT EXISTS idx_apex_clients_owner_id ON apex_clients (owner_id);

CREATE TABLE IF NOT EXISTS apex_plans (
    tournament_id uuid PRIMARY KEY,
    revision bigint NOT NULL,
    content jsonb NOT NULL,
    updated_by uuid NOT NULL,
    updated_at timestamptz,
    CONSTRAINT fk_apex_plans_tournament FOREIGN KEY (tournament_id)
        REFERENCES tournaments(id) ON DELETE CASCADE
);
