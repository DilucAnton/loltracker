package riot

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type SummonerDTO struct {
	ID            string `json:"id"`
	AccountID     string `json:"accountId"`
	PUUID         string `json:"puuid"`
	ProfileIconID int    `json:"profileIconId"`
	SummonerLevel int    `json:"summonerLevel"`
	Name          string `json:"name"`
}

func (c *Client) GetSummonerByID(summonerID string) (*SummonerDTO, error) {
	if summonerID == "" {
		err := fmt.Errorf("empty summonerID")
		c.recordMetric("summoner-v4.by-id", 0, err)
		return nil, err
	}
	url := fmt.Sprintf("https://ru.api.riotgames.com/lol/summoner/v4/summoners/%s", summonerID)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		c.recordMetric("summoner-v4.by-id", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("summoner-v4.by-id", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("summoner-v4 returned status %d", resp.StatusCode)
		c.recordMetric("summoner-v4.by-id", resp.StatusCode, err)
		return nil, err
	}

	var dto SummonerDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		c.recordMetric("summoner-v4.by-id", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("summoner-v4.by-id", resp.StatusCode, nil)

	return &dto, nil
}

func (c *Client) GetSummonerByPUUID(puuid string) (*SummonerDTO, error) {
	if puuid == "" {
		err := fmt.Errorf("empty puuid")
		c.recordMetric("summoner-v4.by-puuid", 0, err)
		return nil, err
	}

	url := fmt.Sprintf("https://ru.api.riotgames.com/lol/summoner/v4/summoners/by-puuid/%s", puuid)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		c.recordMetric("summoner-v4.by-puuid", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("summoner-v4.by-puuid", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("summoner-v4 by puuid returned status %d", resp.StatusCode)
		c.recordMetric("summoner-v4.by-puuid", resp.StatusCode, err)
		return nil, err
	}

	var dto SummonerDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		c.recordMetric("summoner-v4.by-puuid", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("summoner-v4.by-puuid", resp.StatusCode, nil)

	return &dto, nil
}
