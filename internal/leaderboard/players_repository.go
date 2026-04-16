package leaderboard

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type PlayersRepository struct {
	db *sql.DB
}

type PlayerIdentity struct {
	ID            int64
	PUUID         string
	GameName      string
	TagLine       string
	Region        string
	ProfileIconID int
	SummonerLevel int
	Slug          string
}

type PlayerUpsertInput struct {
	PUUID         string
	GameName      string
	TagLine       string
	Region        string
	ProfileIconID int
	SummonerLevel int
}

type PlayerEnrichmentCandidate struct {
	ID            int64
	PUUID         string
	GameName      string
	TagLine       string
	ProfileIconID int
	SummonerLevel int
}

type SeasonBackfillCandidate struct {
	ID           int64
	PUUID        string
	Slug         string
	RankPosition int
}

func NewPlayersRepository(db *sql.DB) *PlayersRepository {
	return &PlayersRepository{db: db}
}

func buildSafeSlug(gameName, tagLine string) string {
	gameName = strings.TrimSpace(gameName)
	tagLine = strings.TrimSpace(tagLine)

	if gameName == "" || gameName == "Unknown" || tagLine == "" {
		return ""
	}

	return BuildPlayerSlug(gameName, tagLine)
}

func (r *PlayersRepository) UpsertPlayerByPUUID(
	ctx context.Context,
	puuid string,
	gameName string,
	tagLine string,
	region string,
	profileIconID int,
	summonerLevel int,
) (int64, error) {
	var id int64
	slug := buildSafeSlug(gameName, tagLine)

	err := r.db.QueryRowContext(ctx, `
		INSERT INTO players (
			puuid,
			game_name,
			tag_line,
			region,
			profile_icon_id,
			summoner_level,
			slug,
			riot_name_source,
			last_seen_in_leaderboard_at,
			updated_at
		)
		VALUES (
			$1,
			NULLIF($2, ''),
			NULLIF($3, ''),
			$4,
			NULLIF($5, 0),
			NULLIF($6, 0),
			NULLIF($7, ''),
			'snapshot-sync',
			NOW(),
			NOW()
		)
		ON CONFLICT (puuid) DO UPDATE
		SET game_name = CASE
				WHEN EXCLUDED.game_name IS NOT NULL AND EXCLUDED.game_name <> 'Unknown'
				THEN EXCLUDED.game_name
				ELSE players.game_name
			END,
		    tag_line = CASE
				WHEN EXCLUDED.tag_line IS NOT NULL AND EXCLUDED.tag_line <> ''
				THEN EXCLUDED.tag_line
				ELSE players.tag_line
			END,
		    region = EXCLUDED.region,
		    profile_icon_id = CASE
				WHEN EXCLUDED.profile_icon_id IS NOT NULL AND EXCLUDED.profile_icon_id <> 0
				THEN EXCLUDED.profile_icon_id
				ELSE players.profile_icon_id
			END,
		    summoner_level = CASE
				WHEN EXCLUDED.summoner_level IS NOT NULL AND EXCLUDED.summoner_level <> 0
				THEN EXCLUDED.summoner_level
				ELSE players.summoner_level
			END,
		    slug = CASE
				WHEN EXCLUDED.slug IS NOT NULL AND EXCLUDED.slug <> ''
				THEN EXCLUDED.slug
				ELSE players.slug
			END,
		    riot_name_source = CASE
				WHEN EXCLUDED.game_name IS NOT NULL AND EXCLUDED.game_name <> 'Unknown'
				THEN EXCLUDED.riot_name_source
				ELSE players.riot_name_source
			END,
		    last_seen_in_leaderboard_at = NOW(),
		    updated_at = NOW()
		RETURNING id
	`, puuid, gameName, tagLine, region, profileIconID, summonerLevel, slug).Scan(&id)

	if err != nil {
		return 0, fmt.Errorf("upsert player by puuid: %w", err)
	}

	return id, nil
}

