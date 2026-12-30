CREATE TABLE IF NOT EXISTS user_risk_flags (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    marked_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS user_risk_requests (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    prompt TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS user_risk_requests_recent ON user_risk_requests(user_id, id DESC);
CREATE INDEX IF NOT EXISTS user_risk_requests_expiry ON user_risk_requests(created_at);
