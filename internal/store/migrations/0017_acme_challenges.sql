CREATE TABLE acme_challenge_intents (
    id TEXT PRIMARY KEY NOT NULL,
    host TEXT NOT NULL,
    zone_id TEXT NOT NULL,
    record_name TEXT NOT NULL,
    txt_value TEXT NOT NULL,
    order_url TEXT NOT NULL,
    record_id TEXT,
    state TEXT NOT NULL CHECK (state IN ('open', 'closed')),
    created_at TEXT NOT NULL,
    closed_at TEXT,
    cleanup_attempts INTEGER NOT NULL DEFAULT 0,
    next_cleanup_at TEXT
);
CREATE INDEX acme_challenge_intents_open ON acme_challenge_intents(state);