func (r *PlayersRepository) BulkUpsertPlayersByPUUID(ctx context.Context, players []PlayerUpsertInput) error {
	if len(players) == 0 {
		return nil
	}

	var sb strings.Builder
	args := make([]any, 0, len(players)*7)

	sb.WriteString(`
		INSERT INTO players (
			puuid,
			game_name,
			tag_line,
			region,
			profile_icon_id,
			summoner_level,
			slug,
			riot_name_source,
			last_seen_in_leaderboard_at,
			updated_at
		) VALUES
	`)

	valueIndex := 1
	for i, p := range players {
		if i > 0 {
			sb.WriteString(",")
		}

		sb.WriteString(fmt.Sprintf(
			"($%d, NULLIF($%d, ''), NULLIF($%d, ''), $%d, NULLIF($%d, 0), NULLIF($%d, 0), NULLIF($%d, ''), 'snapshot-sync', NOW(), NOW())",
			valueIndex,
			valueIndex+1,
			valueIndex+2,
			valueIndex+3,
			valueIndex+4,
			valueIndex+5,
			valueIndex+6,
		))

		args = append(args,
			p.PUUID,
			p.GameName,
			p.TagLine,
			p.Region,
			p.ProfileIconID,
			p.SummonerLevel,
			buildSafeSlug(p.GameName, p.TagLine),
		)

		valueIndex += 7
	}

	sb.WriteString(`
		ON CONFLICT (puuid) DO UPDATE
		SET game_name = CASE
				WHEN EXCLUDED.game_name IS NOT NULL AND EXCLUDED.game_name <> 'Unknown'
				THEN EXCLUDED.game_name
				ELSE players.game_name
			END,
		    tag_line = CASE
				WHEN EXCLUDED.tag_line IS NOT NULL AND EXCLUDED.tag_line <> ''
				THEN EXCLUDED.tag_line
				ELSE players.tag_line
			END,
		    region = EXCLUDED.region,
		    profile_icon_id = CASE
				WHEN EXCLUDED.profile_icon_id IS NOT NULL AND EXCLUDED.profile_icon_id <> 0
				THEN EXCLUDED.profile_icon_id
				ELSE players.profile_icon_id
			END,
		    summoner_level = CASE
				WHEN EXCLUDED.summoner_level IS NOT NULL AND EXCLUDED.summoner_level <> 0
				THEN EXCLUDED.summoner_level
				ELSE players.summoner_level
			END,
		    slug = CASE
				WHEN EXCLUDED.slug IS NOT NULL AND EXCLUDED.slug <> ''
				THEN EXCLUDED.slug
				ELSE players.slug
			END,
		    riot_name_source = CASE
				WHEN EXCLUDED.game_name IS NOT NULL AND EXCLUDED.game_name <> 'Unknown'
				THEN EXCLUDED.riot_name_source
				ELSE players.riot_name_source
			END,
		    last_seen_in_leaderboard_at = NOW(),
		    updated_at = NOW()
	`)

	_, err := r.db.ExecContext(ctx, sb.String(), args...)
	if err != nil {
		return fmt.Errorf("bulk upsert players by puuid: %w", err)
	}

	return nil
}

func (r *PlayersRepository) GetPlayerIDsByPUUIDs(ctx context.Context, puuids []string) (map[string]int64, error) {
	result := make(map[string]int64)

	if len(puuids) == 0 {
		return result, nil
	}

	var sb strings.Builder
	args := make([]any, 0, len(puuids))

	sb.WriteString(`
		SELECT puuid, id
		FROM players
		WHERE puuid IN (
	`)

	for i, puuid := range puuids {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(fmt.Sprintf("$%d", i+1))
		args = append(args, puuid)
	}

	sb.WriteString(")")

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("get player ids by puuids: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var puuid string
		var id int64

		if err := rows.Scan(&puuid, &id); err != nil {
			return nil, fmt.Errorf("scan player ids by puuids: %w", err)
		}

		result[puuid] = id
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows player ids by puuids: %w", err)
	}

	return result, nil
}

