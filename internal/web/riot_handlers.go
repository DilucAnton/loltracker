package web

import (
	"fmt"
	"net/http"

	"lol-leaderboard/internal/riot"
)

type RiotHandler struct {
	client *riot.Client
}

func NewRiotHandler(client *riot.Client) *RiotHandler {
	return &RiotHandler{
		client: client,
	}
}

func (h *RiotHandler) TestAccount(w http.ResponseWriter, r *http.Request) {
	gameName := r.URL.Query().Get("gameName")
	tagLine := r.URL.Query().Get("tagLine")

	if gameName == "" || tagLine == "" {
		http.Error(w, "use ?gameName=...&tagLine=...", http.StatusBadRequest)
		return
	}

	account, err := h.client.GetAccountByRiotID(gameName, tagLine)
	if err != nil {
		http.Error(w, fmt.Sprintf("riot request failed: %v", err), http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(
		w,
		"PUUID: %s\nGameName: %s\nTagLine: %s\n",
		account.PUUID,
		account.GameName,
		account.TagLine,
	)
}
