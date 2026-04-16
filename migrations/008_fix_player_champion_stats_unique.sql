ALTER TABLE player_champion_stats
DROP CONSTRAINT IF EXISTS player_champion_stats_player_id_champion_name_key;

DROP INDEX IF EXISTS player_champion_stats_player_id_champion_name_key;

DROP INDEX IF EXISTS idx_player_champion_stats_unique;

CREATE UNIQUE INDEX IF NOT EXISTS idx_player_champion_stats_unique
ON player_champion_stats(player_id, champion_name, period_type);

CREATE INDEX IF NOT EXISTS idx_player_champion_stats_player_period
ON player_champion_stats(player_id, period_type);