func (r *PlayersRepository) GetIdentityByPUUID(ctx context.Context, puuid string) (*PlayerIdentity, error) {
	if strings.TrimSpace(puuid) == "" {
		return nil, nil
	}

	var identity PlayerIdentity

	err := r.db.QueryRowContext(ctx, `
		SELECT
			id,
			puuid,
			COALESCE(game_name, ''),
			COALESCE(tag_line, ''),
			COALESCE(region, ''),
			COALESCE(profile_icon_id, 0),
			COALESCE(summoner_level, 0),
			COALESCE(slug, '')
		FROM players
		WHERE puuid = $1
		LIMIT 1
	`, puuid).Scan(
		&identity.ID,
		&identity.PUUID,
		&identity.GameName,
		&identity.TagLine,
		&identity.Region,
		&identity.ProfileIconID,
		&identity.SummonerLevel,
		&identity.Slug,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("get identity by puuid: %w", err)
	}

	return &identity, nil
}

func (r *PlayersRepository) GetPlayerBySlug(ctx context.Context, slug string) (*PlayerIdentity, error) {
	if strings.TrimSpace(slug) == "" {
		return nil, nil
	}

	var identity PlayerIdentity

	err := r.db.QueryRowContext(ctx, `
		SELECT
			id,
			puuid,
			COALESCE(game_name, ''),
			COALESCE(tag_line, ''),
			COALESCE(region, ''),
			COALESCE(profile_icon_id, 0),
			COALESCE(summoner_level, 0),
			COALESCE(slug, '')
		FROM players
		WHERE slug = $1
		LIMIT 1
	`, slug).Scan(
		&identity.ID,
		&identity.PUUID,
		&identity.GameName,
		&identity.TagLine,
		&identity.Region,
		&identity.ProfileIconID,
		&identity.SummonerLevel,
		&identity.Slug,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("get player by slug: %w", err)
	}

	return &identity, nil
}

