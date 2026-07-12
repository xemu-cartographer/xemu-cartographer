package games_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/tests"

	"github.com/Stewball32/xemu-cartographer/internal/games"
)

// richGame is a finished match carrying the objective/detail stats + structured
// team scores + a dedup key (the shape the scraper now projects).
func richGame() games.FinishedGame {
	winner := 0
	return games.FinishedGame{
		Container:       "pod-a",
		HostMachineName: "console-a",
		Map:             "Blood Gulch",
		Gametype:        "ctf",
		VariantName:     "Capture the Flag",
		StartedAt:       time.Unix(1_700_000_000, 0),
		EndedAt:         time.Unix(1_700_000_300, 0),
		WinnerTeam:      &winner,
		IsTeamGame:      true,
		ScoreLimit:      3,
		TeamScores:      []games.TeamScore{{Team: 0, Score: 3}, {Team: 1, Score: 1}},
		ScoreSummary:    "3 — 1",
		DedupKey:        "pod-a|2023-11-14T22:18:20Z|Blood Gulch|ctf",
		Players: []games.PlayerStat{
			{
				Gamertag: "Stewie", Team: 0, Kills: 10, Deaths: 5, Assists: 2, Score: 3,
				CTFScore: 3, TeamKills: 1, Suicides: 0, KillStreak: 4, Multikill: 2,
				ShotsFired: 120, ShotsHit: 60, TimeAliveMs: 250_000,
			},
			{
				Gamertag: "BlueFox", Team: 1, Kills: 5, Deaths: 10, Assists: 1, Score: 1,
				CTFScore: 1, TeamKills: 0, Suicides: 2, KillStreak: 1, Multikill: 0,
				ShotsFired: 90, ShotsHit: 20, TimeAliveMs: 180_000,
			},
		},
	}
}

// TestPersistFinishedGame_PersistsObjectiveStatsAndTeamScores verifies the
// added match-result columns (team scores, is_team_game, score_limit) and the
// per-player objective/detail counters round-trip through the write path.
func TestPersistFinishedGame_PersistsObjectiveStatsAndTeamScores(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureCollections(t, app)

	res, err := games.PersistFinishedGame(app, richGame())
	if err != nil {
		t.Fatalf("PersistFinishedGame: %v", err)
	}

	g, err := app.FindRecordById("games", res.GameID)
	if err != nil {
		t.Fatalf("find game: %v", err)
	}
	if !g.GetBool("is_team_game") {
		t.Error("is_team_game = false, want true")
	}
	if got := g.GetInt("score_limit"); got != 3 {
		t.Errorf("score_limit = %d, want 3", got)
	}
	if got := g.GetString("dedup_key"); got != richGame().DedupKey {
		t.Errorf("dedup_key = %q, want %q", got, richGame().DedupKey)
	}
	var ts []games.TeamScore
	if err := json.Unmarshal([]byte(g.GetString("team_scores")), &ts); err != nil {
		t.Fatalf("unmarshal team_scores: %v (raw=%q)", err, g.GetString("team_scores"))
	}
	if len(ts) != 2 || ts[0].Team != 0 || ts[0].Score != 3 || ts[1].Score != 1 {
		t.Errorf("team_scores = %+v, want [{0 3} {1 1}]", ts)
	}

	players, err := app.FindRecordsByFilter("game_players", "gamertag = 'Stewie'", "", 0, 0)
	if err != nil || len(players) != 1 {
		t.Fatalf("find Stewie: err=%v n=%d", err, len(players))
	}
	p := players[0]
	for field, want := range map[string]int{
		"ctf_score": 3, "team_kills": 1, "suicides": 0, "kill_streak": 4,
		"multikill": 2, "shots_fired": 120, "shots_hit": 60,
	} {
		if got := p.GetInt(field); got != want {
			t.Errorf("Stewie %s = %d, want %d", field, got, want)
		}
	}
}

// TestPersistFinishedGame_Idempotent verifies a second write of the same
// DedupKey is a no-op: no duplicate game / players, Result flagged Duplicate,
// and the downstream chain (ratings) not applied twice.
func TestPersistFinishedGame_Idempotent(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureCollections(t, app)

	first, err := games.PersistFinishedGame(app, richGame())
	if err != nil {
		t.Fatalf("first persist: %v", err)
	}
	if first.Duplicate {
		t.Error("first write flagged Duplicate")
	}

	second, err := games.PersistFinishedGame(app, richGame())
	if err != nil {
		t.Fatalf("second persist: %v", err)
	}
	if !second.Duplicate {
		t.Error("second write not flagged Duplicate")
	}
	if second.GameID != first.GameID {
		t.Errorf("duplicate returned game id %q, want existing %q", second.GameID, first.GameID)
	}
	if second.SeriesID != first.SeriesID {
		t.Errorf("duplicate returned series id %q, want existing %q", second.SeriesID, first.SeriesID)
	}

	gamesRows, _ := app.FindAllRecords("games")
	if len(gamesRows) != 1 {
		t.Errorf("games rows = %d, want 1 (no duplicate)", len(gamesRows))
	}
	playerRows, _ := app.FindAllRecords("game_players")
	if len(playerRows) != 2 {
		t.Errorf("game_players rows = %d, want 2 (no duplicate)", len(playerRows))
	}
	seriesRows, _ := app.FindAllRecords("series")
	if len(seriesRows) != 1 {
		t.Errorf("series rows = %d, want 1 (no orphan series from the dup path)", len(seriesRows))
	}
	// The chain must not double-count: each player has exactly one game.
	ratingRows, _ := app.FindAllRecords("ratings")
	for _, r := range ratingRows {
		if got := r.GetInt("games"); got != 1 {
			t.Errorf("rating %q games = %d, want 1 (chain applied twice?)", r.GetString("gamertag"), got)
		}
	}
}

// TestPersistFinishedGame_NoDedupKeyStillWrites confirms the guard is opt-in:
// an empty DedupKey keeps the pre-idempotency behavior (always inserts), so two
// keyless writes produce two games without tripping the partial-unique index.
func TestPersistFinishedGame_NoDedupKeyStillWrites(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureCollections(t, app)

	fg := richGame()
	fg.DedupKey = ""
	if _, err := games.PersistFinishedGame(app, fg); err != nil {
		t.Fatalf("first keyless persist: %v", err)
	}
	if _, err := games.PersistFinishedGame(app, fg); err != nil {
		t.Fatalf("second keyless persist: %v", err)
	}
	gamesRows, _ := app.FindAllRecords("games")
	if len(gamesRows) != 2 {
		t.Errorf("games rows = %d, want 2 (empty dedup_key must not collide)", len(gamesRows))
	}
}
