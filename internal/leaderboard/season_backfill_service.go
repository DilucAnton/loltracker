package leaderboard

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"lol-leaderboard/internal/riot"
)

const (
	seasonBackfillPlayerBatchSize  = 3
	seasonBackfillMatchPageSize    = 20
	seasonBackfillRequestDelay     = 200 * time.Millisecond
	seasonBackfillMinCycleInterval = 30 * time.Second
)

type SeasonBackfillService struct {
	playersRepo         *PlayersRepository
	playerMatchesRepo   *PlayerMatchesRepository
	playerSyncStateRepo *PlayerSyncStateRepository
	championStatsRepo   *ChampionStatsRepository
	riotClient          *riot.Client

	mu                    sync.Mutex
	badRequestCooldownByID map[int64]time.Time
}

func NewSeasonBackfillService(
	playersRepo *PlayersRepository,
	playerMatchesRepo *PlayerMatchesRepository,
	playerSyncStateRepo *PlayerSyncStateRepository,
	championStatsRepo *ChampionStatsRepository,
	riotClient *riot.Client,
) *SeasonBackfillService {
	return &SeasonBackfillService{
		playersRepo:         playersRepo,
		playerMatchesRepo:   playerMatchesRepo,
		playerSyncStateRepo: playerSyncStateRepo,
		championStatsRepo:   championStatsRepo,
		riotClient:          riotClient,
		badRequestCooldownByID: make(map[int64]time.Time),
	}
}

