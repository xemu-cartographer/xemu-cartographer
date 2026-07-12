package games

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Stewball32/xemu-cartographer/internal/series"
)

// PlayerStat is one player's per-game line for a finished contest. Kills /
// Deaths / Assists / Score / Team are the core line; the remaining counters are
// objective/detail stats the scraper reads per player (zero when the active
// gametype doesn't populate a given one).
type PlayerStat struct {
	Gamertag    string
	Team        int
	Kills       int
	Deaths      int
	Assists     int
	Score       int
	CTFScore    int
	TeamKills   int
	Suicides    int
	KillStreak  int
	Multikill   int
	ShotsFired  int
	ShotsHit    int
	TimeAliveMs int
}

// TeamScore is one team's final score, stored structured on the game so
// consumers (Discord /stats, standings) don't parse ScoreSummary.
type TeamScore struct {
	Team  int `json:"team"`
	Score int `json:"score"`
}

// FinishedGame is the persistence input for one completed contest, assembled
// from the scraper's Live→Ready `cache.PreviousGame` data + the owning
// container. An empty SeriesID auto-creates a 1-game series categorized from
// VariantName (M13b: "if no series exists, create a 1-game series").
//
// DedupKey makes the write idempotent: when set, PersistFinishedGame no-ops if
// a game with the same key already exists (see the func doc). The scraper
// derives a stable-per-match key so re-processing the same captured
// end-of-match snapshot never double-writes.
type FinishedGame struct {
	SeriesID        string
	Container       string
	HostMachineName string
	Map             string
	Gametype        string
	VariantName     string
	StartedAt       time.Time
	EndedAt         time.Time
	WinnerTeam      *int
	IsTeamGame      bool
	ScoreLimit      int
	TeamScores      []TeamScore
	ScoreSummary    string
	DedupKey        string
	Players         []PlayerStat
}

// Result reports what PersistFinishedGame created + the downstream chain
// outcome (events stamped, series standing after this game, ratings updated).
type Result struct {
	SeriesID       string
	GameID         string
	PlayerRowCount int
	CreatedSeries  bool

	// EventsStamped is how many game_events rows were back-linked to this game
	// (M13 option-a). SeriesStanding is the series' standing after this game
	// (M14). RatingsUpdated is how many ratings rows were upserted (M18).
	EventsStamped  int
	SeriesStanding series.Standing
	RatingsUpdated int

	// Duplicate is true when the write was skipped because a game with the same
	// DedupKey already existed (idempotent no-op). GameID / SeriesID then point
	// at the pre-existing rows and no new rows / chain effects were applied.
	Duplicate bool
}

