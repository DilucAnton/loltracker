package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"lol-leaderboard/internal/config"
	"lol-leaderboard/internal/db"
	"lol-leaderboard/internal/leaderboard"
	"lol-leaderboard/internal/riot"
	"lol-leaderboard/internal/web"
)

func main() {
	cfg := config.Load()

	if cfg.RiotAPIKey == "" {
		log.Println("warning: RIOT_API_KEY is empty")
	} else {
		log.Println("RIOT_API_KEY loaded successfully")
	}
	if cfg.SafeMode {
		log.Println("LOL_SAFE_MODE is enabled: background jobs are disabled")
	}

	postgresDB, err := db.OpenPostgres(cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer postgresDB.Close()

	log.Println("database connected successfully")

	err = db.RunMigrations(postgresDB, "migrations/001_init.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/002_leaderboard_rework.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/003_player_slug.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/004_player_champion_stats.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/005_player_matches.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/006_player_sync_state.sql")
	if err != nil {
		log.Fatal(err)
	}
	err = db.RunMigrations(postgresDB, "migrations/007_player_champion_stats_period.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/008_fix_player_champion_stats_unique.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/009_player_sync_state_season_backfill.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/010_players_summoner_level.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/011_players_summoner_id.sql")
	if err != nil {
		log.Fatal(err)
	}

	err = db.RunMigrations(postgresDB, "migrations/012_players_enrichment_quarantine.sql")
	if err != nil {
		log.Fatal(err)
	}
	log.Println("migrations applied successfully")

	templates, err := web.NewTemplates()
	if err != nil {
		log.Fatal(err)
	}

	repo := leaderboard.NewRepository(postgresDB)
	playersRepo := leaderboard.NewPlayersRepository(postgresDB)
	syncRunsRepo := leaderboard.NewSyncRunRepository(postgresDB)
	championStatsRepo := leaderboard.NewChampionStatsRepository(postgresDB)
	playerMatchesRepo := leaderboard.NewPlayerMatchesRepository(postgresDB)
	playerSyncStateRepo := leaderboard.NewPlayerSyncStateRepository(postgresDB)

	riotClient := riot.NewClient(cfg.RiotAPIKey)
	riotService := leaderboard.NewRiotService(riotClient, playersRepo, 2000)
	playerMatchSyncService := leaderboard.NewPlayerMatchSyncService(
		playersRepo,
		playerMatchesRepo,
		playerSyncStateRepo,
		championStatsRepo,
		riotClient,
	)
	seasonBackfillService := leaderboard.NewSeasonBackfillService(
		playersRepo,
		playerMatchesRepo,
		playerSyncStateRepo,
		championStatsRepo,
		riotClient,
	)
	liveGamesService := leaderboard.NewLiveGamesService(repo, playersRepo, riotClient)
	dbService := leaderboard.NewDBService(repo, championStatsRepo, playerSyncStateRepo, liveGamesService, 100)
	opsService := leaderboard.NewOpsService(repo, syncRunsRepo, playerSyncStateRepo, riotClient)

	playerPageSyncService := playerMatchSyncService
	if cfg.DisablePlayerPageMatchSync {
		playerPageSyncService = nil
		log.Println("player page match sync: disabled")
	}

	handler := web.NewHandler(templates, dbService, opsService, playerPageSyncService)
	riotHandler := web.NewRiotHandler(riotClient)
	adminHandler := web.NewAdminHandler(riotService, repo, playersRepo, syncRunsRepo)

	if !cfg.DisableSnapshotSync {
		go func() {
			ticker := time.NewTicker(2 * time.Minute)
			defer ticker.Stop()

			var lastHistoryWrite time.Time

			runSnapshotSync := func() {
				ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
				defer cancel()

				log.Println("background snapshot sync: started")

				runID, err := syncRunsRepo.Start(ctx, "background_leaderboard_sync")
				if err != nil {
					log.Printf("background snapshot sync: failed to start sync run: %v", err)
					return
				}

				players, snapshotAt, err := riotService.GetTopPlayers()
				if err != nil {
					_ = syncRunsRepo.MarkFailed(ctx, runID, err.Error())
					log.Printf("background snapshot sync: failed to fetch riot leaderboard: %v", err)
					return
				}

				upserts := make([]leaderboard.PlayerUpsertInput, 0, len(players))
				puuids := make([]string, 0, len(players))

				for _, p := range players {
					if p.PUUID == "" {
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

				if err := playersRepo.BulkUpsertPlayersByPUUID(ctx, upserts); err != nil {
					_ = syncRunsRepo.MarkFailed(ctx, runID, err.Error())
					log.Printf("background snapshot sync: bulk upsert failed: %v", err)
					return
				}

				playerIDsByPUUID, err := playersRepo.GetPlayerIDsByPUUIDs(ctx, puuids)
				if err != nil {
					_ = syncRunsRepo.MarkFailed(ctx, runID, err.Error())
					log.Printf("background snapshot sync: failed to load player ids: %v", err)
					return
				}

				snapshotPlayers := make([]leaderboard.SnapshotPlayer, 0, len(players))

				for _, p := range players {
					if p.PUUID == "" {
						playerID, err := playersRepo.GetOrCreateFallbackPlayer(ctx, "RANKED_SOLO_5x5", p.RankPosition)
						if err != nil {
							_ = syncRunsRepo.MarkFailed(ctx, runID, err.Error())
							log.Printf("background snapshot sync: failed to create fallback player: %v", err)
							return
						}

						snapshotPlayers = append(snapshotPlayers, leaderboard.SnapshotPlayer{
							PlayerID: playerID,
							Player:   p,
						})
						continue
					}

					playerID, ok := playerIDsByPUUID[p.PUUID]
					if !ok {
						_ = syncRunsRepo.MarkFailed(ctx, runID, "missing player id after bulk upsert")
						log.Printf("background snapshot sync: missing player id for puuid=%s", p.PUUID)
						return
					}

					snapshotPlayers = append(snapshotPlayers, leaderboard.SnapshotPlayer{
						PlayerID: playerID,
						Player:   p,
					})
				}

				if err := repo.SaveSnapshot(ctx, snapshotPlayers, snapshotAt); err != nil {
					_ = syncRunsRepo.MarkFailed(ctx, runID, err.Error())
					log.Printf("background snapshot sync: failed to save snapshot: %v", err)
					return
				}

				if lastHistoryWrite.IsZero() || time.Since(lastHistoryWrite) >= 10*time.Minute {
					if err := repo.SaveHistorySnapshot(ctx, snapshotPlayers, snapshotAt); err != nil {
						log.Printf("background snapshot sync: failed to save history snapshot: %v", err)
					} else {
						lastHistoryWrite = time.Now()
						log.Printf("background snapshot sync: history snapshot saved for %d players", len(snapshotPlayers))
					}
				}

				if err := syncRunsRepo.MarkSuccess(ctx, runID); err != nil {
					log.Printf("background snapshot sync: failed to mark success: %v", err)
				}

				log.Printf("background snapshot sync: completed successfully with %d players", len(snapshotPlayers))
			}

			runSnapshotSync()

			for range ticker.C {
				runSnapshotSync()
			}
		}()
	} else {
		log.Println("background snapshot sync: disabled")
	}

	if !cfg.DisableEnrichment {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()

			runEnrichment := func() {
				err := riotService.EnrichMissingPlayers(8)
				if err != nil {
					log.Printf("background enrichment failed: %v", err)
				}
			}

			runEnrichment()

			for range ticker.C {
				runEnrichment()
			}
		}()
	} else {
		log.Println("background enrichment: disabled")
	}

	if !cfg.DisableSeasonBackfill {
		go func() {
			ticker := time.NewTicker(25 * time.Second)
			defer ticker.Stop()

			runBackfill := func() {
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()

				if err := seasonBackfillService.RunSeasonBackfillCycle(ctx); err != nil {
					log.Printf("season backfill worker failed: %v", err)
				}
			}

			runBackfill()

			for range ticker.C {
				runBackfill()
			}
		}()
	} else {
		log.Println("season backfill worker: disabled")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handler.Home)
	mux.HandleFunc("/today", handler.TodayPlayers)
	mux.HandleFunc("/live-games", handler.LiveGames)
	mux.HandleFunc("/leaderboard", handler.Leaderboard)
	mux.HandleFunc("/api/players/search", handler.SearchPlayers)
	mux.HandleFunc("/player/", handler.PlayerPage)
	mux.HandleFunc("/admin/ops", handler.AdminOps)
	mux.HandleFunc("/test/account", riotHandler.TestAccount)
	mux.HandleFunc("/admin/sync", adminHandler.SyncLeaderboard)

	fs := http.FileServer(http.Dir("./static"))
	mux.Handle("/static/", http.StripPrefix("/static/", fs))

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: mux,
	}

	log.Printf("Starting server on http://localhost:%s\n", cfg.Port)
	err = server.ListenAndServe()
	if err != nil {
		log.Fatal(err)
	}
}
