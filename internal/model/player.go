package model

import "time"

type ChampionIcon struct {
	ChampionName string
	IconURL      string
	Games        int
	Wins         int
	Losses       int
	WinRate      float64
}

type Player struct {
	ID             int64
	PUUID          string
	SummonerID     string
	Slug           string
	RankPosition   int
	Name           string
	TagLine        string
	ProfileIconID  int
	SummonerLevel  int
	ProfileIconURL string
	RankIconURL    string
	Tier           string
	LP             int
	Wins           int
	Losses         int
	WinRate        float64
	MostPlayed     []ChampionIcon
}

type LeaderboardPageData struct {
	PageKind     string
	Title        string
	Players      []Player
	LastUpdated  time.Time
	CurrentPage  int
	PageSize     int
	TotalCount   int
	TotalPages   int
	VisiblePages []int
	Filters      LeaderboardFilters
	QueryString  string
}

type LeaderboardFilters struct {
	Query             string
	Tier              string
	MinLP             int
	OnlyWithChampions bool
}

type PlayerSearchSuggestion struct {
	Name           string  `json:"name"`
	TagLine        string  `json:"tagLine"`
	Slug           string  `json:"slug"`
	ProfileIconURL string  `json:"profileIconURL"`
	SummonerLevel  int     `json:"summonerLevel"`
	Tier           string  `json:"tier"`
	LP             int     `json:"lp"`
	WinRate        float64 `json:"winRate"`
	RankPosition   int     `json:"rankPosition"`
	TopChampion    string  `json:"topChampion"`
	TopChampionGP  int     `json:"topChampionGames"`
	TopChampionWR  float64 `json:"topChampionWR"`
}

type PlayerHistoryPoint struct {
	SnapshotAt   time.Time
	Tier         string
	LP           int
	Wins         int
	Losses       int
	WinRate      float64
	RankPosition int
}

type PlayerPageData struct {
	PageKind            string
	Title               string
	Player              Player
	LastUpdated         time.Time
	Found               bool
	History             []PlayerHistoryPoint
	SelectedPeriod      string
	SeasonBackfillState string
	TopChampions30d     []ChampionIcon
	TopChampionsSeason  []ChampionIcon
	PeriodState30d      string
	PeriodStateSeason   string
}

type HomePlayerHighlight struct {
	Name           string
	TagLine        string
	Slug           string
	ProfileIconURL string
	SummonerLevel  int
	Matches        int
}

type HomeChampionHighlight struct {
	ChampionName string
	IconURL      string
	Games        int
	WinRate      float64
	KDA          float64
	AvgKills     float64
	AvgDeaths    float64
	AvgAssists   float64
}

type HomePageData struct {
	PageKind              string
	Title                 string
	DateLabel             string
	LeaderboardLastSynced time.Time
	TotalApexPlayers      int
	MatchesToday          int
	ActivePlayersToday    int
	AvgMatchesPerActive   float64
	ChampionDiversity     int
	BackfillCompleted     int
	BackfillRemaining     int
	HasMostActivePlayer   bool
	MostActivePlayer      HomePlayerHighlight
	HasTopChampion        bool
	TopChampion           HomeChampionHighlight
	TodayPlayersPreview   []TodayPlayer
}

type TodayPlayer struct {
	Name               string
	TagLine            string
	Slug               string
	ProfileIconURL     string
	SummonerLevel      int
	Tier               string
	RankIconURL        string
	LP                 int
	RankPosition       int
	MatchesToday       int
	WinsToday          int
	LossesToday        int
	WinRateToday       float64
	TopChampionToday   string
	TopChampionIconURL string
	TopChampionGames   int
	TopChampionWinRate float64
	TopChampionKDA     float64
}

type TodayPlayersPageData struct {
	PageKind              string
	Title                 string
	DateLabel             string
	LeaderboardLastSynced time.Time
	TotalMatchesToday     int
	TotalPlayersToday     int
	SearchQuery           string
	SortBy                string
	SortDir               string
	Players               []TodayPlayer
}

type AdminSyncRun struct {
	JobName      string
	Status       string
	ErrorMessage string
	StartedAt    time.Time
	FinishedAt   *time.Time
}

type BackfillProgressRow struct {
	PlayerID     int64
	Slug         string
	Name         string
	TagLine      string
	RankPosition int
	Status       string
	Offset       int
	MatchesCount int
	LastRunAt    *time.Time
	CompletedAt  *time.Time
}

type BackfillOverview struct {
	Total       int
	Completed   int
	Running     int
	RateLimited int
	Pending     int
	NoState     int
}

type RiotAPIMetric struct {
	Key         string
	Calls       int
	Success     int
	Failed      int
	RateLimited int
	LastStatus  int
	LastError   string
	LastAt      *time.Time
}

type APICallGuide struct {
	Call     string
	Purpose  string
	WhenUsed string
	CostNote string
}

type AdminOpsPageData struct {
	PageKind           string
	Title              string
	GeneratedAt        time.Time
	Overview           BackfillOverview
	RecentBackfill     []BackfillProgressRow
	RecentSyncRuns     []AdminSyncRun
	RiotAPIMetrics     []RiotAPIMetric
	APICallGuide       []APICallGuide
	TotalApexPlayers   int
	MatchesToday       int
	ActivePlayersToday int
}
