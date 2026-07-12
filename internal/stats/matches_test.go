package stats_test

import (
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/tests"

	"github.com/Stewball32/xemu-cartographer/internal/stats"
)

func TestRecentMatches(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureCollections(t, app)

	s := mustSave(t, app, "series", map[string]any{"format": "single", "target_n": 1, "category": "casual"})
	// Two matches; g2 is persisted second so it should sort first (newest).
	g1 := mustSave(t, app, "games", map[string]any{
		"series": s.Id, "container": "pod-a", "map": "Blood Gulch", "gametype": "ctf",
		"winner_team": 0, "is_team_game": true, "score_limit": 3,
		"team_scores": `[{"team":0,"score":3},{"team":1,"score":1}]`, "score_summary": "3 — 1",
	})
	mustSave(t, app, "game_players", map[string]any{
		"game": g1.Id, "gamertag": "Stew", "team": 0, "kills": 10, "deaths": 5,
		"ctf_score": 3, "shots_fired": 120, "shots_hit": 60,
	})
	mustSave(t, app, "game_players", map[string]any{
		"game": g1.Id, "gamertag": "Fox", "team": 1, "kills": 5, "deaths": 10, "ctf_score": 1,
	})
	// PocketBase's `created` autodate is millisecond-precision; sleep so g2's
	// created is strictly greater than g1's and the newest-first assertion below
	// tests real recency rather than the (deterministic but arbitrary) id
	// tiebreak on a same-millisecond collision.
	time.Sleep(5 * time.Millisecond)
	g2 := mustSave(t, app, "games", map[string]any{
		"series": s.Id, "container": "pod-a", "map": "Wizard", "gametype": "slayer", "winner_team": 1,
	})
	mustSave(t, app, "game_players", map[string]any{"game": g2.Id, "gamertag": "Fox", "team": 1, "kills": 15})

	matches, err := stats.RecentMatches(app, 10)
	if err != nil {
		t.Fatalf("RecentMatches: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("matches = %d, want 2", len(matches))
	}
	// Newest first.
	if matches[0].ID != g2.Id {
		t.Errorf("matches[0] = %q, want newest %q", matches[0].ID, g2.Id)
	}

	ctf := matches[1]
	if ctf.Map != "Blood Gulch" || ctf.Gametype != "ctf" || !ctf.IsTeamGame || ctf.ScoreLimit != 3 {
		t.Errorf("ctf match projection wrong: %+v", ctf)
	}
	if len(ctf.TeamScores) != 2 || ctf.TeamScores[0].Score != 3 || ctf.TeamScores[1].Score != 1 {
		t.Errorf("team_scores = %+v, want [{0 3} {1 1}]", ctf.TeamScores)
	}
	if len(ctf.Players) != 2 {
		t.Fatalf("ctf players = %d, want 2", len(ctf.Players))
	}
	// Ordered by team; Stew (team 0) first.
	if ctf.Players[0].Gamertag != "Stew" || ctf.Players[0].CTFScore != 3 ||
		ctf.Players[0].ShotsFired != 120 || ctf.Players[0].ShotsHit != 60 {
		t.Errorf("Stew line wrong: %+v", ctf.Players[0])
	}
}

func TestRecentMatches_LimitAndEmpty(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureCollections(t, app)

	if got, _ := stats.RecentMatches(app, 0); got != nil {
		t.Errorf("limit 0 returned %d, want nil", len(got))
	}

	s := mustSave(t, app, "series", map[string]any{"format": "single", "target_n": 1, "category": "casual"})
	for i := 0; i < 3; i++ {
		mustSave(t, app, "games", map[string]any{"series": s.Id, "map": "m", "gametype": "slayer"})
	}
	got, err := stats.RecentMatches(app, 2)
	if err != nil {
		t.Fatalf("RecentMatches: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("limit 2 returned %d, want 2", len(got))
	}
}

func TestLeaderboard(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureCollections(t, app)

	mustSave(t, app, "ratings", map[string]any{"gamertag": "Low", "gametype": "slayer", "rating": 900.0, "games": 3})
	mustSave(t, app, "ratings", map[string]any{"gamertag": "High", "gametype": "slayer", "rating": 1300.0, "games": 8})
	mustSave(t, app, "ratings", map[string]any{"gamertag": "Mid", "gametype": "slayer", "rating": 1100.0, "games": 5})
	// A different gametype must not leak in.
	mustSave(t, app, "ratings", map[string]any{"gamertag": "Other", "gametype": "ctf", "rating": 2000.0, "games": 9})

	board, err := stats.Leaderboard(app, "slayer", 10)
	if err != nil {
		t.Fatalf("Leaderboard: %v", err)
	}
	if len(board) != 3 {
		t.Fatalf("board = %d, want 3 (ctf excluded)", len(board))
	}
	if board[0].Gamertag != "High" || board[1].Gamertag != "Mid" || board[2].Gamertag != "Low" {
		t.Errorf("order = %v, want High, Mid, Low", []string{board[0].Gamertag, board[1].Gamertag, board[2].Gamertag})
	}

	top2, _ := stats.Leaderboard(app, "slayer", 2)
	if len(top2) != 2 || top2[0].Gamertag != "High" {
		t.Errorf("top2 = %+v", top2)
	}
}
