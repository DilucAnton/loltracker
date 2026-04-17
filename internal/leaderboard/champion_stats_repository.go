package leaderboard

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

type ChampionStatsRepository struct {
	db *sql.DB
}

type ChampionStatInput struct {
	PlayerID     int64
	ChampionName string
	PeriodType   string
	Games        int
	Wins         int
	Losses       int
}

func NewChampionStatsRepository(db *sql.DB) *ChampionStatsRepository {
	return &ChampionStatsRepository{db: db}
}

func (r *ChampionStatsRepository) ReplacePlayerChampionStats(
	ctx context.Context,
	playerID int64,
	periodType string,
	stats []ChampionStatInput,
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		DELETE FROM player_champion_stats
		WHERE player_id = $1 AND period_type = $2
	`, playerID, periodType)
	if err != nil {
		return fmt.Errorf("delete old champion stats: %w", err)
	}

	for _, stat := range stats {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO player_champion_stats (
				player_id,
				champion_name,
				period_type,
				games,
				wins,
				losses,
				updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, NOW())
			ON CONFLICT (player_id, champion_name, period_type) DO UPDATE
			SET games = EXCLUDED.games,
			    wins = EXCLUDED.wins,
			    losses = EXCLUDED.losses,
			    updated_at = NOW()
		`,
			playerID,
			stat.ChampionName,
			periodType,
			stat.Games,
			stat.Wins,
			stat.Losses,
		)
		if err != nil {
			return fmt.Errorf("insert champion stats: %w", err)
		}
	}

	return tx.Commit()
}

func (r *ChampionStatsRepository) GetTopChampionsByPlayerID(
	ctx context.Context,
	playerID int64,
	periodType string,
	limit int,
) ([]model.ChampionIcon, error) {
	if limit <= 0 {
		limit = 3
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT champion_name, games, wins, losses
		FROM player_champion_stats
		WHERE player_id = $1
		  AND period_type = $2
		ORDER BY games DESC, champion_name ASC
		LIMIT $3
	`, playerID, periodType, limit)
	if err != nil {
		return nil, fmt.Errorf("get top champions: %w", err)
	}
	defer rows.Close()

	result := make([]model.ChampionIcon, 0, limit)

	for rows.Next() {
		var c model.ChampionIcon
		if err := rows.Scan(&c.ChampionName, &c.Games, &c.Wins, &c.Losses); err != nil {
			return nil, fmt.Errorf("scan top champions: %w", err)
		}

		if c.Games > 0 {
			c.WinRate = (float64(c.Wins) / float64(c.Games)) * 100
		}
		c.IconURL = riot.BuildChampionIconURL(c.ChampionName)

		result = append(result, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows top champions: %w", err)
	}

	return result, nil
}

func (r *ChampionStatsRepository) GetTopChampionsByPlayerIDs(
	ctx context.Context,
	playerIDs []int64,
	periodType string,
	limit int,
) (map[int64][]model.ChampionIcon, error) {
	result := make(map[int64][]model.ChampionIcon)
	if len(playerIDs) == 0 {
		return result, nil
	}
	if limit <= 0 {
		limit = 5
	}

	args := make([]any, 0, len(playerIDs)+2)
	args = append(args, periodType)

	placeholders := make([]string, 0, len(playerIDs))
	for i, id := range playerIDs {
		args = append(args, id)
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+2))
	}

	limitArgPos := len(args) + 1
	args = append(args, limit)

	query := fmt.Sprintf(`
		SELECT player_id, champion_name, games, wins, losses
		FROM (
			SELECT
				player_id,
				champion_name,
				games,
				wins,
				losses,
				ROW_NUMBER() OVER (
					PARTITION BY player_id
					ORDER BY games DESC, champion_name ASC
				) AS rn
			FROM player_champion_stats
			WHERE period_type = $1
			  AND player_id IN (%s)
		) ranked
		WHERE rn <= $%d
		ORDER BY player_id ASC, rn ASC
	`, strings.Join(placeholders, ","), limitArgPos)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get top champions by player ids: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var playerID int64
		var c model.ChampionIcon

		if err := rows.Scan(&playerID, &c.ChampionName, &c.Games, &c.Wins, &c.Losses); err != nil {
			return nil, fmt.Errorf("scan top champions by player ids: %w", err)
		}

		if c.Games > 0 {
			c.WinRate = (float64(c.Wins) / float64(c.Games)) * 100
		}
		c.IconURL = riot.BuildChampionIconURL(c.ChampionName)

		result[playerID] = append(result[playerID], c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows top champions by player ids: %w", err)
	}

	return result, nil
}
