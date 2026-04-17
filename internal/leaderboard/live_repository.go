package leaderboard

import (
	"context"
	"fmt"
)

type LiveApexCandidate struct {
	PlayerID      int64
	PUUID         string
	SummonerID    string
	Slug          string
	Name          string
	TagLine       string
	ProfileIconID int
	SummonerLevel int
	RankPosition  int
	Tier          string
	LP            int
}

func (r *Repository) GetLiveApexCandidates(ctx context.Context, limit int) ([]LiveApexCandidate, error) {
	if limit <= 0 {
		limit = 3000
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.id,
			COALESCE(p.puuid, ''),
			COALESCE(p.summoner_id, ''),
			COALESCE(p.slug, ''),
			COALESCE(p.game_name, 'Unknown'),
			COALESCE(p.tag_line, ''),
			COALESCE(p.profile_icon_id, 0),
			COALESCE(p.summoner_level, 0),
			lc.rank_position,
			COALESCE(lc.tier, ''),
			COALESCE(lc.lp, 0)
		FROM leaderboard_current lc
		INNER JOIN players p ON p.id = lc.player_id
		WHERE lc.queue_type = 'RANKED_SOLO_5x5'
		  AND p.puuid NOT LIKE 'synthetic:%'
		ORDER BY lc.rank_position ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get live apex candidates: %w", err)
	}
	defer rows.Close()

	result := make([]LiveApexCandidate, 0, limit)
	for rows.Next() {
		var item LiveApexCandidate
		if err := rows.Scan(
			&item.PlayerID,
			&item.PUUID,
			&item.SummonerID,
			&item.Slug,
			&item.Name,
			&item.TagLine,
			&item.ProfileIconID,
			&item.SummonerLevel,
			&item.RankPosition,
			&item.Tier,
			&item.LP,
		); err != nil {
			return nil, fmt.Errorf("scan live apex candidates: %w", err)
		}
		result = append(result, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows live apex candidates: %w", err)
	}

	return result, nil
}
