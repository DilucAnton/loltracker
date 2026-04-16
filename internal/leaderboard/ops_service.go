package leaderboard

import (
	"context"
	"time"

	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

type OpsService struct {
	repo            *Repository
	syncRunsRepo    *SyncRunRepository
	playerSyncState *PlayerSyncStateRepository
	riotClient      *riot.Client
}

func NewOpsService(
	repo *Repository,
	syncRunsRepo *SyncRunRepository,
	playerSyncState *PlayerSyncStateRepository,
	riotClient *riot.Client,
) *OpsService {
	return &OpsService{
		repo:            repo,
		syncRunsRepo:    syncRunsRepo,
		playerSyncState: playerSyncState,
		riotClient:      riotClient,
	}
}

func (s *OpsService) GetAdminOpsPage() (model.AdminOpsPageData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	now := time.Now()
	_, dayStartUTC, dayEndUTC := moscowDayRange(now)

	snapshot, err := s.repo.GetHomeDailySnapshot(ctx, dayStartUTC, dayEndUTC)
	if err != nil {
		return model.AdminOpsPageData{}, err
	}

	overview, err := s.playerSyncState.GetSeasonBackfillOverview(ctx)
	if err != nil {
		return model.AdminOpsPageData{}, err
	}

	progressRows, err := s.playerSyncState.GetRecentBackfillProgress(ctx, 40)
	if err != nil {
		return model.AdminOpsPageData{}, err
	}

	runs, err := s.syncRunsRepo.GetRecent(ctx, 30)
	if err != nil {
		return model.AdminOpsPageData{}, err
	}

	uiRuns := make([]model.AdminSyncRun, 0, len(runs))
	for _, run := range runs {
		var errMsg string
		if run.ErrorMessage.Valid {
			errMsg = run.ErrorMessage.String
		}
		var finishedAt *time.Time
		if run.FinishedAt.Valid {
			finished := run.FinishedAt.Time
			finishedAt = &finished
		}
		uiRuns = append(uiRuns, model.AdminSyncRun{
			JobName:      run.JobName,
			Status:       run.Status,
			ErrorMessage: errMsg,
			StartedAt:    run.StartedAt,
			FinishedAt:   finishedAt,
		})
	}

	metrics := make([]model.RiotAPIMetric, 0, 16)
	if s.riotClient != nil {
		for _, m := range s.riotClient.GetAPIMetricsSnapshot() {
			metrics = append(metrics, model.RiotAPIMetric{
				Key:         m.Key,
				Calls:       m.Calls,
				Success:     m.Success,
				Failed:      m.Failed,
				RateLimited: m.RateLimited,
				LastStatus:  m.LastStatus,
				LastError:   m.LastError,
				LastAt:      m.LastAt,
			})
		}
	}

	return model.AdminOpsPageData{
		PageKind:           "admin",
		Title:              "RU Checker · Admin Ops",
		GeneratedAt:        now,
		Overview:           overview,
		RecentBackfill:     progressRows,
		RecentSyncRuns:     uiRuns,
		RiotAPIMetrics:     metrics,
		APICallGuide:       buildAPICallGuide(),
		TotalApexPlayers:   snapshot.TotalApexPlayers,
		MatchesToday:       snapshot.MatchesToday,
		ActivePlayersToday: snapshot.ActivePlayersToday,
	}, nil
}

func buildAPICallGuide() []model.APICallGuide {
	return []model.APICallGuide{
		{
			Call:     "league-exp.entries",
			Purpose:  "Загрузка текущего RU Apex ladder (CH/GM/Master).",
			WhenUsed: "Background snapshot sync каждые 2 минуты.",
			CostNote: "Самый тяжелый по объёму: идет постранично по Master.",
		},
		{
			Call:     "account-v1.by-puuid",
			Purpose:  "Получение Riot ID (gameName#tagLine) по PUUID.",
			WhenUsed: "Background enrichment неполных игроков.",
			CostNote: "Дешевле ladder-запросов, но частый при большой очереди.",
		},
		{
			Call:     "summoner-v4.by-puuid",
			Purpose:  "Получение profileIconID по PUUID.",
			WhenUsed: "Background enrichment неполных игроков.",
			CostNote: "Обычно парный вызов к account-v1.",
		},
		{
			Call:     "match-v5.ids-by-puuid",
			Purpose:  "Получение списка матчей игрока (ids) с offset/count.",
			WhenUsed: "Page-triggered sync профиля и season backfill worker.",
			CostNote: "Ключевая точка для deep history. На игрока — 1 запрос ids на порцию.",
		},
		{
			Call:     "match-v5.match-by-id",
			Purpose:  "Детали каждого матча: queue/champion/win/KDA/timestamp.",
			WhenUsed: "После ids-by-puuid для каждого нового matchID.",
			CostNote: "Самый лимито-чувствительный: до N запросов на одну порцию.",
		},
		{
			Call:     "account-v1.by-riot-id",
			Purpose:  "Ручной lookup по Riot ID.",
			WhenUsed: "Только вспомогательные/тестовые сценарии.",
			CostNote: "В текущем фоне почти не используется.",
		},
	}
}
