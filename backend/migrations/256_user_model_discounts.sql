CREATE TABLE IF NOT EXISTS user_model_discounts (
    user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    policy jsonb NOT NULL CHECK (jsonb_typeof(policy) = 'object'),
    updated_at timestamptz NOT NULL DEFAULT now()
);
