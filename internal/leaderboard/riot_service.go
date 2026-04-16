package leaderboard

import (
	"context"
	"log"
	"strings"
	"time"

	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

const enrichmentRequestDelay = 150 * time.Millisecond

type RiotService struct {
	client      *riot.Client
	playersRepo *PlayersRepository
	limit       int
}

func NewRiotService(client *riot.Client, playersRepo *PlayersRepository, limit int) *RiotService {
	if limit <= 0 {
		limit = 2000
	}

	return &RiotService{
		client:      client,
		playersRepo: playersRepo,
		limit:       limit,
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

	for i, entry := range entries {
		totalGames := entry.Wins + entry.Losses
		winRate := 0.0
		if totalGames > 0 {
			winRate = (float64(entry.Wins) / float64(totalGames)) * 100
		}

		player := model.Player{
			PUUID:         entry.PUUID,
			RankPosition:  i + 1,
			Name:          "Unknown",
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
	log.Printf("riot service: built %d leaderboard players", len(players))
	return players, time.Now(), nil
}

func (s *RiotService) EnrichMissingPlayers(limit int) error {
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
		log.Printf("enrichment: processing %d/%d puuid=%s", i+1, len(candidates), candidate.PUUID)

		gameName := candidate.GameName
		tagLine := candidate.TagLine
		profileIconID := candidate.ProfileIconID
		summonerLevel := candidate.SummonerLevel

		needsIdentity := strings.TrimSpace(gameName) == "" ||
			gameName == "Unknown" ||
			strings.TrimSpace(tagLine) == ""

		if needsIdentity {
			account, err := s.client.GetAccountByPUUID(candidate.PUUID)
			if err != nil {
				log.Printf("enrichment: account lookup failed for puuid=%s: %v", candidate.PUUID, err)
				if isRateLimitError(err) {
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
		if err != nil {
			log.Printf("enrichment: summoner lookup failed for puuid=%s: %v", candidate.PUUID, err)
			if isRateLimitError(err) {
				log.Printf("enrichment: hit rate limit, stopping current cycle early")
				return nil
			}
		} else {
			if summoner.ProfileIconID > 0 {
				profileIconID = summoner.ProfileIconID
			}
			if summoner.SummonerLevel > 0 {
				summonerLevel = summoner.SummonerLevel
			}
		}

		_, err = s.playersRepo.UpsertPlayerByPUUID(
			ctx,
			candidate.PUUID,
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
