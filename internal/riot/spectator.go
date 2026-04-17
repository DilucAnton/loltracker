package riot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

const QueueRankedSoloDuo = 420

type SpectatorParticipantDTO struct {
	SummonerID               string     `json:"summonerId"`
	PUUID                    string     `json:"puuid"`
	SummonerName             string     `json:"summonerName"`
	TeamID                   int        `json:"teamId"`
	ChampionID               int        `json:"championId"`
	RiotID                   string     `json:"riotId"`
	RiotIDGameName           string     `json:"riotIdGameName"`
	RiotIDTagLine            string     `json:"riotIdTagline"`
	RiotIDTagline            string     `json:"riotIdTagLine"`
	ProfileIconID            int        `json:"profileIconId"`
	Bot                      bool       `json:"bot"`
	Spell1ID                 int        `json:"spell1Id"`
	Spell2ID                 int        `json:"spell2Id"`
	GameCustomizationObjects []struct{} `json:"gameCustomizationObjects"`
}

func (c *Client) GetActiveGameByPUUID(puuid string) (*ActiveGameInfoDTO, error) {
	if puuid == "" {
		err := fmt.Errorf("empty puuid")
		c.recordMetric("spectator-v5.active-game", 0, err)
		return nil, err
	}

	endpoint := fmt.Sprintf(
		"https://ru.api.riotgames.com/lol/spectator/v5/active-games/by-summoner/%s",
		url.PathEscape(puuid),
	)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		c.recordMetric("spectator-v5.active-game", 0, err)
		return nil, err
	}
	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("spectator-v5.active-game", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		c.recordMetric("spectator-v5.active-game", resp.StatusCode, fmt.Errorf("spectator-v5 returned status 404"))
		return nil, nil
	}

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("spectator-v5 returned status %d", resp.StatusCode)
		c.recordMetric("spectator-v5.active-game", resp.StatusCode, err)
		return nil, err
	}

	var dto ActiveGameInfoDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		c.recordMetric("spectator-v5.active-game", resp.StatusCode, err)
		return nil, err
	}

	c.recordMetric("spectator-v5.active-game", resp.StatusCode, nil)
	return &dto, nil
}

type ActiveGameInfoDTO struct {
	GameID            int64                     `json:"gameId"`
	GameStartTime     int64                     `json:"gameStartTime"`
	GameLengthSeconds int                       `json:"gameLength"`
	GameQueueConfigID int                       `json:"gameQueueConfigId"`
	Participants      []SpectatorParticipantDTO `json:"participants"`
}

func (c *Client) GetActiveGameBySummonerID(summonerID string) (*ActiveGameInfoDTO, error) {
	if summonerID == "" {
		err := fmt.Errorf("empty summonerID")
		c.recordMetric("spectator-v4.active-game", 0, err)
		return nil, err
	}

	url := fmt.Sprintf(
		"https://ru.api.riotgames.com/lol/spectator/v4/active-games/by-summoner/%s",
		summonerID,
	)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		c.recordMetric("spectator-v4.active-game", 0, err)
		return nil, err
	}
	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("spectator-v4.active-game", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		c.recordMetric("spectator-v4.active-game", resp.StatusCode, fmt.Errorf("spectator-v4 returned status 404"))
		return nil, nil
	}

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("spectator-v4 returned status %d", resp.StatusCode)
		c.recordMetric("spectator-v4.active-game", resp.StatusCode, err)
		return nil, err
	}

	var dto ActiveGameInfoDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		c.recordMetric("spectator-v4.active-game", resp.StatusCode, err)
		return nil, err
	}

	c.recordMetric("spectator-v4.active-game", resp.StatusCode, nil)
	return &dto, nil
}

func BuildChampionIconURLByID(championID int) string {
	if championID <= 0 {
		return ""
	}

	return fmt.Sprintf(
		"https://raw.communitydragon.org/latest/plugins/rcp-be-lol-game-data/global/default/v1/champion-icons/%d.png",
		championID,
	)
}
