ALTER TABLE players
ADD COLUMN IF NOT EXISTS enrichment_disabled_until TIMESTAMPTZ;

ALTER TABLE players
ADD COLUMN IF NOT EXISTS enrichment_last_error TEXT;

CREATE INDEX IF NOT EXISTS idx_players_enrichment_disabled_until
ON players(enrichment_disabled_until);
