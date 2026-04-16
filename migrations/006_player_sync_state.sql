CREATE TABLE IF NOT EXISTS player_sync_state (
    player_id BIGINT PRIMARY KEY REFERENCES players(id) ON DELETE CASCADE,
    last_match_sync_at TIMESTAMPTZ,
    last_full_match_scan_at TIMESTAMPTZ,
    champion_stats_updated_at TIMESTAMPTZ,
    activity_stats_updated_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);