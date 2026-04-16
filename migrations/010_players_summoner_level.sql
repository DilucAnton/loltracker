ALTER TABLE players
ADD COLUMN IF NOT EXISTS summoner_level INTEGER;

CREATE INDEX IF NOT EXISTS idx_players_summoner_level
ON players(summoner_level);
