package leaderboard

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

const enrichmentRequestDelay = 150 * time.Millisecond

type RiotService struct {
	client      *riot.Client
	playersRepo *PlayersRepository
	limit       int

	mu                     sync.Mutex
	enrichmentCooldownTill time.Time
	badRequestCooldownByID map[int64]time.Time
}

func NewRiotService(client *riot.Client, playersRepo *PlayersRepository, limit int) *RiotService {
	if limit <= 0 {
		limit = 2000
	}

	return &RiotService{
		client:      client,
		playersRepo: playersRepo,
		limit:       limit,
		badRequestCooldownByID: make(map[int64]time.Time),
	}
}

func (s *RiotService) GetTopPlayers() ([]model.Player, time.Time, error) {
	entries, err := s.client.GetTopSoloQueueRU()
	if err != nil {
		return nil, time.Time{}, err
	}

	if len(entries) > s.limit {
		entries = entries[:s.limit]
	}

	players := make([]model.Player, 0, len(entries))
	seenPUUID := make(map[string]struct{}, len(entries))
	withSummonerID := 0

	for i, entry := range entries {
		puuid := strings.TrimSpace(entry.PUUID)
		if puuid == "" {
			continue
		}
		if _, exists := seenPUUID[puuid]; exists {
			continue
		}
		seenPUUID[puuid] = struct{}{}
		if strings.TrimSpace(entry.SummonerID) != "" {
			withSummonerID++
		}
		totalGames := entry.Wins + entry.Losses
		winRate := 0.0
		if totalGames > 0 {
			winRate = (float64(entry.Wins) / float64(totalGames)) * 100
		}

		displayName := strings.TrimSpace(entry.SummonerName)
		if displayName == "" {
			displayName = "Unknown"
		}

		player := model.Player{
			PUUID:         puuid,
			SummonerID:    entry.SummonerID,
			RankPosition:  i + 1,
			Name:          displayName,
			TagLine:       "",
			ProfileIconID: 0,
			Tier:          formatTier(entry.Tier),
			LP:            entry.LeaguePoints,
			Wins:          entry.Wins,
			Losses:        entry.Losses,
			WinRate:       winRate,
			MostPlayed:    nil,
		}

		players = append(players, player)
	}
	log.Printf(
		"riot service: built %d leaderboard players (with summoner_id=%d)",
		len(players),
		withSummonerID,
	)
	return players, time.Now(), nil
}

