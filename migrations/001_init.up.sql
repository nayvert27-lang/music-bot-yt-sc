CREATE TABLE IF NOT EXISTS users (
    user_id    BIGINT PRIMARY KEY,
    source     TEXT NOT NULL DEFAULT 'soundcloud'
        CHECK (source IN ('soundcloud', 'youtube')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS audio_cache (
    track_url  TEXT PRIMARY KEY,
    file_id    TEXT NOT NULL,
    title      TEXT NOT NULL DEFAULT '',
    performer  TEXT NOT NULL DEFAULT '',
    duration   INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audio_cache_created_at ON audio_cache (created_at);
