package web

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"lol-leaderboard/internal/leaderboard"
	"lol-leaderboard/internal/model"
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