func (s *RiotService) EnrichMissingPlayers(limit int) error {
	s.mu.Lock()
	cooldownTill := s.enrichmentCooldownTill
	s.mu.Unlock()
	if !cooldownTill.IsZero() && time.Now().Before(cooldownTill) {
		return nil
	}

	if limit <= 0 {
		limit = 20
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	candidates, err := s.playersRepo.GetPlayersNeedingEnrichment(ctx, limit)
	if err != nil {
		return err
	}

	log.Printf("enrichment: found %d players needing enrichment", len(candidates))

	for i, candidate := range candidates {
		s.mu.Lock()
		badReqCooldownTil := s.badRequestCooldownByID[candidate.ID]
		s.mu.Unlock()
		if !badReqCooldownTil.IsZero() && time.Now().Before(badReqCooldownTil) {
			continue
		}

		log.Printf("enrichment: processing %d/%d puuid=%s", i+1, len(candidates), candidate.PUUID)

		gameName := candidate.GameName
		tagLine := candidate.TagLine
		summonerID := candidate.SummonerID
		profileIconID := candidate.ProfileIconID
		summonerLevel := candidate.SummonerLevel

		needsIdentity := strings.TrimSpace(gameName) == "" ||
			gameName == "Unknown" ||
			strings.TrimSpace(tagLine) == ""

		accountBadRequest := false
		if needsIdentity {
			account, err := s.client.GetAccountByPUUID(candidate.PUUID)
			if err != nil {
				log.Printf("enrichment: account lookup failed for puuid=%s: %v", candidate.PUUID, err)
				if isBadRequestError(err) {
					accountBadRequest = true
				}
				if isRateLimitError(err) {
					s.mu.Lock()
					s.enrichmentCooldownTill = time.Now().Add(3 * time.Minute)
					s.mu.Unlock()
					log.Printf("enrichment: hit rate limit, stopping current cycle early")
					return nil
				}
			} else {
				if strings.TrimSpace(account.GameName) != "" {
					gameName = account.GameName
				}
				if strings.TrimSpace(account.TagLine) != "" {
					tagLine = account.TagLine
				}
			}
		}

		summoner, err := s.client.GetSummonerByPUUID(candidate.PUUID)
		summonerBadRequest := false
		if err != nil {
			if isBadRequestError(err) {
				summonerBadRequest = true
				// Prefer canonical summoner_id from ladder data.
				if sid := strings.TrimSpace(summonerID); sid != "" {
					byID, errByID := s.client.GetSummonerByID(sid)
					if errByID == nil && byID != nil {
						summoner = byID
						err = nil
						summonerBadRequest = false
					}
				}
				// Legacy fallback: some old rows may have encrypted summoner id in puuid column.
				if err != nil {
					byID, errByID := s.client.GetSummonerByID(candidate.PUUID)
					if errByID == nil && byID != nil {
						summoner = byID
						err = nil
						summonerBadRequest = false
					}
				}
			}
		}

		if err != nil && isBadRequestError(err) && isResolvableRiotID(gameName, tagLine) {
			accountByRiotID, errByRiotID := s.client.GetAccountByRiotID(gameName, tagLine)
			if errByRiotID == nil && accountByRiotID != nil && strings.TrimSpace(accountByRiotID.PUUID) != "" {
				resolvedPUUID := strings.TrimSpace(accountByRiotID.PUUID)
				if resolvedPUUID != candidate.PUUID {
					if repairErr := s.playersRepo.RepairPlayerIdentifiersByID(
						ctx,
						candidate.ID,
						resolvedPUUID,
						summonerID,
					); repairErr != nil {
						log.Printf("enrichment: repair by riot-id failed player_id=%d: %v", candidate.ID, repairErr)
					}
					candidate.PUUID = resolvedPUUID
				}

				summonerRetry, retryErr := s.client.GetSummonerByPUUID(candidate.PUUID)
				if retryErr == nil {
					summoner = summonerRetry
					err = nil
					summonerBadRequest = false
				}
			}
		}

		if err != nil {
			log.Printf("enrichment: summoner lookup failed for puuid=%s: %v", candidate.PUUID, err)
			if accountBadRequest && summonerBadRequest {
				disableUntil := time.Now().Add(12 * time.Hour)
				s.mu.Lock()
				s.badRequestCooldownByID[candidate.ID] = disableUntil
				s.mu.Unlock()
				if setErr := s.playersRepo.SetEnrichmentCooldown(
					ctx,
					candidate.ID,
					disableUntil,
					err.Error(),
				); setErr != nil {
					log.Printf("enrichment: failed to persist cooldown player_id=%d: %v", candidate.ID, setErr)
				}
			}
			if isRateLimitError(err) {
				s.mu.Lock()
				s.enrichmentCooldownTill = time.Now().Add(3 * time.Minute)
				s.mu.Unlock()
				log.Printf("enrichment: hit rate limit, stopping current cycle early")
				return nil
			}
		} else {
			resolvedPUUID := strings.TrimSpace(candidate.PUUID)
			if strings.TrimSpace(summoner.ID) != "" {
				summonerID = summoner.ID
			}
			if strings.TrimSpace(summoner.PUUID) != "" {
				resolvedPUUID = strings.TrimSpace(summoner.PUUID)
			}
			if summoner.ProfileIconID > 0 {
				profileIconID = summoner.ProfileIconID
			}
			if summoner.SummonerLevel > 0 {
				summonerLevel = summoner.SummonerLevel
			}

			if err := s.playersRepo.RepairPlayerIdentifiersByID(
				ctx,
				candidate.ID,
				resolvedPUUID,
				summonerID,
			); err != nil {
				log.Printf("enrichment: identifiers repair failed for player_id=%d: %v", candidate.ID, err)
			}

			candidate.PUUID = resolvedPUUID
		}

		_, err = s.playersRepo.UpsertPlayerByPUUID(
			ctx,
			candidate.PUUID,
			summonerID,
			gameName,
			tagLine,
			"RU",
			profileIconID,
			summonerLevel,
		)
		if err != nil {
			log.Printf("enrichment: upsert failed for puuid=%s: %v", candidate.PUUID, err)
			continue
		}
		if clearErr := s.playersRepo.ClearEnrichmentCooldown(ctx, candidate.ID); clearErr != nil {
			log.Printf("enrichment: failed to clear cooldown player_id=%d: %v", candidate.ID, clearErr)
		}

		if i < len(candidates)-1 {
			time.Sleep(enrichmentRequestDelay)
		}
	}

	return nil
}

func formatTier(tier string) string {
	switch strings.ToUpper(tier) {
	case "CHALLENGER":
		return "Challenger"
	case "GRANDMASTER":
		return "Grandmaster"
	case "MASTER":
		return "Master"
	default:
		return tier
	}
}

func isResolvableRiotID(gameName, tagLine string) bool {
	gameName = strings.TrimSpace(gameName)
	tagLine = strings.TrimSpace(tagLine)
	if gameName == "" || gameName == "Unknown" {
		return false
	}
	return tagLine != ""
}
