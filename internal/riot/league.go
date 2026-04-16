package riot

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
)

type LeagueEntryDTO struct {
	PUUID        string `json:"puuid"`
	SummonerID   string `json:"summonerId"`
	SummonerName string `json:"summonerName"`
	LeaguePoints int    `json:"leaguePoints"`
	Wins         int    `json:"wins"`
	Losses       int    `json:"losses"`
	Rank         string `json:"rank"`
	Tier         string `json:"tier"`
}

func (c *Client) getLeagueEntries(platformHost, endpoint string) ([]LeagueEntryDTO, error) {
	url := fmt.Sprintf("https://%s%s", platformHost, endpoint)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		c.recordMetric("league-exp.entries", 0, err)
		return nil, err
	}

	req.Header.Set("X-Riot-Token", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordMetric("league-exp.entries", 0, err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("riot api returned status %d for %s", resp.StatusCode, endpoint)
		c.recordMetric("league-exp.entries", resp.StatusCode, err)
		return nil, err
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		c.recordMetric("league-exp.entries", resp.StatusCode, err)
		return nil, err
	}

	var entries []LeagueEntryDTO
	if err := json.Unmarshal(bodyBytes, &entries); err != nil {
		c.recordMetric("league-exp.entries", resp.StatusCode, err)
		return nil, err
	}
	c.recordMetric("league-exp.entries", resp.StatusCode, nil)

	return entries, nil
}

func (c *Client) getAllLeagueEntriesForTier(platformHost, queue, tier, division string) ([]LeagueEntryDTO, error) {
	all := make([]LeagueEntryDTO, 0, 256)

	for page := 1; ; page++ {
		endpoint := fmt.Sprintf(
			"/lol/league-exp/v4/entries/%s/%s/%s?page=%d",
			queue,
			tier,
			division,
			page,
		)

		entries, err := c.getLeagueEntries(platformHost, endpoint)
		if err != nil {
			return nil, err
		}

		log.Printf("league page fetched: tier=%s division=%s page=%d entries=%d", tier, division, page, len(entries))

		if len(entries) == 0 {
			break
		}

		for _, e := range entries {
			e.Tier = tier
			all = append(all, e)
		}

		// Защита от бесконечного цикла, если API вдруг начнет вести себя странно.
		if len(entries) < 200 {
			break
		}
	}

	return all, nil
}

func (c *Client) GetTopSoloQueueRU() ([]LeagueEntryDTO, error) {
	platformHost := "ru.api.riotgames.com"
	queue := "RANKED_SOLO_5x5"

	challenger, err := c.getAllLeagueEntriesForTier(platformHost, queue, "CHALLENGER", "I")
	if err != nil {
		return nil, err
	}

	grandmaster, err := c.getAllLeagueEntriesForTier(platformHost, queue, "GRANDMASTER", "I")
	if err != nil {
		return nil, err
	}

	master, err := c.getAllLeagueEntriesForTier(platformHost, queue, "MASTER", "I")
	if err != nil {
		return nil, err
	}

	all := make([]LeagueEntryDTO, 0, len(challenger)+len(grandmaster)+len(master))
	all = append(all, challenger...)
	all = append(all, grandmaster...)
	all = append(all, master...)

	sort.Slice(all, func(i, j int) bool {
		ti := tierWeight(all[i].Tier)
		tj := tierWeight(all[j].Tier)

		if ti != tj {
			return ti > tj
		}

		if all[i].LeaguePoints != all[j].LeaguePoints {
			return all[i].LeaguePoints > all[j].LeaguePoints
		}

		// Доп. стабильность сортировки
		if all[i].Wins != all[j].Wins {
			return all[i].Wins > all[j].Wins
		}

		return all[i].Losses < all[j].Losses
	})

	log.Printf(
		"league totals: challenger=%d grandmaster=%d master=%d all=%d",
		len(challenger),
		len(grandmaster),
		len(master),
		len(all),
	)

	return all, nil
}

func tierWeight(tier string) int {
	switch tier {
	case "CHALLENGER":
		return 3
	case "GRANDMASTER":
		return 2
	case "MASTER":
		return 1
	default:
		return 0
	}
}
