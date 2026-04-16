package riot

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type AccountByPUUIDResponse struct {
	PUUID    string `json:"puuid"`
	GameName string `json:"gameName"`
	TagLine  string `json:"tagLine"`
}

func (c *Client) GetAccountByPUUID(puuid string) (*AccountByPUUIDResponse, error) {
	url := fmt.Sprintf("https://europe.api.riotgames.com/riot/account/v1/accounts/by-puuid/%s", puuid)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		c.recordMetric("account-v1.by-puuid", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("account-v1.by-puuid", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("account-v1 returned status %d", resp.StatusCode)
		c.recordMetric("account-v1.by-puuid", resp.StatusCode, err)
		return nil, err
	}

	var dto AccountByPUUIDResponse
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		c.recordMetric("account-v1.by-puuid", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("account-v1.by-puuid", resp.StatusCode, nil)

	return &dto, nil
}
