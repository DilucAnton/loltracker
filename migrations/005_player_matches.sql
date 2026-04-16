CREATE TABLE IF NOT EXISTS player_matches (
    id BIGSERIAL PRIMARY KEY,
    player_id BIGINT NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    match_id TEXT NOT NULL,
    queue_id INTEGER NOT NULL,
    champion_name TEXT NOT NULL,
    win BOOLEAN NOT NULL,
    kills INTEGER NOT NULL DEFAULT 0,
    deaths INTEGER NOT NULL DEFAULT 0,
    assists INTEGER NOT NULL DEFAULT 0,
    game_end_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (player_id, match_id)
);

CREATE INDEX IF NOT EXISTS idx_player_matches_player_id
ON player_matches(player_id);

CREATE INDEX IF NOT EXISTS idx_player_matches_game_end_at
ON player_matches(game_end_at DESC);

CREATE INDEX IF NOT EXISTS idx_player_matches_queue_id
ON player_matches(queue_id);