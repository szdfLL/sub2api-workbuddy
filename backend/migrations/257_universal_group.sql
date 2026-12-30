CREATE TABLE IF NOT EXISTS universal_group_settings (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE
);