// PersistFinishedGame writes one `games` row + N `game_players` rows for a
// finished contest, auto-creating a 1-game series when SeriesID is empty, then
// runs the game-end chain: stamp this instance's in-window `game_events` rows
// with the game id (M13 option-a), advance the series standing (M14
// series.Progress, ending it when the format is satisfied), and apply the
// per-game-type Elo rating update (M18). Returns the created ids + chain
// outcome.
//
// The caller (the scraper Live→Ready hook) is best-effort: log + continue on
// error so a persistence hiccup never stalls the scraper loop. Errors are
// surfaced (with the game id already in Result) so tests catch regressions and
// the caller can decide how loud to be.
//
// Idempotency: when fg.DedupKey is set and a game with that key already exists,
// this is a no-op that returns the existing ids with Result.Duplicate=true — no
// second game row, no duplicate players, no re-run of the series/rating chain.
// The check runs before any write (including series auto-creation), so a
// re-processed match never leaves an orphan series behind. An empty DedupKey
// disables the guard (always inserts) — the pre-idempotency behavior.
func PersistFinishedGame(app core.App, fg FinishedGame) (Result, error) {
	var res Result

	// Idempotency guard — skip the whole write if this match was already
	// persisted. Cheap indexed lookup on the partial-unique dedup_key column.
	if fg.DedupKey != "" {
		if existing, err := app.FindFirstRecordByFilter(
			"games", "dedup_key = {:k}", dbx.Params{"k": fg.DedupKey},
		); err == nil && existing != nil {
			res.GameID = existing.Id
			res.SeriesID = existing.GetString("series")
			res.Duplicate = true
			return res, nil
		}
	}

	seriesID := fg.SeriesID
	if seriesID == "" {
		sid, err := createSeriesForGame(app, fg)
		if err != nil {
			return res, fmt.Errorf("games.PersistFinishedGame: create series: %w", err)
		}
		seriesID = sid
		res.CreatedSeries = true
	}
	res.SeriesID = seriesID

	gamesCol, err := app.FindCollectionByNameOrId("games")
	if err != nil {
		return res, fmt.Errorf("games.PersistFinishedGame: lookup games: %w", err)
	}
	g := core.NewRecord(gamesCol)
	g.Set("series", seriesID)
	g.Set("container", fg.Container)
	g.Set("host_machine_name", fg.HostMachineName)
	g.Set("map", fg.Map)
	g.Set("gametype", fg.Gametype)
	g.Set("variant_name", fg.VariantName)
	if !fg.StartedAt.IsZero() {
		g.Set("started_at", fg.StartedAt)
	}
	if !fg.EndedAt.IsZero() {
		g.Set("ended_at", fg.EndedAt)
	}
	if fg.WinnerTeam != nil {
		g.Set("winner_team", *fg.WinnerTeam)
	}
	g.Set("is_team_game", fg.IsTeamGame)
	g.Set("score_limit", fg.ScoreLimit)
	if len(fg.TeamScores) > 0 {
		if b, err := json.Marshal(fg.TeamScores); err == nil {
			g.Set("team_scores", json.RawMessage(b))
		}
	}
	g.Set("score_summary", fg.ScoreSummary)
	g.Set("dedup_key", fg.DedupKey)
	if err := app.Save(g); err != nil {
		return res, fmt.Errorf("games.PersistFinishedGame: save game: %w", err)
	}
	res.GameID = g.Id

	playersCol, err := app.FindCollectionByNameOrId("game_players")
	if err != nil {
		return res, fmt.Errorf("games.PersistFinishedGame: lookup game_players: %w", err)
	}
	for _, p := range fg.Players {
		pr := core.NewRecord(playersCol)
		pr.Set("game", g.Id)
		pr.Set("gamertag", p.Gamertag)
		pr.Set("team", p.Team)
		pr.Set("kills", p.Kills)
		pr.Set("deaths", p.Deaths)
		pr.Set("assists", p.Assists)
		pr.Set("score", p.Score)
		pr.Set("ctf_score", p.CTFScore)
		pr.Set("team_kills", p.TeamKills)
		pr.Set("suicides", p.Suicides)
		pr.Set("kill_streak", p.KillStreak)
		pr.Set("multikill", p.Multikill)
		pr.Set("shots_fired", p.ShotsFired)
		pr.Set("shots_hit", p.ShotsHit)
		pr.Set("time_alive_ms", p.TimeAliveMs)
		if err := app.Save(pr); err != nil {
			return res, fmt.Errorf("games.PersistFinishedGame: save game_player %q: %w", p.Gamertag, err)
		}
		res.PlayerRowCount++
	}

	// Game-end chain: stamp events → advance series → update ratings.
	stamped, err := stampGameEvents(app, g.Id, fg.Container, fg.StartedAt, fg.EndedAt)
	if err != nil {
		return res, fmt.Errorf("games.PersistFinishedGame: stamp events: %w", err)
	}
	res.EventsStamped = stamped

	std, err := advanceSeries(app, seriesID, fg.EndedAt)
	if err != nil {
		return res, fmt.Errorf("games.PersistFinishedGame: advance series: %w", err)
	}
	res.SeriesStanding = std

	rated, err := updateRatings(app, fg.Gametype, fg.Players, fg.WinnerTeam)
	if err != nil {
		return res, fmt.Errorf("games.PersistFinishedGame: update ratings: %w", err)
	}
	res.RatingsUpdated = rated

	return res, nil
}

// createSeriesForGame creates the implicit 1-game series for a pickup match.
// Category is the M13c heuristic suggestion; format is exact-1; ended_at is
// stamped because the game (and therefore the series) just finished.
func createSeriesForGame(app core.App, fg FinishedGame) (string, error) {
	col, err := app.FindCollectionByNameOrId("series")
	if err != nil {
		return "", err
	}
	s := core.NewRecord(col)
	s.Set("format", "exact-n")
	s.Set("target_n", 1)
	s.Set("category", SuggestCategory(fg.VariantName))
	if !fg.StartedAt.IsZero() {
		s.Set("started_at", fg.StartedAt)
	}
	if !fg.EndedAt.IsZero() {
		s.Set("ended_at", fg.EndedAt)
	}
	if err := app.Save(s); err != nil {
		return "", err
	}
	return s.Id, nil
}
