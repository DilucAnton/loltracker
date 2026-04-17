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
	ChampionStatsPeriod30d        = "30d"
	ChampionStatsPeriodSeason2026 = "season_2026"

	playerMatchSyncBatchSize    = 10
	playerMatchSyncRequestDelay = 200 * time.Millisecond
	playerMatchSyncTTL          = 15 * time.Minute
)

// Riot official kickoff for Ranked Season 1 2026:
// 2026-01-08 12:00 local server time.
// RU server timezone is MSK (UTC+3), therefore UTC is 09:00.
var Season2026Start = time.Date(2026, 1, 8, 9, 0, 0, 0, time.UTC)

type PlayerMatchSyncService struct {
	playersRepo         *PlayersRepository
	playerMatchesRepo   *PlayerMatchesRepository
	playerSyncStateRepo *PlayerSyncStateRepository
	championStatsRepo   *ChampionStatsRepository
	riotClient          *riot.Client

	mu       sync.Mutex
	inflight map[int64]struct{}
}

func NewPlayerMatchSyncService(
	playersRepo *PlayersRepository,
	playerMatchesRepo *PlayerMatchesRepository,
	playerSyncStateRepo *PlayerSyncStateRepository,
	championStatsRepo *ChampionStatsRepository,
	riotClient *riot.Client,
) *PlayerMatchSyncService {
	return &PlayerMatchSyncService{
		playersRepo:         playersRepo,
		playerMatchesRepo:   playerMatchesRepo,
		playerSyncStateRepo: playerSyncStateRepo,
		championStatsRepo:   championStatsRepo,
		riotClient:          riotClient,
		inflight:            make(map[int64]struct{}),
	}
}

func (s *PlayerMatchSyncService) tryStartSync(playerID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.inflight[playerID]; exists {
		return false
	}

	s.inflight[playerID] = struct{}{}
	return true
}

func (s *PlayerMatchSyncService) finishSync(playerID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inflight, playerID)
}

