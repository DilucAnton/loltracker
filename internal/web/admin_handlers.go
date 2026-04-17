package web

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"lol-leaderboard/internal/leaderboard"
)

type AdminHandler struct {
	riotService  *leaderboard.RiotService
	repo         *leaderboard.Repository
	playersRepo  *leaderboard.PlayersRepository
	syncRunsRepo *leaderboard.SyncRunRepository
}

func NewAdminHandler(
	riotService *leaderboard.RiotService,
	repo *leaderboard.Repository,
	playersRepo *leaderboard.PlayersRepository,
	syncRunsRepo *leaderboard.SyncRunRepository,
) *AdminHandler {
	return &AdminHandler{
		riotService:  riotService,
		repo:         repo,
		playersRepo:  playersRepo,
		syncRunsRepo: syncRunsRepo,
	}
}

func (h *AdminHandler) SyncLeaderboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()

	runID, err := h.syncRunsRepo.Start(ctx, "leaderboard_sync")
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to start sync run: %v", err), http.StatusInternalServerError)
		return
	}

	players, snapshotAt, err := h.riotService.GetTopPlayers()
	if err != nil {
		_ = h.syncRunsRepo.MarkFailed(ctx, runID, err.Error())
		http.Error(w, fmt.Sprintf("failed to fetch riot leaderboard: %v", err), http.StatusInternalServerError)
		return
	}

	log.Printf("sync progress: fetched %d players from riot", len(players))

	upserts := make([]leaderboard.PlayerUpsertInput, 0, len(players))
	puuids := make([]string, 0, len(players))

	for _, p := range players {
		if strings.TrimSpace(p.PUUID) == "" {
			continue
		}

		upserts = append(upserts, leaderboard.PlayerUpsertInput{
			PUUID:         p.PUUID,
			SummonerID:    p.SummonerID,
			GameName:      p.Name,
			TagLine:       p.TagLine,
			Region:        "RU",
			ProfileIconID: p.ProfileIconID,
			SummonerLevel: 0,
		})
		puuids = append(puuids, p.PUUID)
	}

	log.Printf("sync progress: bulk upserting %d players", len(upserts))

	err = h.playersRepo.BulkUpsertPlayersByPUUID(ctx, upserts)
	if err != nil {
		_ = h.syncRunsRepo.MarkFailed(ctx, runID, err.Error())
		http.Error(w, fmt.Sprintf("failed to bulk upsert players: %v", err), http.StatusInternalServerError)
		return
	}

	log.Printf("sync progress: loading player ids for %d puuids", len(puuids))

	playerIDsByPUUID, err := h.playersRepo.GetPlayerIDsByPUUIDs(ctx, puuids)
	if err != nil {
		_ = h.syncRunsRepo.MarkFailed(ctx, runID, err.Error())
		http.Error(w, fmt.Sprintf("failed to load player ids: %v", err), http.StatusInternalServerError)
		return
	}

	snapshotPlayers := make([]leaderboard.SnapshotPlayer, 0, len(players))

	for _, p := range players {
		var playerID int64

		if strings.TrimSpace(p.PUUID) != "" {
			var ok bool
			playerID, ok = playerIDsByPUUID[p.PUUID]
			if !ok {
				_ = h.syncRunsRepo.MarkFailed(ctx, runID, "missing player id after bulk upsert")
				http.Error(w, "failed to resolve player id after bulk upsert", http.StatusInternalServerError)
				return
			}
		} else {
			playerID, err = h.playersRepo.GetOrCreateFallbackPlayer(ctx, "RANKED_SOLO_5x5", p.RankPosition)
			if err != nil {
				_ = h.syncRunsRepo.MarkFailed(ctx, runID, err.Error())
				http.Error(w, fmt.Sprintf("failed to create fallback player: %v", err), http.StatusInternalServerError)
				return
			}
		}

		snapshotPlayers = append(snapshotPlayers, leaderboard.SnapshotPlayer{
			PlayerID: playerID,
			Player:   p,
		})
	}

	log.Printf("sync progress: saving snapshot for %d players", len(snapshotPlayers))

	err = h.repo.SaveSnapshot(ctx, snapshotPlayers, snapshotAt)
	if err != nil {
		_ = h.syncRunsRepo.MarkFailed(ctx, runID, err.Error())
		http.Error(w, fmt.Sprintf("failed to save snapshot: %v", err), http.StatusInternalServerError)
		return
	}

	err = h.syncRunsRepo.MarkSuccess(ctx, runID)
	if err != nil {
		log.Printf("failed to mark sync run success: %v", err)
	}

	http.Redirect(w, r, "/leaderboard", http.StatusSeeOther)
}
