package model

import "time"

type LiveGamePlayer struct {
	Name            string
	TagLine         string
	DisplayName     string
	Slug            string
	OPGGURL         string
	ProfileIconURL  string
	IsApex          bool
	RankPosition    int
	Tier            string
	LP              int
	RankIconURL     string
	ChampionID      int
	ChampionIconURL string
	TeamID          int
}

type LiveGameCard struct {
	GameID            int64
	QueueLabel        string
	GameStartTimeUnix int64
	DurationSeconds   int
	ApexParticipants  int
	BlueTeam          []LiveGamePlayer
	RedTeam           []LiveGamePlayer
}

type LivePlayingApexRow struct {
	Name              string
	TagLine           string
	DisplayName       string
	Slug              string
	ProfileIconURL    string
	RankPosition      int
	Tier              string
	LP                int
	RankIconURL       string
	ChampionID        int
	ChampionIconURL   string
	GameID            int64
	GameStartTimeUnix int64
}

type LiveGamesPageData struct {
	PageKind             string
	Title                string
	GeneratedAt          time.Time
	LastSuccessfulSyncAt *time.Time
	AutoRefreshSeconds   int
	ProbeBatchSize       int
	TotalApexPlayers     int
	ApexWithSummonerID   int
	ApexPlayingNow       int
	GamesCount           int
	Notice               string
	Games                []LiveGameCard
	PlayingApex          []LivePlayingApexRow
}
