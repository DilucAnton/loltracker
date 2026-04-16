package leaderboard

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type PlayerMatchRecord struct {
	PlayerID     int64
	MatchID      string
	QueueID      int
	ChampionName string
	Win          bool
	Kills        int
	Deaths       int
	Assists      int
	GameEndAt    time.Time
}

type PlayerMatchesRepository struct {
	db *sql.DB
}

func NewPlayerMatchesRepository(db *sql.DB) *PlayerMatchesRepository {
	return &PlayerMatchesRepository{db: db}
}

func (r *PlayerMatchesRepository) HasMatchForPlayer(
	ctx context.Context,
	playerID int64,
	matchID string,
) (bool, error) {
	var exists bool

	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM player_matches
			WHERE player_id = $1 AND match_id = $2
		)
	`, playerID, matchID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check player match exists: %w", err)
	}

	return exists, nil
}

func (r *PlayerMatchesRepository) SavePlayerMatch(
	ctx context.Context,
	record PlayerMatchRecord,
) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO player_matches (
			player_id,
			match_id,
			queue_id,
			champion_name,
			win,
			kills,
			deaths,
			assists,
			game_end_at,
			created_at
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, NOW()
		)
		ON CONFLICT (player_id, match_id) DO NOTHING
	`,
		record.PlayerID,
		record.MatchID,
		record.QueueID,
		record.ChampionName,
		record.Win,
		record.Kills,
		record.Deaths,
		record.Assists,
		record.GameEndAt,
	)
	if err != nil {
		return fmt.Errorf("save player match: %w", err)
	}

	return nil
}

func (r *PlayerMatchesRepository) GetRecentRankedSoloMatchesByPlayerID(
	ctx context.Context,
	playerID int64,
	limit int,
) ([]PlayerMatchRecord, error) {
	if limit <= 0 {
		limit = 100
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			player_id,
			match_id,
			queue_id,
			champion_name,
			win,
			kills,
			deaths,
			assists,
			game_end_at
		FROM player_matches
		WHERE player_id = $1
		  AND queue_id = 420
		ORDER BY game_end_at DESC
		LIMIT $2
	`, playerID, limit)
	if err != nil {
		return nil, fmt.Errorf("get recent ranked solo matches: %w", err)
	}
	defer rows.Close()

	result := make([]PlayerMatchRecord, 0, limit)

	for rows.Next() {
		var m PlayerMatchRecord
		if err := rows.Scan(
			&m.PlayerID,
			&m.MatchID,
			&m.QueueID,
			&m.ChampionName,
			&m.Win,
			&m.Kills,
			&m.Deaths,
			&m.Assists,
			&m.GameEndAt,
		); err != nil {
			return nil, fmt.Errorf("scan recent ranked solo matches: %w", err)
		}

		result = append(result, m)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows recent ranked solo matches: %w", err)
	}

	return result, nil
}

func (r *PlayerMatchesRepository) GetRankedSoloMatchesByPlayerIDSince(
	ctx context.Context,
	playerID int64,
	since time.Time,
	limit int,
) ([]PlayerMatchRecord, error) {
	if limit <= 0 {
		limit = 500
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			player_id,
			match_id,
			queue_id,
			champion_name,
			win,
			kills,
			deaths,
			assists,
			game_end_at
		FROM player_matches
		WHERE player_id = $1
		  AND queue_id = 420
		  AND game_end_at >= $2
		ORDER BY game_end_at DESC
		LIMIT $3
	`, playerID, since, limit)
	if err != nil {
		return nil, fmt.Errorf("get ranked solo matches since: %w", err)
	}
	defer rows.Close()

	result := make([]PlayerMatchRecord, 0, limit)

	for rows.Next() {
		var m PlayerMatchRecord
		if err := rows.Scan(
			&m.PlayerID,
			&m.MatchID,
			&m.QueueID,
			&m.ChampionName,
			&m.Win,
			&m.Kills,
			&m.Deaths,
			&m.Assists,
			&m.GameEndAt,
		); err != nil {
			return nil, fmt.Errorf("scan ranked solo matches since: %w", err)
		}

		result = append(result, m)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows ranked solo matches since: %w", err)
	}

	return result, nil
}
