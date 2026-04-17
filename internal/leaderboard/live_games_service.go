package leaderboard

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

const (
	liveGamesRefreshInterval = 45 * time.Second
	liveGamesProbeBatchSize  = 80
	liveGamesStickyProbes    = 20
	liveGamesResolveBatch    = 0
	liveGamesRequestDelay    = 120 * time.Millisecond
)

type liveGamesSnapshot struct {
	GeneratedAt          time.Time
	LastSuccessfulSyncAt *time.Time
	Notice               string
	TotalApexPlayers     int
	ApexWithSummonerID   int
	Games                []model.LiveGameCard
	PlayingApex          []model.LivePlayingApexRow
	ActiveSummonerIDs    map[string]struct{}
}

type LiveGamesService struct {
	repo        *Repository
	playersRepo *PlayersRepository
	riotClient  *riot.Client

	mu                        sync.Mutex
	refreshing                bool
	probeCursor               int
	leagueFallbackCooldownTil time.Time
	cache                     liveGamesSnapshot
}

func NewLiveGamesService(
	repo *Repository,
	playersRepo *PlayersRepository,
	riotClient *riot.Client,
) *LiveGamesService {
	return &LiveGamesService{
		repo:        repo,
		playersRepo: playersRepo,
		riotClient:  riotClient,
		cache: liveGamesSnapshot{
			ActiveSummonerIDs: map[string]struct{}{},
		},
	}
}

func (s *LiveGamesService) GetLiveGamesPage() (model.LiveGamesPageData, error) {
	shouldRefresh := false
	var prevActive map[string]struct{}

	s.mu.Lock()
	if s.cache.GeneratedAt.IsZero() || time.Since(s.cache.GeneratedAt) >= liveGamesRefreshInterval {
		if !s.refreshing {
			s.refreshing = true
			shouldRefresh = true
			prevActive = make(map[string]struct{}, len(s.cache.ActiveSummonerIDs))
			for id := range s.cache.ActiveSummonerIDs {
				prevActive[id] = struct{}{}
			}
		}
	}
	s.mu.Unlock()

	if shouldRefresh {
		snapshot, err := s.buildSnapshot(prevActive)

		s.mu.Lock()
		s.refreshing = false
		if err != nil {
			if s.cache.GeneratedAt.IsZero() {
				s.mu.Unlock()
				return model.LiveGamesPageData{}, err
			}
			log.Printf("live games: snapshot refresh failed, serving stale cache: %v", err)
		} else {
			s.cache = snapshot
		}
		s.mu.Unlock()
	}

	s.mu.Lock()
	snapshot := s.cache
	s.mu.Unlock()

	return model.LiveGamesPageData{
		PageKind:             "live",
		Title:                "RU Checker · Игры сейчас",
		GeneratedAt:          snapshot.GeneratedAt,
		LastSuccessfulSyncAt: snapshot.LastSuccessfulSyncAt,
		AutoRefreshSeconds:   int(liveGamesRefreshInterval.Seconds()),
		ProbeBatchSize:       liveGamesProbeBatchSize,
		TotalApexPlayers:     snapshot.TotalApexPlayers,
		ApexWithSummonerID:   snapshot.ApexWithSummonerID,
		ApexPlayingNow:       len(snapshot.PlayingApex),
		GamesCount:           len(snapshot.Games),
		Notice:               snapshot.Notice,
		Games:                snapshot.Games,
		PlayingApex:          snapshot.PlayingApex,
	}, nil
}

