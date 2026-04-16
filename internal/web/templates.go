package web

import (
	"fmt"
	"html/template"
	"net/url"
	"strings"
)

func NewTemplates() (map[string]*template.Template, error) {
	cache := map[string]*template.Template{}

	funcs := template.FuncMap{
		"add": func(a, b int) int {
			return a + b
		},
		"sub": func(a, b int) int {
			return a - b
		},
		"leaderboardURL": func(page int, query string) string {
			if query == "" {
				return fmt.Sprintf("/leaderboard?page=%d", page)
			}
			return fmt.Sprintf("/leaderboard?page=%d&%s", page, query)
		},
		"todaySortURL": func(currentBy, currentDir, target, query string) string {
			currentBy = normalizeTodaySortBy(currentBy)
			currentDir = normalizeTodaySortDir(currentDir)
			target = normalizeTodaySortBy(target)

			nextDir := defaultTodaySortDir(target)
			if currentBy == target {
				if currentDir == "asc" {
					nextDir = "desc"
				} else {
					nextDir = "asc"
				}
			}
			base := fmt.Sprintf("/today?sort=%s&dir=%s", target, nextDir)
			if strings.TrimSpace(query) == "" {
				return base
			}
			return base + "&q=" + url.QueryEscape(query)
		},
		"todaySortArrow": func(currentBy, currentDir, target string) string {
			currentBy = normalizeTodaySortBy(currentBy)
			currentDir = normalizeTodaySortDir(currentDir)
			target = normalizeTodaySortBy(target)
			if currentBy != target {
				return "↕"
			}
			if currentDir == "asc" {
				return "↑"
			}
			return "↓"
		},
	}

	leaderboardTmpl, err := template.New("base.html").Funcs(funcs).ParseFiles(
		"templates/base.html",
		"templates/leaderboard.html",
	)
	if err != nil {
		return nil, err
	}
	cache["leaderboard"] = leaderboardTmpl

	homeTmpl, err := template.New("base.html").Funcs(funcs).ParseFiles(
		"templates/base.html",
		"templates/home.html",
	)
	if err != nil {
		return nil, err
	}
	cache["home"] = homeTmpl

	playerTmpl, err := template.New("base.html").Funcs(funcs).ParseFiles(
		"templates/base.html",
		"templates/player.html",
	)
	if err != nil {
		return nil, err
	}
	cache["player"] = playerTmpl

	todayTmpl, err := template.New("base.html").Funcs(funcs).ParseFiles(
		"templates/base.html",
		"templates/today.html",
	)
	if err != nil {
		return nil, err
	}
	cache["today"] = todayTmpl

	adminOpsTmpl, err := template.New("base.html").Funcs(funcs).ParseFiles(
		"templates/base.html",
		"templates/admin_ops.html",
	)
	if err != nil {
		return nil, err
	}
	cache["admin_ops"] = adminOpsTmpl

	return cache, nil
}

func normalizeTodaySortBy(value string) string {
	switch value {
	case "rank", "matches", "wr":
		return value
	default:
		return "matches"
	}
}

func normalizeTodaySortDir(value string) string {
	if value == "asc" {
		return "asc"
	}
	return "desc"
}

func defaultTodaySortDir(sortBy string) string {
	if sortBy == "rank" {
		return "asc"
	}
	return "desc"
}
