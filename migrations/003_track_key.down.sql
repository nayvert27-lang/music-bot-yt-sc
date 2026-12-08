DROP INDEX IF EXISTS idx_audio_cache_track_key;
ALTER TABLE audio_cache DROP COLUMN IF EXISTS track_key;
