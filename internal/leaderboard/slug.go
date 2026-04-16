package leaderboard

import (
	"strings"
	"unicode"
)

func BuildPlayerSlug(gameName, tagLine string) string {
	raw := strings.ToLower(strings.TrimSpace(gameName + "-" + tagLine))

	var b strings.Builder
	prevDash := false

	for _, r := range raw {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash {
				b.WriteRune('-')
				prevDash = true
			}
		}
	}

	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "unknown-player"
	}

	return slug
}
