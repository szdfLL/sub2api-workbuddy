-- One immutable award per verified regional identity, even after account removal.
CREATE TABLE IF NOT EXISTS workbuddy_contributions (
    region text NOT NULL CHECK (region IN ('cn', 'global')),
    uid text NOT NULL CHECK (btrim(uid) <> ''),
    user_id bigint REFERENCES users(id) ON DELETE SET NULL,
    account_id bigint UNIQUE REFERENCES accounts(id) ON DELETE SET NULL,
    points smallint NOT NULL DEFAULT 1 CHECK (points = 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (region, uid)
);

CREATE INDEX IF NOT EXISTS workbuddy_contributions_user_id_idx
    ON workbuddy_contributions(user_id);
