CREATE TABLE IF NOT EXISTS leaderboard_current (
    player_id BIGINT PRIMARY KEY REFERENCES players(id) ON DELETE CASCADE,
    queue_type TEXT NOT NULL,
    tier TEXT NOT NULL,
    lp INTEGER NOT NULL,
    wins INTEGER NOT NULL,
    losses INTEGER NOT NULL,
    win_rate DOUBLE PRECISION NOT NULL,
    rank_position INTEGER NOT NULL,
    last_synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS leaderboard_history (
    id BIGSERIAL PRIMARY KEY,
    player_id BIGINT REFERENCES players(id) ON DELETE CASCADE,
    queue_type TEXT NOT NULL,
    tier TEXT NOT NULL,
    lp INTEGER NOT NULL,
    wins INTEGER NOT NULL,
    losses INTEGER NOT NULL,
    win_rate DOUBLE PRECISION NOT NULL,
    rank_position INTEGER NOT NULL,
    snapshot_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE players
    ADD COLUMN IF NOT EXISTS last_seen_in_leaderboard_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS riot_name_source TEXT;

CREATE INDEX IF NOT EXISTS idx_leaderboard_current_rank
    ON leaderboard_current(queue_type, rank_position);

CREATE INDEX IF NOT EXISTS idx_leaderboard_history_player_id
    ON leaderboard_history(player_id);

CREATE INDEX IF NOT EXISTS idx_leaderboard_history_snapshot_at
    ON leaderboard_history(snapshot_at);

CREATE INDEX IF NOT EXISTS idx_players_last_seen
    ON players(last_seen_in_leaderboard_at);