func (s *LiveGamesService) buildSnapshot(prevActive map[string]struct{}) (liveGamesSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	candidates, err := s.repo.GetLiveApexCandidates(ctx, 2500)
	if err != nil {
		return liveGamesSnapshot{}, err
	}

	candidates = s.resolveMissingSummonerIDs(ctx, candidates)
	notice := ""

	apexByIdentity := make(map[string]LiveApexCandidate, len(candidates)*2)
	probeSource := make([]LiveApexCandidate, 0, len(candidates))
	for _, c := range candidates {
		puuid := strings.TrimSpace(c.PUUID)
		summonerID := strings.TrimSpace(c.SummonerID)
		if puuid == "" && summonerID == "" {
			continue
		}
		if puuid != "" {
			apexByIdentity["puuid:"+puuid] = c
		}
		if summonerID != "" {
			apexByIdentity["sid:"+summonerID] = c
		}
		probeSource = append(probeSource, c)
	}

	if len(probeSource) == 0 {
		fallback, fallbackErr := s.buildCandidatesFromLeagueEntries(candidates)
		if fallbackErr != nil {
			log.Printf("live games: failed to build fallback candidates from league entries: %v", fallbackErr)
			if isRateLimitError(fallbackErr) {
				s.mu.Lock()
				s.leagueFallbackCooldownTil = time.Now().Add(2 * time.Minute)
				s.mu.Unlock()
				if notice == "" {
					notice = "Riot API сейчас ограничивает live fallback (429). Пробуем снова через ~2 минуты."
				}
			}
		} else {
			for _, c := range fallback {
				puuid := strings.TrimSpace(c.PUUID)
				summonerID := strings.TrimSpace(c.SummonerID)
				if puuid == "" && summonerID == "" {
					continue
				}
				if puuid != "" {
					apexByIdentity["puuid:"+puuid] = c
				}
				if summonerID != "" {
					apexByIdentity["sid:"+summonerID] = c
				}
			}
			probeSource = fallback
		}
	}

	probeBatch := s.buildProbeBatch(probeSource, prevActive)
	gamesByID := map[int64]*model.LiveGameCard{}
	activeNow := map[string]struct{}{}
	now := time.Now()
	notFoundCount := 0
	rateLimitedCount := 0
	badRequestCount := 0
	forbiddenCount := 0
	unauthorizedCount := 0
	otherErrorCount := 0
	firstOtherError := ""

	for i, probe := range probeBatch {
		game, err := s.getActiveGameForCandidate(probe)
		if err != nil {
			if isRateLimitError(err) {
				notice = "Часть live-матчей временно не обновилась из-за лимита Riot API (429). Показываем последние найденные игры."
				rateLimitedCount++
				break
			}
			errMsg := strings.ToLower(err.Error())
			if strings.Contains(errMsg, "status 404") {
				notFoundCount++
			}
			if strings.Contains(errMsg, "status 400") {
				badRequestCount++
			}
			if strings.Contains(errMsg, "status 403") {
				forbiddenCount++
			}
			if strings.Contains(errMsg, "status 401") {
				unauthorizedCount++
			}
			if !strings.Contains(errMsg, "status 404") &&
				!strings.Contains(errMsg, "status 400") &&
				!strings.Contains(errMsg, "status 403") &&
				!strings.Contains(errMsg, "status 401") &&
				!strings.Contains(errMsg, "status 429") {
				otherErrorCount++
				if firstOtherError == "" {
					firstOtherError = err.Error()
				}
			}
			continue
		}
		if game == nil || game.GameQueueConfigID != riot.QueueRankedSoloDuo {
			notFoundCount++
			if i < len(probeBatch)-1 {
				time.Sleep(liveGamesRequestDelay)
			}
			continue
		}

		if _, exists := gamesByID[game.GameID]; !exists {
			card := buildLiveGameCard(game, apexByIdentity, activeNow, now)
			gamesByID[game.GameID] = &card
		}

		if i < len(probeBatch)-1 {
			time.Sleep(liveGamesRequestDelay)
		}
	}

	log.Printf(
		"live games: candidates=%d probe_source=%d probe_batch=%d games=%d apex_now=%d not_found=%d bad_request=%d unauthorized=%d forbidden=%d rate_limited=%d other=%d first_other=%q",
		len(candidates),
		len(probeSource),
		len(probeBatch),
		len(gamesByID),
		len(activeNow),
		notFoundCount,
		badRequestCount,
		unauthorizedCount,
		forbiddenCount,
		rateLimitedCount,
		otherErrorCount,
		firstOtherError,
	)

	if len(gamesByID) == 0 && badRequestCount > 0 && badRequestCount >= (len(probeBatch)/2) && notice == "" {
		notice = "Riot API возвращает много 400 на live-проверке. Проверь ключ/доступы (Spectator/Match) или тип идентификатора."
	}
	if len(gamesByID) == 0 && forbiddenCount > 0 && forbiddenCount >= (len(probeBatch)/2) && notice == "" {
		notice = "Riot API возвращает 403 на live-проверке. Скорее всего текущий ключ не имеет доступа к Spectator API."
	}
	if len(gamesByID) == 0 && unauthorizedCount > 0 && unauthorizedCount >= (len(probeBatch)/2) && notice == "" {
		notice = "Riot API возвращает 401 на live-проверке. Проверь актуальность RIOT_API_KEY."
	}
	if len(gamesByID) == 0 && otherErrorCount > 0 && otherErrorCount >= (len(probeBatch)/2) && notice == "" {
		notice = "Live-проверка падает сетевыми/неожиданными ошибками. Проверь сеть/VPN/прокси и доступ к Riot API."
	}

	games := make([]model.LiveGameCard, 0, len(gamesByID))
	for _, g := range gamesByID {
		games = append(games, *g)
	}
	sort.Slice(games, func(i, j int) bool {
		if games[i].ApexParticipants != games[j].ApexParticipants {
			return games[i].ApexParticipants > games[j].ApexParticipants
		}
		return games[i].GameStartTimeUnix > games[j].GameStartTimeUnix
	})

	playingApex := make([]model.LivePlayingApexRow, 0, len(activeNow))
	for _, game := range games {
		appendTeamRows := func(team []model.LiveGamePlayer) {
			for _, player := range team {
				if !player.IsApex {
					continue
				}
				playingApex = append(playingApex, model.LivePlayingApexRow{
					Name:              player.Name,
					TagLine:           player.TagLine,
					DisplayName:       player.DisplayName,
					Slug:              player.Slug,
					RankPosition:      player.RankPosition,
					Tier:              player.Tier,
					LP:                player.LP,
					RankIconURL:       player.RankIconURL,
					ChampionID:        player.ChampionID,
					ChampionIconURL:   player.ChampionIconURL,
					GameID:            game.GameID,
					GameStartTimeUnix: game.GameStartTimeUnix,
				})
			}
		}
		appendTeamRows(game.BlueTeam)
		appendTeamRows(game.RedTeam)
	}

	sort.Slice(playingApex, func(i, j int) bool {
		ri := playingApex[i].RankPosition
		rj := playingApex[j].RankPosition
		if ri <= 0 {
			ri = 1_000_000
		}
		if rj <= 0 {
			rj = 1_000_000
		}
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(playingApex[i].DisplayName) < strings.ToLower(playingApex[j].DisplayName)
	})

	successAt := now
	snapshot := liveGamesSnapshot{
		GeneratedAt:          now,
		LastSuccessfulSyncAt: &successAt,
		Notice:               notice,
		TotalApexPlayers:     len(candidates),
		ApexWithSummonerID:   len(probeSource),
		Games:                games,
		PlayingApex:          playingApex,
		ActiveSummonerIDs:    activeNow,
	}

	if len(games) == 0 && strings.TrimSpace(snapshot.Notice) == "" {
		snapshot.Notice = "Сейчас не найдено live-матчей ranked solo/duo (420) среди проверенных игроков ладдера."
	}

	return snapshot, nil
}

