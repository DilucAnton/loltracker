ALTER TABLE players
ADD COLUMN IF NOT EXISTS summoner_id TEXT;

CREATE INDEX IF NOT EXISTS idx_players_summoner_id
ON players(summoner_id);
