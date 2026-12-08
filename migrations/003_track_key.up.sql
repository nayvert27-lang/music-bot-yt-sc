ALTER TABLE audio_cache ADD COLUMN IF NOT EXISTS track_key TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_audio_cache_track_key ON audio_cache (track_key) WHERE track_key <> '';
