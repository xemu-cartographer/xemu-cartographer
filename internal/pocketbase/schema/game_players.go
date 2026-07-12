package schema

import (
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
)

// Registration is coordinated from identity.go (M13): game_players relates to
// games, so games must register first. Exposes only the register function.

// registerGamePlayersCollection creates the M13 `game_players` collection —
// one row per player per game, the per-game stat breakdown that M15
// per-user / per-team stats aggregate. `gamertag` is stored as the raw string
// (matched to a gamertags row later) so a stat survives a gamertag rename or
// a player who never registered an account.
//
// Core stat line: kills / deaths / assists / score / team. The extra
// objective/detail counters (ctf_score, team_kills, suicides, kill_streak,
// multikill, shots_fired, shots_hit) are read live by the scraper per player
// and persisted here so /stats and leaderboards can surface objective-mode and
// accuracy stats — not just slayer K/D. Absent (zero) for gametypes that don't
// populate a given counter.
func registerGamePlayersCollection(app *pocketbase.PocketBase) error {
	gamesCol, err := app.FindCollectionByNameOrId("games")
	if err != nil {
		return err
	}

	// Reconcile an existing collection: add any objective-stat columns a db
	// predating the stats-persistence work is missing, then re-apply rules.
	if existing, err := app.FindCollectionByNameOrId("game_players"); err == nil {
		addMissingGamePlayersFields(existing)
		setGamePlayersRules(existing)
		return app.Save(existing)
	}

	collection := core.NewBaseCollection("game_players")
	collection.Fields.Add(
		&core.RelationField{Name: "game", Required: true, CollectionId: gamesCol.Id, MaxSelect: 1},
		&core.TextField{Name: "gamertag", Required: true, Max: 64, Presentable: true},
		&core.NumberField{Name: "team", OnlyInt: true},
		&core.NumberField{Name: "kills", OnlyInt: true},
		&core.NumberField{Name: "deaths", OnlyInt: true},
		&core.NumberField{Name: "assists", OnlyInt: true},
		&core.NumberField{Name: "score", OnlyInt: true},
		&core.NumberField{Name: "ctf_score", OnlyInt: true},
		&core.NumberField{Name: "team_kills", OnlyInt: true},
		&core.NumberField{Name: "suicides", OnlyInt: true},
		&core.NumberField{Name: "kill_streak", OnlyInt: true},
		&core.NumberField{Name: "multikill", OnlyInt: true},
		&core.NumberField{Name: "shots_fired", OnlyInt: true},
		&core.NumberField{Name: "shots_hit", OnlyInt: true},
		&core.NumberField{Name: "time_alive_ms", OnlyInt: true, Min: f64(0)},
		&core.JSONField{Name: "weapon_loadout", MaxSize: 1 << 16},
		&core.AutodateField{Name: "created", OnCreate: true},
	)

	collection.AddIndex("idx_game_players_game", false, "game", "")
	collection.AddIndex("idx_game_players_gamertag", false, "gamertag", "")

	setGamePlayersRules(collection)
	return app.Save(collection)
}

// addMissingGamePlayersFields adds only the objective-stat columns a
// pre-existing `game_players` collection lacks (idempotent field migration).
func addMissingGamePlayersFields(c *core.Collection) {
	for _, name := range []string{
		"ctf_score", "team_kills", "suicides",
		"kill_streak", "multikill", "shots_fired", "shots_hit",
	} {
		if c.Fields.GetByName(name) == nil {
			c.Fields.Add(&core.NumberField{Name: name, OnlyInt: true})
		}
	}
}

func setGamePlayersRules(c *core.Collection) {
	authed := "@request.auth.id != \"\""
	c.ListRule = &authed
	c.ViewRule = &authed
	c.CreateRule = nil
	c.UpdateRule = nil
	c.DeleteRule = nil
}
