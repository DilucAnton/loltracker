package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"lol-leaderboard/internal/leaderboard"
	"lol-leaderboard/internal/model"
	"lol-leaderboard/internal/riot"
)

func executeTemplateBuffered(
	w http.ResponseWriter,
	tmpl *template.Template,
	data any,
) error {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "base", data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err := buf.WriteTo(w)
	return err
}

type Handler struct {
	templates              map[string]*template.Template
	leaderboardService     *leaderboard.DBService
	opsService             *leaderboard.OpsService
	playerMatchSyncService *leaderboard.PlayerMatchSyncService
}

func NewHandler(
	templates map[string]*template.Template,
	leaderboardService *leaderboard.DBService,
	opsService *leaderboard.OpsService,
	playerMatchSyncService *leaderboard.PlayerMatchSyncService,
) *Handler {
	return &Handler{
		templates:              templates,
		leaderboardService:     leaderboardService,
		opsService:             opsService,
		playerMatchSyncService: playerMatchSyncService,
	}
}

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	data, err := h.leaderboardService.GetHomePage()
	if err != nil {
		http.Error(w, "failed to load home page", http.StatusInternalServerError)
		return
	}

	tmpl, ok := h.templates["home"]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	err = executeTemplateBuffered(w, tmpl, data)
	if err != nil {
		http.Error(w, "failed to render template", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) Leaderboard(w http.ResponseWriter, r *http.Request) {
	page := 1
	pageParam := r.URL.Query().Get("page")
	if pageParam != "" {
		parsedPage, err := strconv.Atoi(pageParam)
		if err == nil && parsedPage > 0 {
			page = parsedPage
		}
	}

	filters := model.LeaderboardFilters{
		Query:             strings.TrimSpace(r.URL.Query().Get("q")),
		Tier:              "",
		MinLP:             0,
		OnlyWithChampions: false,
	}

	data, err := h.leaderboardService.GetLeaderboardPage(page, filters)
	if err != nil {
		http.Error(w, "failed to load leaderboard", http.StatusInternalServerError)
		return
	}

	tmpl, ok := h.templates["leaderboard"]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	err = executeTemplateBuffered(w, tmpl, data)
	if err != nil {
		http.Error(w, "failed to render template", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) SearchPlayers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))

	players, err := h.leaderboardService.SearchPlayers(query, 8)
	if err != nil {
		http.Error(w, "failed to search players", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(players)
}

func (h *Handler) TodayPlayers(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/today" {
		http.NotFound(w, r)
		return
	}

	sortBy := strings.TrimSpace(r.URL.Query().Get("sort"))
	sortDir := strings.TrimSpace(r.URL.Query().Get("dir"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	data, err := h.leaderboardService.GetTodayPlayersPage(sortBy, sortDir, query)
	if err != nil {
		http.Error(w, "failed to load today players page", http.StatusInternalServerError)
		return
	}

	tmpl, ok := h.templates["today"]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	err = executeTemplateBuffered(w, tmpl, data)
	if err != nil {
		http.Error(w, "failed to render template", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) LiveGames(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/live-games" {
		http.NotFound(w, r)
		return
	}

	data := h.buildLiveGamesMockPageData()

	tmpl, ok := h.templates["live_games"]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	err := executeTemplateBuffered(w, tmpl, data)
	if err != nil {
		http.Error(w, "failed to render template", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) buildLiveGamesMockPageData() model.LiveGamesPageData {
	now := time.Now()
	players := h.loadLiveMockPlayers(24)
	games, rows := buildLiveMockGames(players, now)

	return model.LiveGamesPageData{
		PageKind:           "live",
		Title:              "RU Checker - Игры сейчас",
		GeneratedAt:        now,
		AutoRefreshSeconds: 45,
		ProbeBatchSize:     0,
		TotalApexPlayers:   len(players),
		ApexWithSummonerID: len(rows),
		ApexPlayingNow:     len(rows),
		GamesCount:         len(games),
		Notice:             "Демонстрационный режим: карточки и таблица ниже показывают будущий интерфейс live-матчей.",
		Games:              games,
		PlayingApex:        rows,
	}
}

func (h *Handler) loadLiveMockPlayers(limit int) []model.Player {
	result := make([]model.Player, 0, limit)
	if h.leaderboardService != nil {
		filters := model.LeaderboardFilters{}
		page, err := h.leaderboardService.GetLeaderboardPage(1, filters)
		if err == nil {
			for _, p := range page.Players {
				if strings.TrimSpace(p.Name) == "" {
					continue
				}
				result = append(result, p)
				if len(result) >= limit {
					break
				}
			}
		}
	}

	fallback := fallbackLiveMockPlayers()
	for i := 0; len(result) < limit; i++ {
		result = append(result, fallback[i%len(fallback)])
	}
	return result
}

func buildLiveMockGames(players []model.Player, now time.Time) ([]model.LiveGameCard, []model.LivePlayingApexRow) {
	if len(players) == 0 {
		players = fallbackLiveMockPlayers()
	}

	pool := make([]model.Player, 0, 20)
	for i := 0; len(pool) < 20; i++ {
		pool = append(pool, players[i%len(players)])
	}

	playerIdx := 0
	game1, rows1 := buildSingleLiveMockGame(901241, 9, pool, &playerIdx, 0)
	game2, rows2 := buildSingleLiveMockGame(901242, 17, pool, &playerIdx, 1)

	rows := append(rows1, rows2...)
	sort.Slice(rows, func(i, j int) bool {
		ri := rows[i].RankPosition
		rj := rows[j].RankPosition
		if ri <= 0 && rj > 0 {
			return false
		}
		if ri > 0 && rj <= 0 {
			return true
		}
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(rows[i].DisplayName) < strings.ToLower(rows[j].DisplayName)
	})

	return []model.LiveGameCard{game1, game2}, rows
}

func buildSingleLiveMockGame(
	gameID int64,
	startedAgoMinutes int,
	pool []model.Player,
	playerIdx *int,
	seed int,
) (model.LiveGameCard, []model.LivePlayingApexRow) {
	outsiderNames := [][2]string{
		{"stream_mode", "hidden"},
		{"guest_player", "ru"},
		{"observer_only", "spec"},
		{"nickname_hidden", "anon"},
	}

	card := model.LiveGameCard{
		GameID:            gameID,
		QueueLabel:        "Ранговая одиночная/парная (демо)",
		GameStartTimeUnix: time.Now().Add(-time.Duration(startedAgoMinutes) * time.Minute).UnixMilli(),
		DurationSeconds:   startedAgoMinutes * 60,
	}
	rows := make([]model.LivePlayingApexRow, 0, 8)
	championIDs := []int{266, 84, 51, 53, 875, 99, 777, 22, 40, 157, 238, 119, 81, 145}
	profileIconIDs := []int{29, 53, 87, 112, 145, 162, 188, 212, 244, 266, 305, 355}

	for slot := 0; slot < 10; slot++ {
		teamID := 100
		if slot >= 5 {
			teamID = 200
		}
		isOutsider := slot == 4 || slot == 9
		player := model.LiveGamePlayer{
			TeamID: teamID,
		}
		player.ChampionID = championIDs[(seed*10+slot)%len(championIDs)]
		player.ChampionIconURL = riot.BuildChampionIconURLByID(player.ChampionID)

		if isOutsider {
			outsider := outsiderNames[(seed+slot)%len(outsiderNames)]
			player.Name = outsider[0]
			player.TagLine = outsider[1]
			player.DisplayName = formatMockDisplayName(player.Name, player.TagLine)
			player.IsApex = false
			player.OPGGURL = "https://www.op.gg/summoners/ru/" + url.QueryEscape(player.Name+"-"+player.TagLine)
			player.Tier = ""
			player.ProfileIconURL = riot.BuildProfileIconURL(profileIconIDs[(seed+slot)%len(profileIconIDs)])
		} else {
			src := pool[*playerIdx%len(pool)]
			*playerIdx++
			tier := strings.TrimSpace(src.Tier)
			if tier == "" {
				tier = "MASTER"
			}
			rankPos := src.RankPosition
			if rankPos <= 0 {
				rankPos = 200 + *playerIdx
			}

			player.Name = src.Name
			player.TagLine = src.TagLine
			player.DisplayName = formatMockDisplayName(src.Name, src.TagLine)
			player.Slug = src.Slug
			player.IsApex = true
			player.RankPosition = rankPos
			player.Tier = tier
			player.LP = src.LP
			player.RankIconURL = src.RankIconURL
			player.ProfileIconURL = src.ProfileIconURL
			if strings.TrimSpace(player.ProfileIconURL) == "" {
				player.ProfileIconURL = riot.BuildProfileIconURL(profileIconIDs[(seed+slot)%len(profileIconIDs)])
			}

			rows = append(rows, model.LivePlayingApexRow{
				Name:            src.Name,
				TagLine:         src.TagLine,
				DisplayName:     player.DisplayName,
				Slug:            src.Slug,
				ProfileIconURL:  player.ProfileIconURL,
				RankPosition:    rankPos,
				Tier:            tier,
				LP:              src.LP,
				RankIconURL:     src.RankIconURL,
				ChampionID:      player.ChampionID,
				ChampionIconURL: player.ChampionIconURL,
				GameID:          gameID,
			})
			card.ApexParticipants++
		}

		if teamID == 100 {
			card.BlueTeam = append(card.BlueTeam, player)
		} else {
			card.RedTeam = append(card.RedTeam, player)
		}
	}

	return card, rows
}

func fallbackLiveMockPlayers() []model.Player {
	base := []struct {
		name string
		tag  string
		tier string
		lp   int
		pos  int
	}{
		{"Lanjesiii", "NFR", "CHALLENGER", 1220, 7},
		{"MidlaneFox", "RU1", "CHALLENGER", 1198, 12},
		{"WaveClear", "RU1", "GRANDMASTER", 1014, 26},
		{"JungleTempo", "RU2", "GRANDMASTER", 988, 39},
		{"TopFreeze", "RU1", "MASTER", 781, 74},
		{"BotLaneGap", "RU3", "MASTER", 748, 96},
		{"VisionKing", "RU1", "MASTER", 702, 121},
		{"KiteMachine", "RU5", "MASTER", 683, 138},
		{"LanePressure", "RU2", "MASTER", 655, 156},
		{"ObjectiveCall", "RU4", "MASTER", 631, 179},
	}
	result := make([]model.Player, 0, len(base))
	for _, item := range base {
		result = append(result, model.Player{
			Name:         item.name,
			TagLine:      item.tag,
			Tier:         item.tier,
			LP:           item.lp,
			RankPosition: item.pos,
			Slug:         strings.ToLower(strings.ReplaceAll(item.name, " ", "-")),
			ProfileIconURL: riot.BuildProfileIconURL(
				23 + item.pos%180,
			),
		})
	}
	return result
}

func formatMockDisplayName(name, tagLine string) string {
	trimmedName := strings.TrimSpace(name)
	trimmedTag := strings.TrimSpace(tagLine)
	if trimmedName == "" {
		return "unknown"
	}
	if trimmedTag == "" {
		return trimmedName
	}
	return fmt.Sprintf("%s#%s", trimmedName, trimmedTag)
}

func (h *Handler) PlayerPage(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/player/")
	slug = strings.TrimSpace(slug)
	if slug == "" {
		http.NotFound(w, r)
		return
	}

	period := strings.TrimSpace(r.URL.Query().Get("period"))
	if period == "" {
		period = leaderboard.ChampionStatsPeriod30d
	}

	if h.playerMatchSyncService != nil {
		go func(playerSlug string) {
			if err := h.playerMatchSyncService.RefreshPlayerRankedSoloDataBySlug(playerSlug); err != nil {
				// лог будет виден в консоли сервера
				println("player match sync failed for slug:", playerSlug, "err:", err.Error())
			}
		}(slug)
	}

	data, err := h.leaderboardService.GetPlayerPage(slug, period)
	if err != nil {
		http.Error(w, "failed to load player page", http.StatusInternalServerError)
		return
	}

	if !data.Found {
		http.NotFound(w, r)
		return
	}

	tmpl, ok := h.templates["player"]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	err = executeTemplateBuffered(w, tmpl, data)
	if err != nil {
		http.Error(w, "failed to render template", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) AdminOps(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/admin/ops" {
		http.NotFound(w, r)
		return
	}

	if h.opsService == nil {
		http.Error(w, "ops service not configured", http.StatusInternalServerError)
		return
	}

	data, err := h.opsService.GetAdminOpsPage()
	if err != nil {
		http.Error(w, "failed to load admin ops page", http.StatusInternalServerError)
		return
	}

	tmpl, ok := h.templates["admin_ops"]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	err = executeTemplateBuffered(w, tmpl, data)
	if err != nil {
		http.Error(w, "failed to render template", http.StatusInternalServerError)
	}
}