func (s *LiveGamesService) buildCandidatesFromLeagueEntries(
	dbCandidates []LiveApexCandidate,
) ([]LiveApexCandidate, error) {
	s.mu.Lock()
	cooldownTil := s.leagueFallbackCooldownTil
	s.mu.Unlock()
	if !cooldownTil.IsZero() && time.Now().Before(cooldownTil) {
		return nil, fmt.Errorf("league-exp fallback cooldown is active")
	}

	entries, err := s.riotClient.GetTopSoloQueueRU()
	if err != nil {
		return nil, err
	}

	dbByPUUID := make(map[string]LiveApexCandidate, len(dbCandidates))
	for _, c := range dbCandidates {
		if strings.TrimSpace(c.PUUID) == "" {
			continue
		}
		dbByPUUID[c.PUUID] = c
	}

	fallback := make([]LiveApexCandidate, 0, len(entries))
	for i, e := range entries {
		if strings.TrimSpace(e.SummonerID) == "" || strings.TrimSpace(e.PUUID) == "" {
			continue
		}

		c := LiveApexCandidate{
			PUUID:        e.PUUID,
			SummonerID:   e.SummonerID,
			RankPosition: i + 1,
			Tier:         formatTier(e.Tier),
			LP:           e.LeaguePoints,
		}

		if fromDB, ok := dbByPUUID[e.PUUID]; ok {
			c.PlayerID = fromDB.PlayerID
			c.Slug = fromDB.Slug
			c.Name = fromDB.Name
			c.TagLine = fromDB.TagLine
			c.ProfileIconID = fromDB.ProfileIconID
			c.SummonerLevel = fromDB.SummonerLevel
			if strings.TrimSpace(c.Tier) == "" {
				c.Tier = fromDB.Tier
			}
			if c.LP <= 0 {
				c.LP = fromDB.LP
			}
		}

		if strings.TrimSpace(c.Name) == "" {
			c.Name = "Unknown"
		}

		fallback = append(fallback, c)
	}

	return fallback, nil
}

