package leaderboard

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"lol-leaderboard/internal/model"
)

type PlayerSyncState struct {
	PlayerID               int64
	LastMatchSyncAt        *time.Time
	LastFullMatchScanAt    *time.Time
	ChampionStatsUpdatedAt *time.Time
	ActivityStatsUpdatedAt *time.Time
	SeasonBackfillOffset   int
	SeasonBackfillStatus   string
	SeasonBackfillCount    int
	SeasonBackfillLastRun  *time.Time
	SeasonBackfillDoneAt   *time.Time
}

type PlayerSyncStateRepository struct {
	db *sql.DB
}

func NewPlayerSyncStateRepository(db *sql.DB) *PlayerSyncStateRepository {
	return &PlayerSyncStateRepository{db: db}
}

func (r *PlayerSyncStateRepository) GetByPlayerID(
	ctx context.Context,
	playerID int64,
) (*PlayerSyncState, error) {
	var state PlayerSyncState

	err := r.db.QueryRowContext(ctx, `
		SELECT
			player_id,
			last_match_sync_at,
			last_full_match_scan_at,
			champion_stats_updated_at,
			activity_stats_updated_at,
			COALESCE(season_backfill_offset, 0),
			COALESCE(season_backfill_status, 'pending'),
			COALESCE(season_backfill_matches_count, 0),
			season_backfill_last_run_at,
			season_backfill_completed_at
		FROM player_sync_state
		WHERE player_id = $1
		LIMIT 1
	`, playerID).Scan(
		&state.PlayerID,
		&state.LastMatchSyncAt,
		&state.LastFullMatchScanAt,
		&state.ChampionStatsUpdatedAt,
		&state.ActivityStatsUpdatedAt,
		&state.SeasonBackfillOffset,
		&state.SeasonBackfillStatus,
		&state.SeasonBackfillCount,
		&state.SeasonBackfillLastRun,
		&state.SeasonBackfillDoneAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("get player sync state: %w", err)
	}

	return &state, nil
}

func (r *PlayerSyncStateRepository) TouchMatchSync(
	ctx context.Context,
	playerID int64,
	now time.Time,
) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO player_sync_state (
			player_id,
			last_match_sync_at,
			updated_at
		)
		VALUES ($1, $2, NOW())
		ON CONFLICT (player_id) DO UPDATE
		SET last_match_sync_at = EXCLUDED.last_match_sync_at,
		    updated_at = NOW()
	`, playerID, now)
	if err != nil {
		return fmt.Errorf("touch match sync: %w", err)
	}

	return nil
}

func (r *PlayerSyncStateRepository) TouchFullMatchScan(
	ctx context.Context,
	playerID int64,
	now time.Time,
) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO player_sync_state (
			player_id,
			last_full_match_scan_at,
			updated_at
		)
		VALUES ($1, $2, NOW())
		ON CONFLICT (player_id) DO UPDATE
		SET last_full_match_scan_at = EXCLUDED.last_full_match_scan_at,
		    updated_at = NOW()
	`, playerID, now)
	if err != nil {
		return fmt.Errorf("touch full match scan: %w", err)
	}

	return nil
}

func (r *PlayerSyncStateRepository) TouchChampionStatsUpdate(
	ctx context.Context,
	playerID int64,
	now time.Time,
) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO player_sync_state (
			player_id,
			champion_stats_updated_at,
			updated_at
		)
		VALUES ($1, $2, NOW())
		ON CONFLICT (player_id) DO UPDATE
		SET champion_stats_updated_at = EXCLUDED.champion_stats_updated_at,
		    updated_at = NOW()
	`, playerID, now)
	if err != nil {
		return fmt.Errorf("touch champion stats update: %w", err)
	}

	return nil
}

func (r *PlayerSyncStateRepository) UpdateSeasonBackfillProgress(
	ctx context.Context,
	playerID int64,
	nextOffset int,
	addedMatches int,
	status string,
	now time.Time,
) error {
	if nextOffset < 0 {
		nextOffset = 0
	}
	if addedMatches < 0 {
		addedMatches = 0
	}
	if status == "" {
		status = "pending"
	}

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO player_sync_state (
			player_id,
			season_backfill_offset,
			season_backfill_matches_count,
			season_backfill_status,
			season_backfill_last_run_at,
			updated_at
		)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (player_id) DO UPDATE
		SET season_backfill_offset = EXCLUDED.season_backfill_offset,
		    season_backfill_matches_count = player_sync_state.season_backfill_matches_count + EXCLUDED.season_backfill_matches_count,
		    season_backfill_status = EXCLUDED.season_backfill_status,
		    season_backfill_last_run_at = EXCLUDED.season_backfill_last_run_at,
		    updated_at = NOW()
	`, playerID, nextOffset, addedMatches, status, now)
	if err != nil {
		return fmt.Errorf("update season backfill progress: %w", err)
	}

	return nil
}

