package riot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

type MatchDTO struct {
	Metadata MatchMetadataDTO `json:"metadata"`
	Info     MatchInfoDTO     `json:"info"`
}

type MatchMetadataDTO struct {
	MatchID      string   `json:"matchId"`
	Participants []string `json:"participants"`
}

type MatchInfoDTO struct {
	GameCreation     int64                 `json:"gameCreation"`
	GameEndTimestamp int64                 `json:"gameEndTimestamp"`
	QueueID          int                   `json:"queueId"`
	Participants     []MatchParticipantDTO `json:"participants"`
}

type MatchParticipantDTO struct {
	PUUID        string `json:"puuid"`
	ChampionName string `json:"championName"`
	Win          bool   `json:"win"`
	Kills        int    `json:"kills"`
	Deaths       int    `json:"deaths"`
	Assists      int    `json:"assists"`
}

func (c *Client) GetMatchIDsByPUUID(puuid string, start, count int) ([]string, error) {
	if puuid == "" {
		err := fmt.Errorf("empty puuid")
		c.recordMetric("match-v5.ids-by-puuid", 0, err)
		return nil, err
	}
	if count <= 0 {
		count = 20
	}
	if start < 0 {
		start = 0
	}

	endpoint := fmt.Sprintf(
		"https://europe.api.riotgames.com/lol/match/v5/matches/by-puuid/%s/ids?start=%d&count=%d",
		url.PathEscape(puuid),
		start,
		count,
	)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		c.recordMetric("match-v5.ids-by-puuid", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("match-v5.ids-by-puuid", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("match-v5 ids returned status %d", resp.StatusCode)
		c.recordMetric("match-v5.ids-by-puuid", resp.StatusCode, err)
		return nil, err
	}

	var ids []string
	if err := json.NewDecoder(resp.Body).Decode(&ids); err != nil {
		c.recordMetric("match-v5.ids-by-puuid", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("match-v5.ids-by-puuid", resp.StatusCode, nil)

	return ids, nil
}

func (c *Client) GetMatchByID(matchID string) (*MatchDTO, error) {
	if matchID == "" {
		err := fmt.Errorf("empty matchID")
		c.recordMetric("match-v5.match-by-id", 0, err)
		return nil, err
	}

	endpoint := fmt.Sprintf(
		"https://europe.api.riotgames.com/lol/match/v5/matches/%s",
		url.PathEscape(matchID),
	)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		c.recordMetric("match-v5.match-by-id", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("match-v5.match-by-id", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("match-v5 match returned status %d", resp.StatusCode)
		c.recordMetric("match-v5.match-by-id", resp.StatusCode, err)
		return nil, err
	}

	var match MatchDTO
	if err := json.NewDecoder(resp.Body).Decode(&match); err != nil {
		c.recordMetric("match-v5.match-by-id", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("match-v5.match-by-id", resp.StatusCode, nil)

	return &match, nil
}
