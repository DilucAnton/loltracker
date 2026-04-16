package leaderboard

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

type SnapshotPlayer struct {
	PlayerID int64
	Player   model.Player
}

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) SaveSnapshot(ctx context.Context, players []SnapshotPlayer, snapshotAt time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		DELETE FROM leaderboard_current
		WHERE queue_type = 'RANKED_SOLO_5x5'
	`)
	if err != nil {
		return fmt.Errorf("delete leaderboard_current: %w", err)
	}

	if len(players) == 0 {
		return tx.Commit()
	}

	var sb strings.Builder
	args := make([]any, 0, len(players)*8)

	sb.WriteString(`
		INSERT INTO leaderboard_current (
			player_id,
			queue_type,
			tier,
			lp,
			wins,
			losses,
			win_rate,
			rank_position,
			last_synced_at
		) VALUES
	`)

	for i, item := range players {
		if i > 0 {
			sb.WriteString(",")
		}

		base := i * 8
		sb.WriteString(fmt.Sprintf(
			"($%d, 'RANKED_SOLO_5x5', $%d, $%d, $%d, $%d, $%d, $%d, $%d)",
			base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8,
		))

		args = append(args,
			item.PlayerID,
			item.Player.Tier,
			item.Player.LP,
			item.Player.Wins,
			item.Player.Losses,
			item.Player.WinRate,
			item.Player.RankPosition,
			snapshotAt,
		)
	}

	_, err = tx.ExecContext(ctx, sb.String(), args...)
	if err != nil {
		return fmt.Errorf("bulk insert leaderboard_current: %w", err)
	}

	return tx.Commit()
}

func (r *Repository) GetLeaderboardPage(
	ctx context.Context,
	page int,
	pageSize int,
	filters model.LeaderboardFilters,
) ([]model.Player, time.Time, int, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 100
	}

	offset := (page - 1) * pageSize
	tier := normalizeTierFilter(filters.Tier)

	whereParts := []string{"lc.queue_type = 'RANKED_SOLO_5x5'"}
	args := make([]any, 0, 6)
	argIdx := 1

	if strings.TrimSpace(filters.Query) != "" {
		pattern := "%" + strings.ToLower(strings.TrimSpace(filters.Query)) + "%"
		whereParts = append(whereParts, fmt.Sprintf(
			`(
				LOWER(COALESCE(p.game_name, '')) LIKE $%d
				OR LOWER(COALESCE(p.tag_line, '')) LIKE $%d
				OR LOWER(COALESCE(p.game_name, '') || '#' || COALESCE(p.tag_line, '')) LIKE $%d
			)`,
			argIdx, argIdx, argIdx,
		))
		args = append(args, pattern)
		argIdx++
	}

	if tier != "" {
		whereParts = append(whereParts, fmt.Sprintf("UPPER(COALESCE(lc.tier, '')) = $%d", argIdx))
		args = append(args, tier)
		argIdx++
	}

	if filters.MinLP > 0 {
		whereParts = append(whereParts, fmt.Sprintf("COALESCE(lc.lp, 0) >= $%d", argIdx))
		args = append(args, filters.MinLP)
		argIdx++
	}

	if filters.OnlyWithChampions {
		whereParts = append(whereParts, `EXISTS (
			SELECT 1
			FROM player_champion_stats pcs
			WHERE pcs.player_id = lc.player_id
			  AND pcs.games > 0
			  AND pcs.period_type IN ('season_2026', '30d')
		)`)
	}

	whereSQL := strings.Join(whereParts, "\n AND ")

	var totalCount int
	countSQL := fmt.Sprintf(`
		SELECT COUNT(*)
		FROM leaderboard_current lc
		LEFT JOIN players p ON p.id = lc.player_id
		WHERE %s
	`, whereSQL)

	err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&totalCount)
	if err != nil {
		return nil, time.Time{}, 0, err
	}

	if totalCount == 0 {
		return []model.Player{}, time.Time{}, 0, nil
	}

	var lastSyncedAt time.Time
	err = r.db.QueryRowContext(ctx, `
		SELECT last_synced_at
		FROM leaderboard_current
		WHERE queue_type = 'RANKED_SOLO_5x5'
		ORDER BY rank_position ASC
		LIMIT 1
	`).Scan(&lastSyncedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return []model.Player{}, time.Time{}, totalCount, nil
		}
		return nil, time.Time{}, 0, err
	}

	queryArgs := make([]any, 0, len(args)+2)
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, pageSize, offset)

	listSQL := fmt.Sprintf(`
		SELECT
	p.id,
	COALESCE(p.puuid, '') AS puuid,
	COALESCE(p.slug, '') AS slug,
	COALESCE(p.game_name, 'Unknown') AS game_name,
	COALESCE(p.tag_line, '') AS tag_line,
	COALESCE(p.profile_icon_id, 0) AS profile_icon_id,
	COALESCE(p.summoner_level, 0) AS summoner_level,
	lc.tier,
	lc.lp,
	lc.wins,
	lc.losses,
	lc.win_rate,
	lc.rank_position
		FROM leaderboard_current lc
		LEFT JOIN players p ON p.id = lc.player_id
		WHERE %s
		ORDER BY lc.rank_position ASC
		LIMIT $%d OFFSET $%d
	`, whereSQL, len(args)+1, len(args)+2)

	rows, err := r.db.QueryContext(ctx, listSQL, queryArgs...)
	if err != nil {
		return nil, time.Time{}, 0, err
	}
	defer rows.Close()

	players := make([]model.Player, 0, pageSize)

	for rows.Next() {
		var player model.Player
		err := rows.Scan(
			&player.ID,
			&player.PUUID,
			&player.Slug,
			&player.Name,
			&player.TagLine,
			&player.ProfileIconID,
			&player.SummonerLevel,
			&player.Tier,
			&player.LP,
			&player.Wins,
			&player.Losses,
			&player.WinRate,
			&player.RankPosition,
		)
		if err != nil {
			return nil, time.Time{}, 0, err
		}

		player.ProfileIconURL = riot.BuildProfileIconURL(player.ProfileIconID)
		player.RankIconURL = riot.BuildRankIconURL(player.Tier)
		players = append(players, player)
	}

	if err := rows.Err(); err != nil {
		return nil, time.Time{}, 0, err
	}

	return players, lastSyncedAt, totalCount, nil
}

func normalizeTierFilter(tier string) string {
	switch strings.ToUpper(strings.TrimSpace(tier)) {
	case "CHALLENGER":
		return "CHALLENGER"
	case "GRANDMASTER":
		return "GRANDMASTER"
	case "MASTER":
		return "MASTER"
	default:
		return ""
	}
}

func (r *Repository) SearchLeaderboardPlayers(
	ctx context.Context,
	query string,
	limit int,
) ([]model.PlayerSearchSuggestion, error) {
	query = strings.TrimSpace(query)
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}

	pattern := "%" + strings.ToLower(query) + "%"
	filterSQL := `
		  AND (
			LOWER(COALESCE(p.game_name, '')) LIKE $1
			OR LOWER(COALESCE(p.tag_line, '')) LIKE $1
			OR LOWER(COALESCE(p.game_name, '') || '#' || COALESCE(p.tag_line, '')) LIKE $1
		  )
	`
	orderSQL := `
		ORDER BY
			CASE
				WHEN LOWER(COALESCE(p.game_name, '')) = LOWER($2) THEN 0
				WHEN LOWER(COALESCE(p.game_name, '')) LIKE LOWER($2) || '%' THEN 1
				WHEN LOWER(COALESCE(p.game_name, '') || '#' || COALESCE(p.tag_line, '')) LIKE LOWER($2) || '%' THEN 2
				ELSE 3
			END,
			lc.rank_position ASC
	`
	args := []any{pattern, query, limit}

	if query == "" {
		filterSQL = ""
		orderSQL = "ORDER BY lc.rank_position ASC"
		args = []any{limit}
	}

	sqlQuery := fmt.Sprintf(`
		SELECT
			COALESCE(p.game_name, 'Unknown') AS game_name,
			COALESCE(p.tag_line, '') AS tag_line,
			COALESCE(p.slug, '') AS slug,
			COALESCE(p.profile_icon_id, 0) AS profile_icon_id,
			COALESCE(p.summoner_level, 0) AS summoner_level,
			COALESCE(lc.tier, '') AS tier,
			COALESCE(lc.lp, 0) AS lp,
			COALESCE(lc.win_rate, 0) AS win_rate,
			COALESCE(lc.rank_position, 0) AS rank_position,
			COALESCE(season_top.champion_name, recent_top.champion_name, '') AS top_champion,
			COALESCE(season_top.games, recent_top.games, 0) AS top_champion_games,
			COALESCE(season_top.win_rate, recent_top.win_rate, 0) AS top_champion_wr
		FROM leaderboard_current lc
		INNER JOIN players p ON p.id = lc.player_id
		LEFT JOIN LATERAL (
			SELECT
				pcs.champion_name,
				pcs.games,
				(COALESCE(pcs.wins, 0)::double precision / GREATEST(COALESCE(pcs.games, 0), 1)) * 100 AS win_rate
			FROM player_champion_stats pcs
			WHERE pcs.player_id = lc.player_id
			  AND pcs.period_type = 'season_2026'
			  AND pcs.games > 0
			ORDER BY
				pcs.games DESC,
				(COALESCE(pcs.wins, 0)::double precision / GREATEST(COALESCE(pcs.games, 0), 1)) DESC,
				pcs.champion_name ASC
			LIMIT 1
		) season_top ON true
		LEFT JOIN LATERAL (
			SELECT
				pcs.champion_name,
				pcs.games,
				(COALESCE(pcs.wins, 0)::double precision / GREATEST(COALESCE(pcs.games, 0), 1)) * 100 AS win_rate
			FROM player_champion_stats pcs
			WHERE pcs.player_id = lc.player_id
			  AND pcs.period_type = '30d'
			  AND pcs.games > 0
			ORDER BY
				pcs.games DESC,
				(COALESCE(pcs.wins, 0)::double precision / GREATEST(COALESCE(pcs.games, 0), 1)) DESC,
				pcs.champion_name ASC
			LIMIT 1
		) recent_top ON true
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
		  AND p.slug IS NOT NULL
		  AND p.slug <> ''
		%s
		%s
		LIMIT $%d
	`, filterSQL, orderSQL, len(args))

	rows, err := r.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search leaderboard players: %w", err)
	}
	defer rows.Close()

	result := make([]model.PlayerSearchSuggestion, 0, limit)

	for rows.Next() {
		var item model.PlayerSearchSuggestion
		var profileIconID int

		if err := rows.Scan(
			&item.Name,
			&item.TagLine,
			&item.Slug,
			&profileIconID,
			&item.SummonerLevel,
			&item.Tier,
			&item.LP,
			&item.WinRate,
			&item.RankPosition,
			&item.TopChampion,
			&item.TopChampionGP,
			&item.TopChampionWR,
		); err != nil {
			return nil, fmt.Errorf("scan player search row: %w", err)
		}

		item.ProfileIconURL = riot.BuildProfileIconURL(profileIconID)
		result = append(result, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("player search rows: %w", err)
	}

	return result, nil
}

func (r *Repository) GetPlayerPageBySlug(ctx context.Context, slug string) (model.Player, time.Time, bool, error) {
	var player model.Player
	var lastSyncedAt time.Time

	err := r.db.QueryRowContext(ctx, `
		SELECT
			p.id,
			COALESCE(p.puuid, '') AS puuid,
			COALESCE(p.slug, '') AS slug,
			COALESCE(p.game_name, 'Unknown') AS game_name,
			COALESCE(p.tag_line, '') AS tag_line,
			COALESCE(p.profile_icon_id, 0) AS profile_icon_id,
			COALESCE(p.summoner_level, 0) AS summoner_level,
			COALESCE(lc.tier, '') AS tier,
			COALESCE(lc.lp, 0) AS lp,
			COALESCE(lc.wins, 0) AS wins,
			COALESCE(lc.losses, 0) AS losses,
			COALESCE(lc.win_rate, 0) AS win_rate,
			COALESCE(lc.rank_position, 0) AS rank_position,
			COALESCE(lc.last_synced_at, NOW()) AS last_synced_at
		FROM players p
		LEFT JOIN leaderboard_current lc
			ON lc.player_id = p.id
			AND lc.queue_type = 'RANKED_SOLO_5x5'
		WHERE p.slug = $1
		LIMIT 1
	`, slug).Scan(
		&player.ID,
		&player.PUUID,
		&player.Slug,
		&player.Name,
		&player.TagLine,
		&player.ProfileIconID,
		&player.SummonerLevel,
		&player.Tier,
		&player.LP,
		&player.Wins,
		&player.Losses,
		&player.WinRate,
		&player.RankPosition,
		&lastSyncedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return model.Player{}, time.Time{}, false, nil
		}
		return model.Player{}, time.Time{}, false, err
	}

	player.ProfileIconURL = riot.BuildProfileIconURL(player.ProfileIconID)
	player.RankIconURL = riot.BuildRankIconURL(player.Tier)

	return player, lastSyncedAt, true, nil
}

func (r *Repository) SaveHistorySnapshot(ctx context.Context, players []SnapshotPlayer, snapshotAt time.Time) error {
	if len(players) == 0 {
		return nil
	}

	var sb strings.Builder
	args := make([]any, 0, len(players)*8)

	sb.WriteString(`
		INSERT INTO leaderboard_history (
			player_id,
			queue_type,
			tier,
			lp,
			wins,
			losses,
			win_rate,
			rank_position,
			snapshot_at
		) VALUES
	`)

	for i, item := range players {
		if i > 0 {
			sb.WriteString(",")
		}

		base := i * 8
		sb.WriteString(fmt.Sprintf(
			"($%d, 'RANKED_SOLO_5x5', $%d, $%d, $%d, $%d, $%d, $%d, $%d)",
			base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8,
		))

		args = append(args,
			item.PlayerID,
			item.Player.Tier,
			item.Player.LP,
			item.Player.Wins,
			item.Player.Losses,
			item.Player.WinRate,
			item.Player.RankPosition,
			snapshotAt,
		)
	}

	_, err := r.db.ExecContext(ctx, sb.String(), args...)
	if err != nil {
		return fmt.Errorf("bulk insert leaderboard_history: %w", err)
	}

	return nil
}

func (r *Repository) GetPlayerHistoryByPUUID(ctx context.Context, puuid string, limit int) ([]model.PlayerHistoryPoint, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			lh.snapshot_at,
			lh.tier,
			lh.lp,
			lh.wins,
			lh.losses,
			lh.win_rate,
			lh.rank_position
		FROM leaderboard_history lh
		INNER JOIN players p ON p.id = lh.player_id
		WHERE p.puuid = $1
		  AND lh.queue_type = 'RANKED_SOLO_5x5'
		ORDER BY lh.snapshot_at DESC
		LIMIT $2
	`, puuid, limit)
	if err != nil {
		return nil, fmt.Errorf("get player history by puuid: %w", err)
	}
	defer rows.Close()

	history := make([]model.PlayerHistoryPoint, 0, limit)

	for rows.Next() {
		var point model.PlayerHistoryPoint
		if err := rows.Scan(
			&point.SnapshotAt,
			&point.Tier,
			&point.LP,
			&point.Wins,
			&point.Losses,
			&point.WinRate,
			&point.RankPosition,
		); err != nil {
			return nil, fmt.Errorf("scan player history: %w", err)
		}

		history = append(history, point)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows player history: %w", err)
	}

	return history, nil
}