func (s *PlayerMatchSyncService) RefreshPlayerRankedSoloDataBySlug(slug string) error {
	if strings.TrimSpace(slug) == "" {
		return fmt.Errorf("empty slug")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	playerIdentity, err := s.playersRepo.GetPlayerBySlug(ctx, slug)
	if err != nil {
		return err
	}
	if playerIdentity == nil {
		return fmt.Errorf("player not found by slug")
	}

	if !s.tryStartSync(playerIdentity.ID) {
		return nil
	}
	defer s.finishSync(playerIdentity.ID)

	shouldSync, err := s.shouldSyncPlayer(ctx, playerIdentity.ID)
	if err != nil {
		return err
	}
	if !shouldSync {
		return nil
	}

	log.Printf("player match sync: running slug=%s player_id=%d", slug, playerIdentity.ID)

	matchIDs, err := s.riotClient.GetMatchIDsByPUUID(playerIdentity.PUUID, 0, playerMatchSyncBatchSize)
	if err != nil {
		if isBadRequestError(err) {
			resolvedPUUID, resolvedSummonerID, resolveErr := s.tryResolveIdentifiersByPossibleSummonerID(playerIdentity.PUUID)
			if resolveErr == nil && strings.TrimSpace(resolvedPUUID) != "" && resolvedPUUID != playerIdentity.PUUID {
				if repairErr := s.playersRepo.RepairPlayerIdentifiersByID(ctx, playerIdentity.ID, resolvedPUUID, resolvedSummonerID); repairErr != nil {
					log.Printf("player match sync: identifiers repair failed player_id=%d: %v", playerIdentity.ID, repairErr)
				}
				playerIdentity.PUUID = resolvedPUUID
				if strings.TrimSpace(resolvedSummonerID) != "" {
					playerIdentity.SummonerID = resolvedSummonerID
				}
				matchIDs, err = s.riotClient.GetMatchIDsByPUUID(playerIdentity.PUUID, 0, playerMatchSyncBatchSize)
			}
			if err != nil && isBadRequestError(err) && isResolvableRiotIDPair(playerIdentity.GameName, playerIdentity.TagLine) {
				account, errByRiotID := s.riotClient.GetAccountByRiotID(playerIdentity.GameName, playerIdentity.TagLine)
				if errByRiotID == nil && account != nil && strings.TrimSpace(account.PUUID) != "" {
					resolvedPUUID = strings.TrimSpace(account.PUUID)
					if resolvedPUUID != playerIdentity.PUUID {
						if repairErr := s.playersRepo.RepairPlayerIdentifiersByID(
							ctx,
							playerIdentity.ID,
							resolvedPUUID,
							playerIdentity.SummonerID,
						); repairErr != nil {
							log.Printf("player match sync: repair by riot-id failed player_id=%d: %v", playerIdentity.ID, repairErr)
						}
						playerIdentity.PUUID = resolvedPUUID
					}
					matchIDs, err = s.riotClient.GetMatchIDsByPUUID(playerIdentity.PUUID, 0, playerMatchSyncBatchSize)
				}
			}
		}
	}
	if err != nil {
		return err
	}

	now := time.Now()
	newRankedSoloMatches := 0
	hitRateLimit := false

	for i, matchID := range matchIDs {
		exists, err := s.playerMatchesRepo.HasMatchForPlayer(ctx, playerIdentity.ID, matchID)
		if err != nil {
			return err
		}
		if exists {
			continue
		}

		match, err := s.riotClient.GetMatchByID(matchID)
		if err != nil {
			if isRateLimitError(err) {
				hitRateLimit = true
				log.Printf("player match sync: rate limited slug=%s player_id=%d", slug, playerIdentity.ID)
				break
			}
			continue
		}

		if match.Info.QueueID != 420 {
			if i < len(matchIDs)-1 {
				time.Sleep(playerMatchSyncRequestDelay)
			}
			continue
		}

		var participant *riot.MatchParticipantDTO
		for j := range match.Info.Participants {
			if match.Info.Participants[j].PUUID == playerIdentity.PUUID {
				participant = &match.Info.Participants[j]
				break
			}
		}
		if participant == nil {
			if i < len(matchIDs)-1 {
				time.Sleep(playerMatchSyncRequestDelay)
			}
			continue
		}

		gameEndAt := time.Now()
		if match.Info.GameEndTimestamp > 0 {
			gameEndAt = time.UnixMilli(match.Info.GameEndTimestamp)
		} else if match.Info.GameCreation > 0 {
			gameEndAt = time.UnixMilli(match.Info.GameCreation)
		}

		err = s.playerMatchesRepo.SavePlayerMatch(ctx, PlayerMatchRecord{
			PlayerID:     playerIdentity.ID,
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

		newRankedSoloMatches++

		if i < len(matchIDs)-1 {
			time.Sleep(playerMatchSyncRequestDelay)
		}
	}

	if err := s.playerSyncStateRepo.TouchMatchSync(ctx, playerIdentity.ID, now); err != nil {
		return err
	}

	if newRankedSoloMatches == 0 {
		if hitRateLimit {
			log.Printf("player match sync: stopped early by rate limit slug=%s player_id=%d", slug, playerIdentity.ID)
		}
		return nil
	}

	if err := s.rebuildChampionStats30d(ctx, playerIdentity.ID); err != nil {
		return err
	}

	if err := s.rebuildChampionStatsSeason2026(ctx, playerIdentity.ID); err != nil {
		return err
	}

	if err := s.playerSyncStateRepo.TouchChampionStatsUpdate(ctx, playerIdentity.ID, now); err != nil {
		return err
	}

	log.Printf(
		"player match sync: completed slug=%s player_id=%d new_ranked_solo=%d rate_limited=%t",
		slug,
		playerIdentity.ID,
		newRankedSoloMatches,
		hitRateLimit,
	)

	return nil
}

func (s *PlayerMatchSyncService) shouldSyncPlayer(ctx context.Context, playerID int64) (bool, error) {
	state, err := s.playerSyncStateRepo.GetByPlayerID(ctx, playerID)
	if err != nil {
		return false, err
	}
	if state == nil || state.LastMatchSyncAt == nil {
		return true, nil
	}

	return time.Since(*state.LastMatchSyncAt) >= playerMatchSyncTTL, nil
}

func (s *PlayerMatchSyncService) rebuildChampionStats30d(ctx context.Context, playerID int64) error {
	since := time.Now().AddDate(0, 0, -30)

	matches, err := s.playerMatchesRepo.GetRankedSoloMatchesByPlayerIDSince(ctx, playerID, since, 500)
	if err != nil {
		return err
	}

	return s.replaceChampionStatsForPeriod(ctx, playerID, ChampionStatsPeriod30d, matches)
}

func (s *PlayerMatchSyncService) rebuildChampionStatsSeason2026(ctx context.Context, playerID int64) error {
	matches, err := s.playerMatchesRepo.GetRankedSoloMatchesByPlayerIDSince(ctx, playerID, Season2026Start, 5000)
	if err != nil {
		return err
	}

	return s.replaceChampionStatsForPeriod(ctx, playerID, ChampionStatsPeriodSeason2026, matches)
}

func (s *PlayerMatchSyncService) replaceChampionStatsForPeriod(
	ctx context.Context,
	playerID int64,
	periodType string,
	matches []PlayerMatchRecord,
) error {
	type agg struct {
		ChampionName string
		Games        int
		Wins         int
		Losses       int
	}

	byChampion := map[string]*agg{}

	for _, match := range matches {
		name := strings.TrimSpace(match.ChampionName)
		if name == "" {
			continue
		}

		entry, ok := byChampion[name]
		if !ok {
			entry = &agg{ChampionName: name}
			byChampion[name] = entry
		}

		entry.Games++
		if match.Win {
			entry.Wins++
		} else {
			entry.Losses++
		}
	}

	stats := make([]ChampionStatInput, 0, len(byChampion))
	for _, entry := range byChampion {
		stats = append(stats, ChampionStatInput{
			PlayerID:     playerID,
			ChampionName: entry.ChampionName,
			PeriodType:   periodType,
			Games:        entry.Games,
			Wins:         entry.Wins,
			Losses:       entry.Losses,
		})
	}

	return s.championStatsRepo.ReplacePlayerChampionStats(ctx, playerID, periodType, stats)
}

func isRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "status 429")
}

func isResolvableRiotIDPair(gameName, tagLine string) bool {
	gameName = strings.TrimSpace(gameName)
	tagLine = strings.TrimSpace(tagLine)
	if gameName == "" || gameName == "Unknown" {
		return false
	}
	return tagLine != ""
}

func isBadRequestError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "status 400")
}

func (s *PlayerMatchSyncService) tryResolveIdentifiersByPossibleSummonerID(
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