func (s *LiveGamesService) resolveMissingSummonerIDs(
	ctx context.Context,
	candidates []LiveApexCandidate,
) []LiveApexCandidate {
	if liveGamesResolveBatch <= 0 {
		return candidates
	}
	if len(candidates) == 0 {
		return candidates
	}

	resolved := 0
	for i := range candidates {
		if resolved >= liveGamesResolveBatch {
			break
		}
		if strings.TrimSpace(candidates[i].SummonerID) != "" || strings.TrimSpace(candidates[i].PUUID) == "" {
			continue
		}

		summoner, err := s.riotClient.GetSummonerByPUUID(candidates[i].PUUID)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "status 400") {
				// Fallback: in some cases league-exp identifier behaves like encrypted summonerId.
				if byID, errByID := s.riotClient.GetSummonerByID(candidates[i].PUUID); errByID == nil && byID != nil && strings.TrimSpace(byID.ID) != "" {
					summoner = byID
					err = nil
				}
			}
		}
		if err != nil {
			if isRateLimitError(err) {
				break
			}
			continue
		}
		if summoner == nil || strings.TrimSpace(summoner.ID) == "" {
			continue
		}

		candidates[i].SummonerID = strings.TrimSpace(summoner.ID)
		resolved++

		if s.playersRepo != nil {
			if err := s.playersRepo.UpdateSummonerIDByPUUID(ctx, candidates[i].PUUID, candidates[i].SummonerID); err != nil {
				log.Printf("live games: failed to cache summoner_id for puuid=%s: %v", candidates[i].PUUID, err)
			}
		}
	}

	return candidates
}

func (s *LiveGamesService) getActiveGameForCandidate(candidate LiveApexCandidate) (*riot.ActiveGameInfoDTO, error) {
	puuid := strings.TrimSpace(candidate.PUUID)
	if puuid != "" {
		game, err := s.riotClient.GetActiveGameByPUUID(puuid)
		if err == nil || game != nil || strings.Contains(strings.ToLower(err.Error()), "status 404") {
			return game, err
		}
	}

	summonerID := strings.TrimSpace(candidate.SummonerID)
	if summonerID != "" {
		return s.riotClient.GetActiveGameBySummonerID(summonerID)
	}

	// Some keys/environments may expose an encrypted summonerId-like token in league-exp "puuid".
	// As a resilience fallback, try v4 spectator with this identifier before giving up.
	if puuid != "" {
		return s.riotClient.GetActiveGameBySummonerID(puuid)
	}

	return nil, nil
}

func (s *LiveGamesService) buildProbeBatch(
	withSummoner []LiveApexCandidate,
	prevActive map[string]struct{},
) []LiveApexCandidate {
	if len(withSummoner) == 0 {
		return []LiveApexCandidate{}
	}

	bySummoner := make(map[string]LiveApexCandidate, len(withSummoner))
	for _, c := range withSummoner {
		key := probeCandidateKey(c)
		if key == "" {
			continue
		}
		bySummoner[key] = c
	}

	result := make([]LiveApexCandidate, 0, liveGamesProbeBatchSize)
	seen := make(map[string]struct{}, liveGamesProbeBatchSize)

	stickyAdded := 0
	for summonerID := range prevActive {
		if stickyAdded >= liveGamesStickyProbes {
			break
		}
		c, ok := bySummoner[summonerID]
		if !ok {
			continue
		}
		seen[summonerID] = struct{}{}
		result = append(result, c)
		stickyAdded++
	}

	remaining := liveGamesProbeBatchSize - len(result)
	if remaining <= 0 {
		return result
	}

	start := 0
	s.mu.Lock()
	if len(withSummoner) > 0 {
		start = s.probeCursor % len(withSummoner)
		s.probeCursor = (s.probeCursor + remaining) % len(withSummoner)
	}
	s.mu.Unlock()

	for i := 0; i < len(withSummoner) && len(result) < liveGamesProbeBatchSize; i++ {
		idx := (start + i) % len(withSummoner)
		item := withSummoner[idx]
		key := probeCandidateKey(item)
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}

	return result
}

func probeCandidateKey(candidate LiveApexCandidate) string {
	if strings.TrimSpace(candidate.PUUID) != "" {
		return "puuid:" + strings.TrimSpace(candidate.PUUID)
	}
	if strings.TrimSpace(candidate.SummonerID) != "" {
		return "sid:" + strings.TrimSpace(candidate.SummonerID)
	}
	return ""
}