func (r *Repository) GetPlayerIDBySlug(ctx context.Context, slug string) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `
		SELECT id
		FROM players
		WHERE slug = $1
		LIMIT 1
	`, slug).Scan(&id)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, nil
		}
		return 0, fmt.Errorf("get player id by slug: %w", err)
	}
	return id, nil
}

type HomeDailySnapshot struct {
	LeaderboardLastSynced time.Time
	TotalApexPlayers      int
	MatchesToday          int
	ActivePlayersToday    int
	ChampionDiversity     int
	BackfillCompleted     int
	BackfillRemaining     int
	HasMostActivePlayer   bool
	MostActivePlayer      model.HomePlayerHighlight
	HasTopChampion        bool
	TopChampion           model.HomeChampionHighlight
}

func (r *Repository) GetHomeDailySnapshot(
	ctx context.Context,
	dayStart time.Time,
	dayEnd time.Time,
) (HomeDailySnapshot, error) {
	result := HomeDailySnapshot{}

	err := r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(MAX(lc.last_synced_at), NOW()),
			COUNT(*)
		FROM leaderboard_current lc
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
	`).Scan(&result.LeaderboardLastSynced, &result.TotalApexPlayers)
	if err != nil {
		return HomeDailySnapshot{}, fmt.Errorf("get home leaderboard summary: %w", err)
	}

	err = r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) AS matches_today,
			COUNT(DISTINCT player_id) AS active_players_today,
			COUNT(DISTINCT champion_name) AS champion_diversity
		FROM player_matches
		WHERE queue_id = 420
		  AND game_end_at >= $1
		  AND game_end_at < $2
	`, dayStart, dayEnd).Scan(
		&result.MatchesToday,
		&result.ActivePlayersToday,
		&result.ChampionDiversity,
	)
	if err != nil {
		return HomeDailySnapshot{}, fmt.Errorf("get home day matches summary: %w", err)
	}

	var playerName sql.NullString
	var playerTag sql.NullString
	var playerSlug sql.NullString
	var profileIconID sql.NullInt64
	var summonerLevel sql.NullInt64
	var playerMatches int

	err = r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(p.game_name, 'Unknown') AS game_name,
			COALESCE(p.tag_line, '') AS tag_line,
			COALESCE(p.slug, '') AS slug,
			COALESCE(p.profile_icon_id, 0) AS profile_icon_id,
			COALESCE(p.summoner_level, 0) AS summoner_level,
			COUNT(*) AS matches_count
		FROM player_matches pm
		INNER JOIN players p ON p.id = pm.player_id
		WHERE pm.queue_id = 420
		  AND pm.game_end_at >= $1
		  AND pm.game_end_at < $2
		GROUP BY p.id, p.game_name, p.tag_line, p.slug, p.profile_icon_id, p.summoner_level
		ORDER BY matches_count DESC, game_name ASC
		LIMIT 1
	`, dayStart, dayEnd).Scan(
		&playerName,
		&playerTag,
		&playerSlug,
		&profileIconID,
		&summonerLevel,
		&playerMatches,
	)
	if err != nil {
		if err != sql.ErrNoRows {
			return HomeDailySnapshot{}, fmt.Errorf("get home most active player: %w", err)
		}
	} else {
		result.HasMostActivePlayer = true
		result.MostActivePlayer = model.HomePlayerHighlight{
			Name:           playerName.String,
			TagLine:        playerTag.String,
			Slug:           playerSlug.String,
			ProfileIconURL: riot.BuildProfileIconURL(int(profileIconID.Int64)),
			SummonerLevel:  int(summonerLevel.Int64),
			Matches:        playerMatches,
		}
	}

	var championName sql.NullString
	var championGames int
	var championWins int
	var championKDA float64
	var avgKills float64
	var avgDeaths float64
	var avgAssists float64

	err = r.db.QueryRowContext(ctx, `
		WITH champion_day AS (
			SELECT
				champion_name,
				COUNT(*) AS games,
				SUM(CASE WHEN win THEN 1 ELSE 0 END) AS wins,
				SUM(kills) AS kills_sum,
				SUM(deaths) AS deaths_sum,
				SUM(assists) AS assists_sum,
				AVG(kills::double precision) AS avg_kills,
				AVG(deaths::double precision) AS avg_deaths,
				AVG(assists::double precision) AS avg_assists
			FROM player_matches
			WHERE queue_id = 420
			  AND game_end_at >= $1
			  AND game_end_at < $2
			GROUP BY champion_name
		)
		SELECT
			champion_name,
			games,
			wins,
			(kills_sum + assists_sum)::double precision / GREATEST(deaths_sum, 1) AS kda,
			avg_kills,
			avg_deaths,
			avg_assists
		FROM champion_day
		ORDER BY
   		 games DESC,
  		  (wins::double precision / GREATEST(games, 1)) DESC,
  		  ((kills_sum + assists_sum)::double precision / GREATEST(deaths_sum, 1)) DESC,
  		  champion_name ASC
		LIMIT 1
	`, dayStart, dayEnd).Scan(
		&championName,
		&championGames,
		&championWins,
		&championKDA,
		&avgKills,
		&avgDeaths,
		&avgAssists,
	)
	if err != nil {
		if err != sql.ErrNoRows {
			return HomeDailySnapshot{}, fmt.Errorf("get home top champion: %w", err)
		}
	} else {
		winRate := 0.0
		if championGames > 0 {
			winRate = (float64(championWins) / float64(championGames)) * 100
		}
		result.HasTopChampion = true
		result.TopChampion = model.HomeChampionHighlight{
			ChampionName: championName.String,
			IconURL:      riot.BuildChampionIconURL(championName.String),
			Games:        championGames,
			WinRate:      winRate,
			KDA:          championKDA,
			AvgKills:     avgKills,
			AvgDeaths:    avgDeaths,
			AvgAssists:   avgAssists,
		}
	}

	err = r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE pss.season_backfill_completed_at IS NOT NULL) AS completed,
			COUNT(*) FILTER (WHERE pss.season_backfill_completed_at IS NULL) AS remaining
		FROM leaderboard_current lc
		LEFT JOIN player_sync_state pss ON pss.player_id = lc.player_id
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
	`).Scan(&result.BackfillCompleted, &result.BackfillRemaining)
	if err != nil {
		return HomeDailySnapshot{}, fmt.Errorf("get home backfill status: %w", err)
	}

	return result, nil
}

