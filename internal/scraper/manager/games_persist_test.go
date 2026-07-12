package manager

import (
	"testing"
	"time"

	"github.com/Stewball32/xemu-cartographer/internal/scraper"
)

// TestFinishedGameFromGameData_ProjectsMatchResult exercises the previously
// untested GameData→FinishedGame projection: match-result fields, structured
// team scores, the host-machine pick, the winner (unique high-score team), the
// stable dedup key, and the per-player objective stats.
func TestFinishedGameFromGameData_ProjectsMatchResult(t *testing.T) {
	local := true
	remote := false
	endedAt := time.Date(2023, 11, 14, 22, 18, 20, 0, time.UTC)

	gd := &scraper.GameData{
		Map:         "Blood Gulch",
		Gametype:    "ctf",
		VariantName: "Capture the Flag",
		IsTeamGame:  true,
		ScoreLimit:  3,
		TeamScores:  []scraper.TeamScore{{Team: 0, Score: 3}, {Team: 1, Score: 1}},
		Machines: []scraper.GameMachine{
			{Index: 0, Name: "console-a", IsLocal: &local},
			{Index: 1, Name: "console-b", IsLocal: &remote},
		},
		Players: []scraper.GamePlayer{
			{
				Name: "Stewie", Team: 0, Kills: 10, Deaths: 5, Assists: 2, Score: 3,
				CTFScore: 3, TeamKills: 1, Suicides: 0, KillStreak: 4, Multikill: 2,
				ShotsFired: 120, ShotsHit: 60,
			},
			{
				Name: "BlueFox", Team: 1, Kills: 5, Deaths: 10, Assists: 1, Score: 1,
				CTFScore: 1, TeamKills: 0, Suicides: 2, KillStreak: 1, Multikill: 0,
				ShotsFired: 90, ShotsHit: 20,
			},
		},
	}

	fg, ok := finishedGameFromGameData("pod-a", gd, endedAt)
	if !ok {
		t.Fatal("ok = false, want true")
	}

	if fg.Container != "pod-a" || fg.Map != "Blood Gulch" || fg.Gametype != "ctf" {
		t.Errorf("identity mismatch: %+v", fg)
	}
	if !fg.IsTeamGame || fg.ScoreLimit != 3 {
		t.Errorf("is_team_game=%v score_limit=%d, want true/3", fg.IsTeamGame, fg.ScoreLimit)
	}
	if fg.HostMachineName != "console-a" {
		t.Errorf("host machine = %q, want console-a", fg.HostMachineName)
	}
	if fg.WinnerTeam == nil || *fg.WinnerTeam != 0 {
		t.Errorf("winner_team = %v, want 0 (unique high-score team)", fg.WinnerTeam)
	}
	if len(fg.TeamScores) != 2 || fg.TeamScores[0].Score != 3 || fg.TeamScores[1].Score != 1 {
		t.Errorf("team_scores = %+v", fg.TeamScores)
	}
	wantKey := "pod-a|2023-11-14T22:18:20Z|Blood Gulch|ctf"
	if fg.DedupKey != wantKey {
		t.Errorf("dedup_key = %q, want %q", fg.DedupKey, wantKey)
	}

	if len(fg.Players) != 2 {
		t.Fatalf("players = %d, want 2", len(fg.Players))
	}
	s := fg.Players[0]
	if s.Gamertag != "Stewie" || s.Kills != 10 || s.Deaths != 5 || s.Assists != 2 {
		t.Errorf("core line wrong: %+v", s)
	}
	if s.CTFScore != 3 || s.TeamKills != 1 || s.KillStreak != 4 || s.Multikill != 2 ||
		s.ShotsFired != 120 || s.ShotsHit != 60 {
		t.Errorf("objective stats wrong: %+v", s)
	}
}

// TestDedupKey_StableAcrossCalls confirms the key is deterministic for the same
// match capture (so a re-processed snapshot dedups) and canonicalizes the time.
func TestDedupKey_StableAcrossCalls(t *testing.T) {
	t1 := time.Date(2023, 11, 14, 22, 18, 20, 0, time.UTC)
	t2 := t1.In(time.FixedZone("PST", -8*3600)) // same instant, different zone

	k1 := dedupKey("pod-a", t1, "Blood Gulch", "ctf")
	k2 := dedupKey("pod-a", t2, "Blood Gulch", "ctf")
	if k1 != k2 {
		t.Errorf("key not zone-stable: %q vs %q", k1, k2)
	}
	if k1 == dedupKey("pod-b", t1, "Blood Gulch", "ctf") {
		t.Error("different container produced same key")
	}
	if k1 == dedupKey("pod-a", t1.Add(time.Second), "Blood Gulch", "ctf") {
		t.Error("different end time produced same key")
	}
}

// TestFinishedGameFromGameData_TieHasNoWinner confirms a tied team game records
// no winner (WinnerTeam nil).
func TestFinishedGameFromGameData_TieHasNoWinner(t *testing.T) {
	gd := &scraper.GameData{
		Map: "Wizard", Gametype: "slayer", IsTeamGame: true,
		TeamScores: []scraper.TeamScore{{Team: 0, Score: 5}, {Team: 1, Score: 5}},
		Players:    []scraper.GamePlayer{{Name: "A", Team: 0}, {Name: "B", Team: 1}},
	}
	fg, ok := finishedGameFromGameData("pod-a", gd, time.Unix(1_700_000_000, 0))
	if !ok {
		t.Fatal("ok = false")
	}
	if fg.WinnerTeam != nil {
		t.Errorf("winner_team = %v, want nil on a tie", fg.WinnerTeam)
	}
}

// TestFinishedGameFromGameData_NilData returns ok=false so the caller skips.
func TestFinishedGameFromGameData_NilData(t *testing.T) {
	if _, ok := finishedGameFromGameData("pod-a", nil, time.Now()); ok {
		t.Error("ok = true on nil GameData, want false")
	}
}
