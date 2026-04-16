ALTER TABLE player_champion_stats
ADD COLUMN IF NOT EXISTS period_type TEXT;

UPDATE player_champion_stats
SET period_type = 'season_2026'
WHERE period_type IS NULL;

ALTER TABLE player_champion_stats
ALTER COLUMN period_type SET NOT NULL;

DROP INDEX IF EXISTS idx_player_champion_stats_player_id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_player_champion_stats_unique
ON player_champion_stats(player_id, champion_name, period_type);

CREATE INDEX IF NOT EXISTS idx_player_champion_stats_player_period
ON player_champion_stats(player_id, period_type);