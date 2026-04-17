package leaderboard

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"lol-leaderboard/internal/model"
)

type DBService struct {
	repo              *Repository
	pageSize          int
	championStatsRepo *ChampionStatsRepository
	playerSyncState   *PlayerSyncStateRepository
	liveGamesService  *LiveGamesService
}

func NewDBService(
	repo *Repository,
	championStatsRepo *ChampionStatsRepository,
	playerSyncState *PlayerSyncStateRepository,
	liveGamesService *LiveGamesService,
	pageSize int,
) *DBService {
	if pageSize <= 0 {
		pageSize = 100
	}

	return &DBService{
		repo:              repo,
		pageSize:          pageSize,
		championStatsRepo: championStatsRepo,
		playerSyncState:   playerSyncState,
		liveGamesService:  liveGamesService,
	}
}

func (s *DBService) GetLeaderboardPage(
	page int,
	filters model.LeaderboardFilters,
) (model.LeaderboardPageData, error) {
	if page <= 0 {
		page = 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	players, lastUpdated, totalCount, err := s.repo.GetLeaderboardPage(ctx, page, s.pageSize, filters)
	if err != nil {
		return model.LeaderboardPageData{}, err
	}

	if s.championStatsRepo != nil && len(players) > 0 {
		playerIDs := make([]int64, 0, len(players))
		for _, player := range players {
			if player.ID > 0 {
				playerIDs = append(playerIDs, player.ID)
			}
		}

		seasonTop, err := s.championStatsRepo.GetTopChampionsByPlayerIDs(
			ctx,
			playerIDs,
			ChampionStatsPeriodSeason2026,
			5,
		)
		if err != nil {
			return model.LeaderboardPageData{}, err
		}

		fallbackIDs := make([]int64, 0, len(players))
		for _, player := range players {
			if player.ID <= 0 {
				continue
			}
			if len(seasonTop[player.ID]) == 0 {
				fallbackIDs = append(fallbackIDs, player.ID)
			}
		}

		fallbackTop := map[int64][]model.ChampionIcon{}
		if len(fallbackIDs) > 0 {
			fallbackTop, err = s.championStatsRepo.GetTopChampionsByPlayerIDs(
				ctx,
				fallbackIDs,
				ChampionStatsPeriod30d,
				5,
			)
			if err != nil {
				return model.LeaderboardPageData{}, err
			}
		}

		for i := range players {
			if players[i].ID <= 0 {
				continue
			}
			if top := seasonTop[players[i].ID]; len(top) > 0 {
				players[i].MostPlayed = top
				continue
			}
			if top := fallbackTop[players[i].ID]; len(top) > 0 {
				players[i].MostPlayed = top
			}
		}
	}

	totalPages := 0
	if totalCount > 0 {
		totalPages = (totalCount + s.pageSize - 1) / s.pageSize
	}

	if totalPages > 0 && page > totalPages {
		page = totalPages
	}

	data := model.LeaderboardPageData{
		PageKind:     "leaderboard",
		Title:        "RU Leaderboard",
		Players:      players,
		LastUpdated:  lastUpdated,
		CurrentPage:  page,
		PageSize:     s.pageSize,
		TotalCount:   totalCount,
		TotalPages:   totalPages,
		VisiblePages: buildVisiblePages(page, totalPages, 7),
		Filters:      filters,
		QueryString:  buildLeaderboardQueryString(filters),
	}

	return data, nil
}

func buildLeaderboardQueryString(filters model.LeaderboardFilters) string {
	values := url.Values{}

	if query := strings.TrimSpace(filters.Query); query != "" {
		values.Set("q", query)
	}
	if tier := strings.TrimSpace(filters.Tier); tier != "" {
		values.Set("tier", strings.ToUpper(tier))
	}
	if filters.MinLP > 0 {
		values.Set("min_lp", fmt.Sprintf("%d", filters.MinLP))
	}
	if filters.OnlyWithChampions {
		values.Set("with_champs", "1")
	}

	return values.Encode()
}

func (s *DBService) SearchPlayers(query string, limit int) ([]model.PlayerSearchSuggestion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	return s.repo.SearchLeaderboardPlayers(ctx, query, limit)
}

func (s *DBService) GetHomePage() (model.HomePageData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	nowLocal, dayStartUTC, dayEndUTC := moscowDayRange(time.Now())

	snapshot, err := s.repo.GetHomeDailySnapshot(
		ctx,
		dayStartUTC,
		dayEndUTC,
	)
	if err != nil {
		return model.HomePageData{}, err
	}

	todayPreview, err := s.repo.GetTodayPlayers(ctx, dayStartUTC, dayEndUTC, 8, 0)
	if err != nil {
		return model.HomePageData{}, err
	}

	avgMatches := 0.0
	if snapshot.ActivePlayersToday > 0 {
		avgMatches = float64(snapshot.MatchesToday) / float64(snapshot.ActivePlayersToday)
	}

	return model.HomePageData{
		PageKind:              "home",
		Title:                 "RU Checker",
		DateLabel:             nowLocal.Format("02.01.2006"),
		LeaderboardLastSynced: snapshot.LeaderboardLastSynced,
		TotalApexPlayers:      snapshot.TotalApexPlayers,
		MatchesToday:          snapshot.MatchesToday,
		ActivePlayersToday:    snapshot.ActivePlayersToday,
		AvgMatchesPerActive:   avgMatches,
		ChampionDiversity:     snapshot.ChampionDiversity,
		BackfillCompleted:     snapshot.BackfillCompleted,
		BackfillRemaining:     snapshot.BackfillRemaining,
		HasMostActivePlayer:   snapshot.HasMostActivePlayer,
		MostActivePlayer:      snapshot.MostActivePlayer,
		HasTopChampion:        snapshot.HasTopChampion,
		TopChampion:           snapshot.TopChampion,
		TodayPlayersPreview:   todayPreview,
	}, nil
}

func (s *DBService) GetTodayPlayersPage(sortBy, sortDir, query string) (model.TodayPlayersPageData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	nowLocal, dayStartUTC, dayEndUTC := moscowDayRange(time.Now())

	snapshot, err := s.repo.GetHomeDailySnapshot(ctx, dayStartUTC, dayEndUTC)
	if err != nil {
		return model.TodayPlayersPageData{}, err
	}

	players, err := s.repo.GetTodayPlayers(ctx, dayStartUTC, dayEndUTC, 5000, 0)
	if err != nil {
		return model.TodayPlayersPageData{}, err
	}

	query = strings.TrimSpace(query)
	players = filterTodayPlayersByQuery(players, query)
	sortBy, sortDir = normalizeTodaySort(sortBy, sortDir)
	sortTodayPlayers(players, sortBy, sortDir)

	return model.TodayPlayersPageData{
		PageKind:              "today",
		Title:                 "RU Checker · Кто играл сегодня",
		DateLabel:             nowLocal.Format("02.01.2006"),
		LeaderboardLastSynced: snapshot.LeaderboardLastSynced,
		TotalMatchesToday:     snapshot.MatchesToday,
		TotalPlayersToday:     snapshot.ActivePlayersToday,
		SearchQuery:           query,
		SortBy:                sortBy,
		SortDir:               sortDir,
		Players:               players,
	}, nil
}

func (s *DBService) GetLiveGamesPage() (model.LiveGamesPageData, error) {
	if s.liveGamesService == nil {
		return model.LiveGamesPageData{}, fmt.Errorf("live games service is not configured")
	}
	return s.liveGamesService.GetLiveGamesPage()
}

func filterTodayPlayersByQuery(players []model.TodayPlayer, query string) []model.TodayPlayer {
	if query == "" {
		return players
	}

	q := strings.ToLower(query)
	filtered := make([]model.TodayPlayer, 0, len(players))
	for _, p := range players {
		name := strings.ToLower(strings.TrimSpace(p.Name))
		tag := strings.ToLower(strings.TrimSpace(p.TagLine))
		full := strings.ToLower(strings.TrimSpace(p.Name + "#" + p.TagLine))
		if strings.Contains(name, q) || strings.Contains(tag, q) || strings.Contains(full, q) {
			filtered = append(filtered, p)
		}
	}
	return filtered
}

func normalizeTodaySort(sortBy, sortDir string) (string, string) {
	sortBy = strings.ToLower(strings.TrimSpace(sortBy))
	switch sortBy {
	case "rank", "matches", "wr":
	default:
		sortBy = "matches"
	}

	sortDir = strings.ToLower(strings.TrimSpace(sortDir))
	if sortDir != "asc" && sortDir != "desc" {
		if sortBy == "rank" {
			sortDir = "asc"
		} else {
			sortDir = "desc"
		}
	}

	return sortBy, sortDir
}

func sortTodayPlayers(players []model.TodayPlayer, sortBy, sortDir string) {
	isAsc := sortDir == "asc"
	sort.SliceStable(players, func(i, j int) bool {
		a := players[i]
		b := players[j]

		switch sortBy {
		case "rank":
			ra := a.RankPosition
			rb := b.RankPosition
			if ra <= 0 {
				ra = 1_000_000
			}
			if rb <= 0 {
				rb = 1_000_000
			}
			if ra != rb {
				if isAsc {
					return ra < rb
				}
				return ra > rb
			}
			if a.MatchesToday != b.MatchesToday {
				return a.MatchesToday > b.MatchesToday
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		case "wr":
			if a.WinRateToday != b.WinRateToday {
				if isAsc {
					return a.WinRateToday < b.WinRateToday
				}
				return a.WinRateToday > b.WinRateToday
			}
			if a.MatchesToday != b.MatchesToday {
				return a.MatchesToday > b.MatchesToday
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		default: // matches
			if a.MatchesToday != b.MatchesToday {
				if isAsc {
					return a.MatchesToday < b.MatchesToday
				}
				return a.MatchesToday > b.MatchesToday
			}
			if a.WinRateToday != b.WinRateToday {
				return a.WinRateToday > b.WinRateToday
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	})
}

func (s *DBService) GetPlayerPage(slug string, period string) (model.PlayerPageData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if period != ChampionStatsPeriod30d && period != ChampionStatsPeriodSeason2026 {
		period = ChampionStatsPeriod30d
	}

	player, lastUpdated, found, err := s.repo.GetPlayerPageBySlug(ctx, slug)
	if err != nil {
		return model.PlayerPageData{}, err
	}

	if !found {
		return model.PlayerPageData{
			PageKind: "player",
			Title:    "Игрок",
			Found:    false,
		}, nil
	}

	history, err := s.repo.GetPlayerHistoryByPUUID(ctx, player.PUUID, 20)
	if err != nil {
		return model.PlayerPageData{}, err
	}

	playerID, err := s.repo.GetPlayerIDBySlug(ctx, slug)
	if err != nil {
		return model.PlayerPageData{}, err
	}

	top30d := []model.ChampionIcon{}
	topSeason := []model.ChampionIcon{}

	if playerID > 0 && s.championStatsRepo != nil {
		topChampions30d, err := s.championStatsRepo.GetTopChampionsByPlayerID(
			ctx,
			playerID,
			ChampionStatsPeriod30d,
			3,
		)
		if err != nil {
			return model.PlayerPageData{}, err
		}

		topChampionsSeason, err := s.championStatsRepo.GetTopChampionsByPlayerID(
			ctx,
			playerID,
			ChampionStatsPeriodSeason2026,
			3,
		)
		if err != nil {
			return model.PlayerPageData{}, err
		}

		top30d = topChampions30d
		topSeason = topChampionsSeason
	}

	periodState30d := "Статистика за последние 30 дней"
	if len(top30d) == 0 {
		periodState30d = "За последние 30 дней ranked solo матчей пока нет или они еще не синхронизировались."
	}

	periodStateSeason := "Сезонная статистика дополняется в фоне"
	if s.playerSyncState != nil && playerID > 0 {
		state, err := s.playerSyncState.GetByPlayerID(ctx, playerID)
		if err != nil {
			return model.PlayerPageData{}, err
		}

		if state != nil && state.SeasonBackfillDoneAt != nil {
			periodStateSeason = fmt.Sprintf(
				"Сезон 2026: backfill завершен, загружено %d ranked solo матчей",
				state.SeasonBackfillCount,
			)
		} else if state != nil && state.SeasonBackfillCount > 0 {
			periodStateSeason = fmt.Sprintf(
				"Сезон 2026: backfill в процессе, загружено %d ranked solo матчей",
				state.SeasonBackfillCount,
			)
		}
	}

	if period == ChampionStatsPeriod30d {
		player.MostPlayed = top30d
	} else {
		player.MostPlayed = topSeason
	}

	backfillState := periodState30d
	if period == ChampionStatsPeriodSeason2026 {
		backfillState = periodStateSeason
	}

	return model.PlayerPageData{
		PageKind:            "player",
		Title:               "Игрок",
		Player:              player,
		LastUpdated:         lastUpdated,
		Found:               true,
		History:             history,
		SelectedPeriod:      period,
		SeasonBackfillState: backfillState,
		TopChampions30d:     top30d,
		TopChampionsSeason:  topSeason,
		PeriodState30d:      periodState30d,
		PeriodStateSeason:   periodStateSeason,
	}, nil
}

func buildVisiblePages(currentPage, totalPages, maxVisible int) []int {
	if totalPages <= 0 {
		return []int{}
	}
	if maxVisible <= 0 {
		maxVisible = 7
	}
	if totalPages <= maxVisible {
		pages := make([]int, 0, totalPages)
		for i := 1; i <= totalPages; i++ {
			pages = append(pages, i)
		}
		return pages
	}

	half := maxVisible / 2
	start := currentPage - half
	end := currentPage + half

	if start < 1 {
		start = 1
		end = maxVisible
	}

	if end > totalPages {
		end = totalPages
		start = totalPages - maxVisible + 1
	}

	pages := make([]int, 0, maxVisible)
	for i := start; i <= end; i++ {
		pages = append(pages, i)
	}

	return pages
}

func moscowDayRange(now time.Time) (time.Time, time.Time, time.Time) {
	location, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		location = time.UTC
	}

	nowLocal := now.In(location)
	dayStartLocal := time.Date(
		nowLocal.Year(),
		nowLocal.Month(),
		nowLocal.Day(),
		0, 0, 0, 0,
		location,
	)
	dayEndLocal := dayStartLocal.Add(24 * time.Hour)

	return nowLocal, dayStartLocal.UTC(), dayEndLocal.UTC()
}
