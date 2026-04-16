CREATE TABLE IF NOT EXISTS players (
    id BIGSERIAL PRIMARY KEY,
    puuid TEXT UNIQUE,
    game_name TEXT,
    tag_line TEXT,
    profile_icon_id INTEGER,
    region TEXT NOT NULL DEFAULT 'RU',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS leaderboard_entries (
    id BIGSERIAL PRIMARY KEY,
    player_id BIGINT REFERENCES players(id) ON DELETE CASCADE,
    queue_type TEXT NOT NULL,
    tier TEXT NOT NULL,
    lp INTEGER NOT NULL,
    wins INTEGER NOT NULL,
    losses INTEGER NOT NULL,
    win_rate DOUBLE PRECISION NOT NULL,
    rank_position INTEGER NOT NULL,
    snapshot_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS sync_runs (
    id BIGSERIAL PRIMARY KEY,
    job_name TEXT NOT NULL,
    status TEXT NOT NULL,
    error_message TEXT,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_players_puuid
    ON players(puuid);

CREATE INDEX IF NOT EXISTS idx_leaderboard_entries_player_id
    ON leaderboard_entries(player_id);

CREATE INDEX IF NOT EXISTS idx_leaderboard_entries_snapshot_at
    ON leaderboard_entries(snapshot_at);

CREATE INDEX IF NOT EXISTS idx_leaderboard_entries_queue_type
    ON leaderboard_entries(queue_type);