func (r *PlayerSyncStateRepository) MarkSeasonBackfillCompleted(
	ctx context.Context,
	playerID int64,
	now time.Time,
) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO player_sync_state (
			player_id,
			season_backfill_status,
			season_backfill_last_run_at,
			season_backfill_completed_at,
			updated_at
		)
		VALUES ($1, 'completed', $2, $2, NOW())
		ON CONFLICT (player_id) DO UPDATE
		SET season_backfill_status = 'completed',
		    season_backfill_last_run_at = EXCLUDED.season_backfill_last_run_at,
		    season_backfill_completed_at = EXCLUDED.season_backfill_completed_at,
		    updated_at = NOW()
	`, playerID, now)
	if err != nil {
		return fmt.Errorf("mark season backfill completed: %w", err)
	}

	return nil
}

func (r *PlayerSyncStateRepository) GetSeasonBackfillOverview(
	ctx context.Context,
) (model.BackfillOverview, error) {
	var o model.BackfillOverview

	err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE pss.season_backfill_completed_at IS NOT NULL) AS completed,
			COUNT(*) FILTER (WHERE pss.season_backfill_status = 'running') AS running,
			COUNT(*) FILTER (WHERE pss.season_backfill_status = 'rate_limited') AS rate_limited,
			COUNT(*) FILTER (
				WHERE pss.season_backfill_completed_at IS NULL
				  AND COALESCE(pss.season_backfill_status, 'pending') IN ('pending', 'running', 'rate_limited')
			) AS pending,
			COUNT(*) FILTER (WHERE pss.player_id IS NULL) AS no_state
		FROM leaderboard_current lc
		LEFT JOIN player_sync_state pss ON pss.player_id = lc.player_id
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
	`).Scan(
		&o.Total,
		&o.Completed,
		&o.Running,
		&o.RateLimited,
		&o.Pending,
		&o.NoState,
	)
	if err != nil {
		return model.BackfillOverview{}, fmt.Errorf("get season backfill overview: %w", err)
	}

	return o, nil
}

func (r *PlayerSyncStateRepository) GetRecentBackfillProgress(
	ctx context.Context,
	limit int,
) ([]model.BackfillProgressRow, error) {
	if limit <= 0 {
		limit = 25
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.id,
			COALESCE(p.slug, '') AS slug,
			COALESCE(p.game_name, 'Unknown') AS game_name,
			COALESCE(p.tag_line, '') AS tag_line,
			COALESCE(lc.rank_position, 0) AS rank_position,
			COALESCE(pss.season_backfill_status, 'pending') AS status,
			COALESCE(pss.season_backfill_offset, 0) AS offset,
			COALESCE(pss.season_backfill_matches_count, 0) AS matches_count,
			pss.season_backfill_last_run_at,
			pss.season_backfill_completed_at
		FROM player_sync_state pss
		INNER JOIN players p ON p.id = pss.player_id
		LEFT JOIN leaderboard_current lc
			ON lc.player_id = p.id
			AND lc.queue_type = 'RANKED_SOLO_5x5'
		WHERE p.puuid NOT LIKE 'synthetic:%'
		ORDER BY COALESCE(pss.season_backfill_last_run_at, TO_TIMESTAMP(0)) DESC, p.id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get recent backfill progress: %w", err)
	}
	defer rows.Close()

	result := make([]model.BackfillProgressRow, 0, limit)
	for rows.Next() {
		var row model.BackfillProgressRow
		if err := rows.Scan(
			&row.PlayerID,
			&row.Slug,
			&row.Name,
			&row.TagLine,
			&row.RankPosition,
			&row.Status,
			&row.Offset,
			&row.MatchesCount,
			&row.LastRunAt,
			&row.CompletedAt,
		); err != nil {
			return nil, fmt.Errorf("scan recent backfill progress: %w", err)
		}
		result = append(result, row)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows recent backfill progress: %w", err)
	}

	return result, nil
}