func buildLiveGameCard(
	game *riot.ActiveGameInfoDTO,
	apexBySummoner map[string]LiveApexCandidate,
	activeNow map[string]struct{},
	now time.Time,
) model.LiveGameCard {
	card := model.LiveGameCard{
		GameID:            game.GameID,
		QueueLabel:        "Ранговая одиночная/парная",
		GameStartTimeUnix: game.GameStartTime,
		DurationSeconds:   deriveGameDurationSeconds(game, now),
		BlueTeam:          make([]model.LiveGamePlayer, 0, 5),
		RedTeam:           make([]model.LiveGamePlayer, 0, 5),
	}

	for _, p := range game.Participants {
		player := model.LiveGamePlayer{
			TeamID:          p.TeamID,
			ChampionID:      p.ChampionID,
			ChampionIconURL: riot.BuildChampionIconURLByID(p.ChampionID),
		}

		apex, isApex := apexBySummoner["puuid:"+strings.TrimSpace(p.PUUID)]
		if !isApex {
			apex, isApex = apexBySummoner["sid:"+strings.TrimSpace(p.SummonerID)]
		}
		if isApex {
			player.IsApex = true
			player.Name = apex.Name
			player.TagLine = apex.TagLine
			player.DisplayName = formatDisplayName(apex.Name, apex.TagLine)
			player.Slug = apex.Slug
			player.RankPosition = apex.RankPosition
			player.Tier = apex.Tier
			player.LP = apex.LP
			player.RankIconURL = riot.BuildRankIconURL(apex.Tier)
			activeKey := strings.TrimSpace(apex.PUUID)
			if activeKey == "" {
				activeKey = strings.TrimSpace(apex.SummonerID)
			}
			if activeKey != "" {
				activeNow[activeKey] = struct{}{}
			}
			card.ApexParticipants++
		} else {
			name, tag := resolveRiotIdentity(p)
			player.Name = name
			player.TagLine = tag
			player.DisplayName = formatDisplayName(name, tag)
			player.OPGGURL = buildOPGGURL(name, tag)
		}

		if p.TeamID == 200 {
			card.RedTeam = append(card.RedTeam, player)
		} else {
			card.BlueTeam = append(card.BlueTeam, player)
		}
	}

	sortLiveTeam(card.BlueTeam)
	sortLiveTeam(card.RedTeam)

	return card
}

func sortLiveTeam(team []model.LiveGamePlayer) {
	sort.Slice(team, func(i, j int) bool {
		if team[i].IsApex != team[j].IsApex {
			return team[i].IsApex
		}
		ri := team[i].RankPosition
		rj := team[j].RankPosition
		if ri <= 0 {
			ri = 1_000_000
		}
		if rj <= 0 {
			rj = 1_000_000
		}
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(team[i].DisplayName) < strings.ToLower(team[j].DisplayName)
	})
}

func deriveGameDurationSeconds(game *riot.ActiveGameInfoDTO, now time.Time) int {
	if game.GameStartTime > 0 {
		start := time.UnixMilli(game.GameStartTime)
		seconds := int(now.Sub(start).Seconds())
		if seconds > 0 {
			return seconds
		}
	}
	if game.GameLengthSeconds > 0 {
		return game.GameLengthSeconds
	}
	return 0
}

func resolveRiotIdentity(p riot.SpectatorParticipantDTO) (string, string) {
	name := strings.TrimSpace(p.RiotIDGameName)
	tag := strings.TrimSpace(p.RiotIDTagLine)
	if tag == "" {
		tag = strings.TrimSpace(p.RiotIDTagline)
	}

	if name != "" {
		return name, tag
	}

	if riotID := strings.TrimSpace(p.RiotID); riotID != "" {
		parts := strings.SplitN(riotID, "#", 2)
		if len(parts) == 2 {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
		return riotID, ""
	}

	return strings.TrimSpace(p.SummonerName), ""
}

func formatDisplayName(name, tag string) string {
	name = strings.TrimSpace(name)
	tag = strings.TrimSpace(tag)
	if name == "" {
		return "Unknown"
	}
	if tag == "" {
		return name
	}
	return fmt.Sprintf("%s#%s", name, tag)
}

func buildOPGGURL(name, tag string) string {
	name = strings.TrimSpace(name)
	tag = strings.TrimSpace(tag)
	if name == "" {
		return ""
	}
	if tag == "" {
		return fmt.Sprintf("https://www.op.gg/summoners/ru/%s", url.PathEscape(name))
	}
	return fmt.Sprintf("https://www.op.gg/summoners/ru/%s-%s", url.PathEscape(name), url.PathEscape(tag))
}