func (r *PlayersRepository) GetOrCreateFallbackPlayer(ctx context.Context, queueType string, rankPosition int) (int64, error) {
	key := fmt.Sprintf("%s:%d", queueType, rankPosition)

	var id int64
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO players (
			puuid,
			game_name,
			tag_line,
			region,
			riot_name_source,
			last_seen_in_leaderboard_at,
			updated_at
		)
		VALUES (
			$1,
			$2,
			'',
			'RU',
			'synthetic',
			NOW(),
			NOW()
		)
		ON CONFLICT (puuid) DO UPDATE
		SET updated_at = NOW(),
		    last_seen_in_leaderboard_at = NOW()
		RETURNING id
	`, "synthetic:"+key, fmt.Sprintf("Player #%d", rankPosition)).Scan(&id)

	if err != nil {
		return 0, fmt.Errorf("get or create fallback player: %w", err)
	}

	return id, nil
}

func (r *PlayersRepository) GetPlayersNeedingEnrichment(ctx context.Context, limit int) ([]PlayerEnrichmentCandidate, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id,
			puuid,
			COALESCE(game_name, ''),
			COALESCE(tag_line, ''),
			COALESCE(profile_icon_id, 0),
			COALESCE(summoner_level, 0)
		FROM players
		WHERE puuid NOT LIKE 'synthetic:%'
		  AND (
				game_name IS NULL
				OR game_name = ''
				OR game_name = 'Unknown'
				OR tag_line IS NULL
				OR tag_line = ''
				OR summoner_level IS NULL
				OR summoner_level = 0
		  )
		ORDER BY updated_at ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get players needing enrichment: %w", err)
	}
	defer rows.Close()

	players := make([]PlayerEnrichmentCandidate, 0, limit)

	for rows.Next() {
		var p PlayerEnrichmentCandidate
		if err := rows.Scan(
			&p.ID,
			&p.PUUID,
			&p.GameName,
			&p.TagLine,
			&p.ProfileIconID,
			&p.SummonerLevel,
		); err != nil {
			return nil, fmt.Errorf("scan players needing enrichment: %w", err)
		}

		players = append(players, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows players needing enrichment: %w", err)
	}

	return players, nil
}

func (r *PlayersRepository) GetSeasonBackfillCandidates(
	ctx context.Context,
	limit int,
) ([]SeasonBackfillCandidate, error) {
	if limit <= 0 {
		limit = 5
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.id,
			p.puuid,
			COALESCE(p.slug, ''),
			lc.rank_position
		FROM leaderboard_current lc
		INNER JOIN players p ON p.id = lc.player_id
		LEFT JOIN player_sync_state pss ON pss.player_id = p.id
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
		  AND p.puuid NOT LIKE 'synthetic:%'
		  AND pss.season_backfill_completed_at IS NULL
		ORDER BY
			COALESCE(pss.season_backfill_last_run_at, TO_TIMESTAMP(0)) ASC,
			lc.rank_position ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get season backfill candidates: %w", err)
	}
	defer rows.Close()

	result := make([]SeasonBackfillCandidate, 0, limit)

	for rows.Next() {
		var c SeasonBackfillCandidate
		if err := rows.Scan(&c.ID, &c.PUUID, &c.Slug, &c.RankPosition); err != nil {
			return nil, fmt.Errorf("scan season backfill candidate: %w", err)
		}
		result = append(result, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows season backfill candidates: %w", err)
	}

	return result, nil
}

func (r *PlayersRepository) GetSeasonBackfillOngoingCandidates(
	ctx context.Context,
	limit int,
) ([]SeasonBackfillCandidate, error) {
	if limit <= 0 {
		return []SeasonBackfillCandidate{}, nil
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.id,
			p.puuid,
			COALESCE(p.slug, ''),
			lc.rank_position
		FROM leaderboard_current lc
		INNER JOIN players p ON p.id = lc.player_id
		INNER JOIN player_sync_state pss ON pss.player_id = p.id
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
		  AND p.puuid NOT LIKE 'synthetic:%'
		  AND pss.season_backfill_completed_at IS NULL
		ORDER BY
			COALESCE(pss.season_backfill_last_run_at, TO_TIMESTAMP(0)) ASC,
			COALESCE(pss.season_backfill_offset, 0) DESC,
			lc.rank_position ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get season backfill ongoing candidates: %w", err)
	}
	defer rows.Close()

	result := make([]SeasonBackfillCandidate, 0, limit)
	for rows.Next() {
		var c SeasonBackfillCandidate
		if err := rows.Scan(&c.ID, &c.PUUID, &c.Slug, &c.RankPosition); err != nil {
			return nil, fmt.Errorf("scan season backfill ongoing candidate: %w", err)
		}
		result = append(result, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows season backfill ongoing candidates: %w", err)
	}

	return result, nil
}

func (r *PlayersRepository) GetSeasonBackfillFreshCandidates(
	ctx context.Context,
	limit int,
) ([]SeasonBackfillCandidate, error) {
	if limit <= 0 {
		return []SeasonBackfillCandidate{}, nil
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.id,
			p.puuid,
			COALESCE(p.slug, ''),
			lc.rank_position
		FROM leaderboard_current lc
		INNER JOIN players p ON p.id = lc.player_id
		LEFT JOIN player_sync_state pss ON pss.player_id = p.id
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
		  AND p.puuid NOT LIKE 'synthetic:%'
		  AND pss.player_id IS NULL
		ORDER BY lc.rank_position ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get season backfill fresh candidates: %w", err)
	}
	defer rows.Close()

	result := make([]SeasonBackfillCandidate, 0, limit)
	for rows.Next() {
		var c SeasonBackfillCandidate
		if err := rows.Scan(&c.ID, &c.PUUID, &c.Slug, &c.RankPosition); err != nil {
			return nil, fmt.Errorf("scan season backfill fresh candidate: %w", err)
		}
		result = append(result, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows season backfill fresh candidates: %w", err)
	}

	return result, nil
}
