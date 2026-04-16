package config

import (
	"log"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                       string
	RiotAPIKey                 string
	DatabaseURL                string
	SafeMode                   bool
	DisableSnapshotSync        bool
	DisableEnrichment          bool
	DisableSeasonBackfill      bool
	DisablePlayerPageMatchSync bool
}

func Load() Config {
	err := godotenv.Load()
	if err != nil {
		log.Println("warning: .env file not found, using system environment variables")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "4000"
	}

	safeMode := envBool("LOL_SAFE_MODE")

	disableSnapshotSync := envBool("LOL_DISABLE_SNAPSHOT_SYNC")
	disableEnrichment := envBool("LOL_DISABLE_ENRICHMENT")
	disableSeasonBackfill := envBool("LOL_DISABLE_SEASON_BACKFILL")
	disablePlayerPageMatchSync := envBool("LOL_DISABLE_PLAYER_PAGE_MATCH_SYNC")

	if safeMode {
		disableSnapshotSync = true
		disableEnrichment = true
		disableSeasonBackfill = true
		disablePlayerPageMatchSync = true
	}

	return Config{
		Port:                       port,
		RiotAPIKey:                 os.Getenv("RIOT_API_KEY"),
		DatabaseURL:                os.Getenv("DATABASE_URL"),
		SafeMode:                   safeMode,
		DisableSnapshotSync:        disableSnapshotSync,
		DisableEnrichment:          disableEnrichment,
		DisableSeasonBackfill:      disableSeasonBackfill,
		DisablePlayerPageMatchSync: disablePlayerPageMatchSync,
	}
}

func envBool(key string) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}
