package stats

import (
	"encoding/json"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Stewball32/xemu-cartographer/internal/rating"
)

// A "match" is one `games` row (one round of Slayer, one CTF game, …) plus its
// `game_players` breakdown. These read helpers back match history, the Discord
// /stats surface, and leaderboards. Per-player aggregation (a player's totals,
// per-gametype splits, win rate) lives in aggregate.go + query.go; this file
// covers the whole-match and leaderboard reads.

// TeamScore mirrors one entry of a game's stored team_scores JSON.
type TeamScore struct {
	Team  int `json:"team"`
	Score int `json:"score"`
}

// MatchPlayer is one player's persisted line in a match (a game_players row).
type MatchPlayer struct {
	Gamertag    string `json:"gamertag"`
	Team        int    `json:"team"`
	Kills       int    `json:"kills"`
	Deaths      int    `json:"deaths"`
	Assists     int    `json:"assists"`
	Score       int    `json:"score"`
	CTFScore    int    `json:"ctf_score"`
	TeamKills   int    `json:"team_kills"`
	Suicides    int    `json:"suicides"`
	KillStreak  int    `json:"kill_streak"`
	Multikill   int    `json:"multikill"`
	ShotsFired  int    `json:"shots_fired"`
	ShotsHit    int    `json:"shots_hit"`
	TimeAliveMs int64  `json:"time_alive_ms"`
}

// Match is one finished contest: the games row projected with its per-player
// breakdown. WinnerTeam is the recorded winning team, but note the same v1
// limitation as advanceSeries / the stats projection: an unrecorded winner
// (FFA / tie) reads back as 0, indistinguishable from "team 0 won" — use
// IsTeamGame + TeamScores when that distinction matters.
type Match struct {
	ID              string        `json:"id"`
	SeriesID        string        `json:"series_id"`
	Container       string        `json:"container"`
	HostMachineName string        `json:"host_machine_name"`
	Map             string        `json:"map"`
	Gametype        string        `json:"gametype"`
	VariantName     string        `json:"variant_name"`
	StartedAt       time.Time     `json:"started_at"`
	EndedAt         time.Time     `json:"ended_at"`
	IsTeamGame      bool          `json:"is_team_game"`
	ScoreLimit      int           `json:"score_limit"`
	WinnerTeam      int           `json:"winner_team"`
	TeamScores      []TeamScore   `json:"team_scores"`
	ScoreSummary    string        `json:"score_summary"`
	Players         []MatchPlayer `json:"players"`
}

// RecentMatches returns the most recently persisted matches (newest first),
// each with its full game_players breakdown. limit <= 0 returns nil.
//
// Ordered by `created` (the autodate, always set + monotonic with the
// game-end write order) so it is robust even if a game_ended_at is unset.
// `-id` is a deterministic secondary sort: PocketBase's `created` autodate has
// only millisecond precision, so two matches written in the same millisecond
// would otherwise tie and come back in undefined (rowid) order — the tiebreak
// keeps the feed stable for pagination. Real matches end seconds apart, so the
// tiebreak is only ever cosmetic in production.
// Players are fetched per match — fine for the small limits this serves (match
// history pages, a Discord feed); a single windowed join is the follow-up if a
// caller ever needs hundreds.
func RecentMatches(app core.App, limit int) ([]Match, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := app.FindRecordsByFilter("games", "id != ''", "-created,-id", limit, 0)
	if err != nil {
		return nil, err
	}
	out := make([]Match, 0, len(rows))
	for _, g := range rows {
		m, err := matchFromGame(app, g)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// MatchByID returns a single match by its games-row id, players included.
// Returns (nil, err) when the id doesn't resolve.
func MatchByID(app core.App, id string) (*Match, error) {
	g, err := app.FindRecordById("games", id)
	if err != nil {
		return nil, err
	}
	m, err := matchFromGame(app, g)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// matchFromGame projects a games record + its game_players rows into a Match.
func matchFromGame(app core.App, g *core.Record) (Match, error) {
	m := Match{
		ID:              g.Id,
		SeriesID:        g.GetString("series"),
		Container:       g.GetString("container"),
		HostMachineName: g.GetString("host_machine_name"),
		Map:             g.GetString("map"),
		Gametype:        g.GetString("gametype"),
		VariantName:     g.GetString("variant_name"),
		StartedAt:       g.GetDateTime("started_at").Time(),
		EndedAt:         g.GetDateTime("ended_at").Time(),
		IsTeamGame:      g.GetBool("is_team_game"),
		ScoreLimit:      g.GetInt("score_limit"),
		WinnerTeam:      g.GetInt("winner_team"),
		ScoreSummary:    g.GetString("score_summary"),
	}
	if raw := g.GetString("team_scores"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &m.TeamScores)
	}

	players, err := app.FindRecordsByFilter(
		"game_players", "game = {:g}", "team", 0, 0, dbx.Params{"g": g.Id},
	)
	if err != nil {
		return m, err
	}
	for _, p := range players {
		m.Players = append(m.Players, MatchPlayer{
			Gamertag:    p.GetString("gamertag"),
			Team:        p.GetInt("team"),
			Kills:       p.GetInt("kills"),
			Deaths:      p.GetInt("deaths"),
			Assists:     p.GetInt("assists"),
			Score:       p.GetInt("score"),
			CTFScore:    p.GetInt("ctf_score"),
			TeamKills:   p.GetInt("team_kills"),
			Suicides:    p.GetInt("suicides"),
			KillStreak:  p.GetInt("kill_streak"),
			Multikill:   p.GetInt("multikill"),
			ShotsFired:  p.GetInt("shots_fired"),
			ShotsHit:    p.GetInt("shots_hit"),
			TimeAliveMs: int64(p.GetInt("time_alive_ms")),
		})
	}
	return m, nil
}

// Leaderboard reads the per-game-type ratings store and returns the ranked top
// entries (highest rating first; see rating.Rank for tie-breaks). limit <= 0
// returns an empty slice. This is the canonical leaderboard query — the M18
// Discord /leaderboard + /rank commands read the same `ratings` rows.
func Leaderboard(app core.App, gametype string, limit int) ([]rating.Entry, error) {
	rows, err := app.FindRecordsByFilter(
		"ratings", "gametype = {:gt}", "-rating", 0, 0, dbx.Params{"gt": gametype},
	)
	if err != nil {
		return nil, err
	}
	entries := make([]rating.Entry, 0, len(rows))
	for _, r := range rows {
		entries = append(entries, rating.Entry{
			Gamertag: r.GetString("gamertag"),
			Rating:   r.GetFloat("rating"),
			Games:    r.GetInt("games"),
		})
	}
	return rating.TopN(entries, limit), nil
}
