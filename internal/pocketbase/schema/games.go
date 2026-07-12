package schema

import (
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
)

// Registration is coordinated from identity.go (M13): games relates to series,
// so series must register first. games.go exposes only the register function.

// registerGamesCollection creates the M13 `games` collection — one singular
// contest (one round of Slayer, one CTF round) belonging to a series. It is the
// canonical "match" record for stats/leaderboards/history: written once on the
// scraper's Live→Ready transition (the path that already captures
// `cache.PreviousGame`); the per-player breakdown lives in game_players.
//
// Match-result columns:
//   - winner_team    — the unique highest-scoring team (nil/absent for FFA/ties)
//   - is_team_game   — whether the gametype scores by team
//   - score_limit    — the gametype's configured score/round limit (0 if none)
//   - team_scores    — structured [{team,score}] so consumers (Discord /stats)
//     don't have to parse score_summary
//   - score_summary  — the compact human string ("12 — 9"); kept for UIs
//   - dedup_key      — idempotency guard (see below)
//
// dedup_key makes the write path idempotent (see games.PersistFinishedGame):
// the scraper derives a stable-per-match key (container | ended_at | map |
// gametype) so re-processing the same captured end-of-match snapshot updates
// nothing instead of inserting a duplicate. The unique index is PARTIAL
// (WHERE dedup_key != ”) so keyless legacy/manual writes still store an empty
// key without colliding.
//
// snapshot_blob is an optional trimmed instanceCache JSON for replay/debug;
// the canonical per-tick event stream stays in the existing instance-keyed
// game_events firehose (the game↔events linkage is a deferred M13 decision —
// see the milestone Log).
func registerGamesCollection(app *pocketbase.PocketBase) error {
	seriesCol, err := app.FindCollectionByNameOrId("series")
	if err != nil {
		return err
	}

	// Reconcile an existing collection: add any match-result columns a db
	// predating the stats-persistence work is missing, then re-apply rules.
	// Dev dbs are ephemeral, but keep prod upgrade-safe rather than silently
	// skipping the new columns.
	if existing, err := app.FindCollectionByNameOrId("games"); err == nil {
		addMissingGamesFields(existing)
		setGamesRules(existing)
		return app.Save(existing)
	}

	collection := core.NewBaseCollection("games")
	collection.Fields.Add(
		&core.RelationField{Name: "series", Required: true, CollectionId: seriesCol.Id, MaxSelect: 1},
		&core.TextField{Name: "container", Max: 64},
		&core.TextField{Name: "host_machine_name", Max: 64},
		&core.TextField{Name: "map", Max: 64, Presentable: true},
		&core.TextField{Name: "gametype", Max: 64},
		&core.TextField{Name: "variant_name", Max: 128},
		&core.DateField{Name: "started_at"},
		&core.DateField{Name: "ended_at"},
		&core.NumberField{Name: "winner_team", OnlyInt: true},
		&core.BoolField{Name: "is_team_game"},
		&core.NumberField{Name: "score_limit", OnlyInt: true},
		&core.JSONField{Name: "team_scores", MaxSize: 1 << 14},
		&core.TextField{Name: "score_summary", Max: 256},
		&core.TextField{Name: "dedup_key", Max: 256},
		&core.JSONField{Name: "snapshot_blob", MaxSize: 1 << 20},
		&core.AutodateField{Name: "created", OnCreate: true},
	)

	addGamesIndexes(collection)

	setGamesRules(collection)
	return app.Save(collection)
}

// addMissingGamesFields adds only the columns a pre-existing `games` collection
// lacks (idempotent field-level migration for the match-result additions) and
// backfills the dedup-key partial-unique index.
func addMissingGamesFields(c *core.Collection) {
	if c.Fields.GetByName("is_team_game") == nil {
		c.Fields.Add(&core.BoolField{Name: "is_team_game"})
	}
	if c.Fields.GetByName("score_limit") == nil {
		c.Fields.Add(&core.NumberField{Name: "score_limit", OnlyInt: true})
	}
	if c.Fields.GetByName("team_scores") == nil {
		c.Fields.Add(&core.JSONField{Name: "team_scores", MaxSize: 1 << 14})
	}
	if c.Fields.GetByName("dedup_key") == nil {
		c.Fields.Add(&core.TextField{Name: "dedup_key", Max: 256})
	}
	addGamesIndexes(c)
}

// addGamesIndexes registers the games indexes (idempotent — PB de-dupes by
// name). The dedup_key index is UNIQUE but PARTIAL so empty keys don't collide.
func addGamesIndexes(c *core.Collection) {
	c.AddIndex("idx_games_series", false, "series", "")
	c.AddIndex("idx_games_ended_at", false, "ended_at", "")
	c.AddIndex("idx_games_dedup_key", true, "dedup_key", "dedup_key != ''")
}

func setGamesRules(c *core.Collection) {
	authed := "@request.auth.id != \"\""
	c.ListRule = &authed
	c.ViewRule = &authed
	c.CreateRule = nil
	c.UpdateRule = nil
	c.DeleteRule = nil
}