func (s *SeasonBackfillService) RunSeasonBackfillCycle(ctx context.Context) error {
	ongoingLimit := seasonBackfillPlayerBatchSize
	freshLimit := 0
	if seasonBackfillPlayerBatchSize > 1 {
		ongoingLimit = seasonBackfillPlayerBatchSize - 1
		freshLimit = 1
	}

	candidates := make([]SeasonBackfillCandidate, 0, seasonBackfillPlayerBatchSize)

	ongoing, err := s.playersRepo.GetSeasonBackfillOngoingCandidates(ctx, ongoingLimit)
	if err != nil {
		return err
	}
	candidates = append(candidates, ongoing...)

	if freshLimit > 0 && len(candidates) < seasonBackfillPlayerBatchSize {
		fresh, err := s.playersRepo.GetSeasonBackfillFreshCandidates(ctx, seasonBackfillPlayerBatchSize-len(candidates))
		if err != nil {
			return err
		}
		candidates = append(candidates, fresh...)
	}

	if len(candidates) < seasonBackfillPlayerBatchSize {
		rest, err := s.playersRepo.GetSeasonBackfillCandidates(ctx, seasonBackfillPlayerBatchSize-len(candidates))
		if err != nil {
			return err
		}

		seen := make(map[int64]struct{}, len(candidates))
		for _, c := range candidates {
			seen[c.ID] = struct{}{}
		}
		for _, c := range rest {
			if _, ok := seen[c.ID]; ok {
				continue
			}
			candidates = append(candidates, c)
			if len(candidates) >= seasonBackfillPlayerBatchSize {
				break
			}
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	for _, candidate := range candidates {
		if err := s.backfillPlayer(ctx, candidate); err != nil {
			if isRateLimitError(err) {
				return nil
			}
			log.Printf("season backfill: player_id=%d failed: %v", candidate.ID, err)
		}
	}

	return nil
}

func (s *SeasonBackfillService) backfillPlayer(
	ctx context.Context,
	candidate SeasonBackfillCandidate,
) error {
	s.mu.Lock()
	cooldownTil := s.badRequestCooldownByID[candidate.ID]
	s.mu.Unlock()
	if !cooldownTil.IsZero() && time.Now().Before(cooldownTil) {
		return nil
	}

	if strings.TrimSpace(candidate.PUUID) == "" {
		return nil
	}

	now := time.Now()
	state, err := s.playerSyncStateRepo.GetByPlayerID(ctx, candidate.ID)
	if err != nil {
		return err
	}
	if state != nil && state.SeasonBackfillDoneAt != nil {
		return nil
	}
	if state != nil && state.SeasonBackfillLastRun != nil && time.Since(*state.SeasonBackfillLastRun) < seasonBackfillMinCycleInterval {
		return nil
	}

	offset := 0
	if state != nil && state.SeasonBackfillOffset > 0 {
		offset = state.SeasonBackfillOffset
	}

	matchIDs, err := s.riotClient.GetMatchIDsByPUUID(candidate.PUUID, offset, seasonBackfillMatchPageSize)
	if err != nil {
		if isBadRequestError(err) {
			resolvedPUUID, resolvedSummonerID, resolveErr := s.tryResolveIdentifiersByPossibleSummonerID(candidate.PUUID)
			if resolveErr == nil && strings.TrimSpace(resolvedPUUID) != "" && resolvedPUUID != candidate.PUUID {
				if repairErr := s.playersRepo.RepairPlayerIdentifiersByID(ctx, candidate.ID, resolvedPUUID, resolvedSummonerID); repairErr != nil {
					log.Printf("season backfill: identifiers repair failed player_id=%d: %v", candidate.ID, repairErr)
				}
				candidate.PUUID = resolvedPUUID
				matchIDs, err = s.riotClient.GetMatchIDsByPUUID(candidate.PUUID, offset, seasonBackfillMatchPageSize)
			}
			if err != nil && isBadRequestError(err) {
				identity, identityErr := s.playersRepo.GetPlayerByID(ctx, candidate.ID)
				if identityErr == nil && identity != nil && isResolvableRiotID(identity.GameName, identity.TagLine) {
					account, errByRiotID := s.riotClient.GetAccountByRiotID(identity.GameName, identity.TagLine)
					if errByRiotID == nil && account != nil && strings.TrimSpace(account.PUUID) != "" {
						resolvedPUUID = strings.TrimSpace(account.PUUID)
						if resolvedPUUID != candidate.PUUID {
							if repairErr := s.playersRepo.RepairPlayerIdentifiersByID(
								ctx,
								candidate.ID,
								resolvedPUUID,
								identity.SummonerID,
							); repairErr != nil {
								log.Printf("season backfill: repair by riot-id failed player_id=%d: %v", candidate.ID, repairErr)
							}
							candidate.PUUID = resolvedPUUID
						}
						matchIDs, err = s.riotClient.GetMatchIDsByPUUID(candidate.PUUID, offset, seasonBackfillMatchPageSize)
					}
				}
			}
		}
	}
	if err != nil {
		if isBadRequestError(err) {
			s.mu.Lock()
			s.badRequestCooldownByID[candidate.ID] = time.Now().Add(6 * time.Hour)
			s.mu.Unlock()
			_ = s.playerSyncStateRepo.UpdateSeasonBackfillProgress(ctx, candidate.ID, offset, 0, "bad_request", now)
			return nil
		}
		status := "pending"
		if isRateLimitError(err) {
			status = "rate_limited"
		}
		_ = s.playerSyncStateRepo.UpdateSeasonBackfillProgress(ctx, candidate.ID, offset, 0, status, now)
		return err
	}

	if len(matchIDs) == 0 {
		return s.playerSyncStateRepo.MarkSeasonBackfillCompleted(ctx, candidate.ID, now)
	}

	nextOffset := offset
	addedRankedSolo := 0
	reachedSeasonStart := false

	for i, matchID := range matchIDs {
		nextOffset = offset + i + 1

		exists, err := s.playerMatchesRepo.HasMatchForPlayer(ctx, candidate.ID, matchID)
		if err != nil {
			return err
		}
		if exists {
			if i < len(matchIDs)-1 {
				time.Sleep(seasonBackfillRequestDelay)
			}
			continue
		}

		match, err := s.riotClient.GetMatchByID(matchID)
		if err != nil {
			if isRateLimitError(err) {
				_ = s.playerSyncStateRepo.UpdateSeasonBackfillProgress(
					ctx,
					candidate.ID,
					nextOffset-1,
					addedRankedSolo,
					"rate_limited",
					now,
				)
				return err
			}
			if i < len(matchIDs)-1 {
				time.Sleep(seasonBackfillRequestDelay)
			}
			continue
		}

		gameEndAt := time.Now()
		if match.Info.GameEndTimestamp > 0 {
			gameEndAt = time.UnixMilli(match.Info.GameEndTimestamp)
		} else if match.Info.GameCreation > 0 {
			gameEndAt = time.UnixMilli(match.Info.GameCreation)
		}

		if gameEndAt.Before(Season2026Start) {
			reachedSeasonStart = true
			break
		}

		if match.Info.QueueID != 420 {
			if i < len(matchIDs)-1 {
				time.Sleep(seasonBackfillRequestDelay)
			}
			continue
		}

		var participant *riot.MatchParticipantDTO
		for j := range match.Info.Participants {
			if match.Info.Participants[j].PUUID == candidate.PUUID {
				participant = &match.Info.Participants[j]
				break
			}
		}
		if participant == nil {
			if i < len(matchIDs)-1 {
				time.Sleep(seasonBackfillRequestDelay)
			}
			continue
		}

		err = s.playerMatchesRepo.SavePlayerMatch(ctx, PlayerMatchRecord{
			PlayerID:     candidate.ID,
			MatchID:      matchID,
			QueueID:      match.Info.QueueID,
			ChampionName: participant.ChampionName,
			Win:          participant.Win,
			Kills:        participant.Kills,
			Deaths:       participant.Deaths,
			Assists:      participant.Assists,
			GameEndAt:    gameEndAt,
		})
		if err != nil {
			return err
		}

		addedRankedSolo++

		if i < len(matchIDs)-1 {
			time.Sleep(seasonBackfillRequestDelay)
		}
	}

	if err := s.playerSyncStateRepo.UpdateSeasonBackfillProgress(
		ctx,
		candidate.ID,
		nextOffset,
		addedRankedSolo,
		"running",
		now,
	); err != nil {
		return err
	}

	if addedRankedSolo > 0 {
		if err := s.rebuildChampionStatsSeason2026(ctx, candidate.ID); err != nil {
			return err
		}
		if err := s.playerSyncStateRepo.TouchChampionStatsUpdate(ctx, candidate.ID, now); err != nil {
			return err
		}
	}

	if reachedSeasonStart {
		if err := s.playerSyncStateRepo.MarkSeasonBackfillCompleted(ctx, candidate.ID, now); err != nil {
			return err
		}
		log.Printf(
			"season backfill: completed player_id=%d rank=%d offset=%d loaded_ranked_solo=%d",
			candidate.ID,
			candidate.RankPosition,
			nextOffset,
			addedRankedSolo,
		)
		return nil
	}

	log.Printf(
		"season backfill: progressed player_id=%d rank=%d next_offset=%d loaded_ranked_solo=%d",
		candidate.ID,
		candidate.RankPosition,
		nextOffset,
		addedRankedSolo,
	)

	return nil
}

func (s *SeasonBackfillService) tryResolveIdentifiersByPossibleSummonerID(
	rawIdentifier string,
) (resolvedPUUID string, resolvedSummonerID string, err error) {
	id := strings.TrimSpace(rawIdentifier)
	if id == "" {
		return "", "", nil
	}

	summoner, err := s.riotClient.GetSummonerByID(id)
	if err != nil || summoner == nil {
		return "", "", err
	}

	return strings.TrimSpace(summoner.PUUID), strings.TrimSpace(summoner.ID), nil
}

func (s *SeasonBackfillService) rebuildChampionStatsSeason2026(ctx context.Context, playerID int64) error {
	matches, err := s.playerMatchesRepo.GetRankedSoloMatchesByPlayerIDSince(ctx, playerID, Season2026Start, 8000)
	if err != nil {
		return err
	}

	type agg struct {
		championName string
		games        int
		wins         int
		losses       int
	}

	byChampion := map[string]*agg{}
	for _, match := range matches {
		name := strings.TrimSpace(match.ChampionName)
		if name == "" {
			continue
		}
		entry, ok := byChampion[name]
		if !ok {
			entry = &agg{championName: name}
			byChampion[name] = entry
		}
		entry.games++
		if match.Win {
			entry.wins++
		} else {
			entry.losses++
		}
	}

	stats := make([]ChampionStatInput, 0, len(byChampion))
	for _, entry := range byChampion {
		stats = append(stats, ChampionStatInput{
			PlayerID:     playerID,
			ChampionName: entry.championName,
			PeriodType:   ChampionStatsPeriodSeason2026,
			Games:        entry.games,
			Wins:         entry.wins,
			Losses:       entry.losses,
		})
	}

	if err := s.championStatsRepo.ReplacePlayerChampionStats(
		ctx,
		playerID,
		ChampionStatsPeriodSeason2026,
		stats,
	); err != nil {
		return fmt.Errorf("replace season champion stats: %w", err)
	}

	return nil
}
