package riot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type Client struct {
	apiKey     string
	httpClient *http.Client
	metricsMu  sync.Mutex
	metrics    map[string]*metricCounter
}

type metricCounter struct {
	Key         string
	Calls       int
	Success     int
	Failed      int
	RateLimited int
	LastStatus  int
	LastError   string
	LastAt      *time.Time
}

type APIMetricSnapshot struct {
	Key         string
	Calls       int
	Success     int
	Failed      int
	RateLimited int
	LastStatus  int
	LastError   string
	LastAt      *time.Time
}

func NewClient(apiKey string) *Client {
	return &Client{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		metrics: make(map[string]*metricCounter),
	}
}

type AccountByRiotIDResponse struct {
	PUUID    string `json:"puuid"`
	GameName string `json:"gameName"`
	TagLine  string `json:"tagLine"`
}

func (c *Client) GetAccountByRiotID(gameName, tagLine string) (*AccountByRiotIDResponse, error) {
	escapedGameName := url.PathEscape(gameName)
	escapedTagLine := url.PathEscape(tagLine)

	endpoint := fmt.Sprintf(
		"https://europe.api.riotgames.com/riot/account/v1/accounts/by-riot-id/%s/%s",
		escapedGameName,
		escapedTagLine,
	)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		c.recordMetric("account-v1.by-riot-id", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("account-v1.by-riot-id", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("riot api returned status %d", resp.StatusCode)
		c.recordMetric("account-v1.by-riot-id", resp.StatusCode, err)
		return nil, err
	}

	var account AccountByRiotIDResponse
	err = json.NewDecoder(resp.Body).Decode(&account)
	if err != nil {
		c.recordMetric("account-v1.by-riot-id", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("account-v1.by-riot-id", resp.StatusCode, nil)

	return &account, nil

}

func BuildProfileIconURL(profileIconID int) string {
	if profileIconID <= 0 {
		return ""
	}

	return fmt.Sprintf(
		"https://raw.communitydragon.org/latest/plugins/rcp-be-lol-game-data/global/default/v1/profile-icons/%d.jpg",
		profileIconID,
	)
}

func BuildRankIconURL(tier string) string {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "iron":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-iron.png"
	case "bronze":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-bronze.png"
	case "silver":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-silver.png"
	case "gold":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-gold.png"
	case "platinum":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-platinum.png"
	case "emerald":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-emerald.png"
	case "diamond":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-diamond.png"
	case "master":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-master.png"
	case "grandmaster":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-grandmaster.png"
	case "challenger":
		return "https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/ranked-emblem/emblem-challenger.png"
	default:
		return ""
	}
}
func BuildChampionIconURL(championName string) string {
	if strings.TrimSpace(championName) == "" {
		return ""
	}

	return fmt.Sprintf(
		"https://ddragon.leagueoflegends.com/cdn/15.8.1/img/champion/%s.png",
		championName,
	)
}

func (c *Client) recordMetric(key string, statusCode int, err error) {
	c.metricsMu.Lock()
	defer c.metricsMu.Unlock()

	m, ok := c.metrics[key]
	if !ok {
		m = &metricCounter{Key: key}
		c.metrics[key] = m
	}

	now := time.Now()
	m.Calls++
	m.LastAt = &now
	m.LastStatus = statusCode

	if err == nil && statusCode >= 200 && statusCode < 300 {
		m.Success++
		m.LastError = ""
		return
	}

	m.Failed++
	if err != nil {
		m.LastError = err.Error()
	} else {
		m.LastError = fmt.Sprintf("status %d", statusCode)
	}

	if statusCode == http.StatusTooManyRequests || (err != nil && strings.Contains(err.Error(), "429")) {
		m.RateLimited++
	}
}

func (c *Client) GetAPIMetricsSnapshot() []APIMetricSnapshot {
	c.metricsMu.Lock()
	defer c.metricsMu.Unlock()

	result := make([]APIMetricSnapshot, 0, len(c.metrics))
	for _, m := range c.metrics {
		result = append(result, APIMetricSnapshot{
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

	sort.Slice(result, func(i, j int) bool {
		if result[i].Calls != result[j].Calls {
			return result[i].Calls > result[j].Calls
		}
		return result[i].Key < result[j].Key
	})

	return result
}