func (r *Repository) GetTodayPlayers(
	ctx context.Context,
	dayStart time.Time,
	dayEnd time.Time,
	limit int,
	offset int,
) ([]model.TodayPlayer, error) {
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := r.db.QueryContext(ctx, `
		WITH per_player AS (
			SELECT
				pm.player_id,
				COUNT(*) AS matches_count,
				SUM(CASE WHEN pm.win THEN 1 ELSE 0 END) AS wins_count,
				SUM(CASE WHEN pm.win THEN 0 ELSE 1 END) AS losses_count
			FROM player_matches pm
			WHERE pm.queue_id = 420
			  AND pm.game_end_at >= $1
			  AND pm.game_end_at < $2
			GROUP BY pm.player_id
		),
		top_champion AS (
			SELECT
				pm.player_id,
				pm.champion_name,
				COUNT(*) AS games,
				SUM(CASE WHEN pm.win THEN 1 ELSE 0 END) AS wins,
				SUM(pm.kills) AS kills_sum,
				SUM(pm.deaths) AS deaths_sum,
				SUM(pm.assists) AS assists_sum,
				ROW_NUMBER() OVER (
					PARTITION BY pm.player_id
					ORDER BY
						(
							(SUM(CASE WHEN pm.win THEN 1 ELSE 0 END)::double precision / GREATEST(COUNT(*), 1)) * 0.55
							+ (LEAST((SUM(pm.kills) + SUM(pm.assists))::double precision / GREATEST(SUM(pm.deaths), 1), 8) / 8.0) * 0.30
							+ (LEAST(COUNT(*), 10)::double precision / 10.0) * 0.15
						) DESC,
						COUNT(*) DESC,
						pm.champion_name ASC
				) AS rn
			FROM player_matches pm
			WHERE pm.queue_id = 420
			  AND pm.game_end_at >= $1
			  AND pm.game_end_at < $2
			GROUP BY pm.player_id, pm.champion_name
		)
		SELECT
			COALESCE(p.game_name, 'Unknown') AS game_name,
			COALESCE(p.tag_line, '') AS tag_line,
			COALESCE(p.slug, '') AS slug,
			COALESCE(p.profile_icon_id, 0) AS profile_icon_id,
			COALESCE(p.summoner_level, 0) AS summoner_level,
			COALESCE(lc.tier, '') AS tier,
			COALESCE(lc.lp, 0) AS lp,
			COALESCE(lc.rank_position, 0) AS rank_position,
			pp.matches_count,
			pp.wins_count,
			pp.losses_count,
			COALESCE(tc.champion_name, '') AS top_champion,
			COALESCE(tc.wins, 0) AS top_champion_wins,
			COALESCE(tc.games, 0) AS top_champion_games,
			COALESCE(
				(tc.kills_sum + tc.assists_sum)::double precision / GREATEST(tc.deaths_sum, 1),
				0
			) AS top_champion_kda
		FROM per_player pp
		INNER JOIN players p ON p.id = pp.player_id
		LEFT JOIN leaderboard_current lc
			ON lc.player_id = pp.player_id
			AND lc.queue_type = 'RANKED_SOLO_5x5'
		LEFT JOIN top_champion tc
			ON tc.player_id = pp.player_id
			AND tc.rn = 1
		ORDER BY
			pp.matches_count DESC,
			pp.wins_count DESC,
			game_name ASC
		LIMIT $3 OFFSET $4
	`, dayStart, dayEnd, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("get today players: %w", err)
	}
	defer rows.Close()

	result := make([]model.TodayPlayer, 0, limit)

	for rows.Next() {
		var player model.TodayPlayer
		var profileIconID int
		var summonerLevel int
		var topChampionWins int
		var topChampionGames int

		err := rows.Scan(
			&player.Name,
			&player.TagLine,
			&player.Slug,
			&profileIconID,
			&summonerLevel,
			&player.Tier,
			&player.LP,
			&player.RankPosition,
			&player.MatchesToday,
			&player.WinsToday,
			&player.LossesToday,
			&player.TopChampionToday,
			&topChampionWins,
			&topChampionGames,
			&player.TopChampionKDA,
		)
		if err != nil {
			return nil, fmt.Errorf("scan today players: %w", err)
		}

		player.ProfileIconURL = riot.BuildProfileIconURL(profileIconID)
		player.SummonerLevel = summonerLevel
		player.RankIconURL = riot.BuildRankIconURL(player.Tier)
		player.TopChampionIconURL = riot.BuildChampionIconURL(player.TopChampionToday)
		player.TopChampionGames = topChampionGames
		if topChampionGames > 0 {
			player.TopChampionWinRate = (float64(topChampionWins) / float64(topChampionGames)) * 100
		}
		if player.MatchesToday > 0 {
			player.WinRateToday = (float64(player.WinsToday) / float64(player.MatchesToday)) * 100
		}

		result = append(result, player)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows today players: %w", err)
	}

	return result, nil
}
