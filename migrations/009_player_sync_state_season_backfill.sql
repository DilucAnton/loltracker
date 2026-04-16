ALTER TABLE player_sync_state
ADD COLUMN IF NOT EXISTS season_backfill_offset INTEGER;

ALTER TABLE player_sync_state
ADD COLUMN IF NOT EXISTS season_backfill_matches_count INTEGER;

ALTER TABLE player_sync_state
ADD COLUMN IF NOT EXISTS season_backfill_status TEXT;

ALTER TABLE player_sync_state
ADD COLUMN IF NOT EXISTS season_backfill_last_run_at TIMESTAMPTZ;

ALTER TABLE player_sync_state
ADD COLUMN IF NOT EXISTS season_backfill_completed_at TIMESTAMPTZ;

UPDATE player_sync_state
SET season_backfill_offset = COALESCE(season_backfill_offset, 0),
    season_backfill_matches_count = COALESCE(season_backfill_matches_count, 0),
    season_backfill_status = COALESCE(season_backfill_status, 'pending')
WHERE season_backfill_offset IS NULL
   OR season_backfill_matches_count IS NULL
   OR season_backfill_status IS NULL;

ALTER TABLE player_sync_state
ALTER COLUMN season_backfill_offset SET DEFAULT 0;

ALTER TABLE player_sync_state
ALTER COLUMN season_backfill_offset SET NOT NULL;

ALTER TABLE player_sync_state
ALTER COLUMN season_backfill_matches_count SET DEFAULT 0;

ALTER TABLE player_sync_state
ALTER COLUMN season_backfill_matches_count SET NOT NULL;

ALTER TABLE player_sync_state
ALTER COLUMN season_backfill_status SET DEFAULT 'pending';

ALTER TABLE player_sync_state
ALTER COLUMN season_backfill_status SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_player_sync_state_backfill_completed
ON player_sync_state(season_backfill_completed_at);

CREATE INDEX IF NOT EXISTS idx_player_sync_state_backfill_last_run
ON player_sync_state(season_backfill_last_run_at);
