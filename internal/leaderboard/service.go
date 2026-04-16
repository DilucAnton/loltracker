package leaderboard

import (
	"time"

	"lol-leaderboard/internal/model"
)

type Service interface {
	GetTopPlayers() ([]model.Player, time.Time, error)
}
