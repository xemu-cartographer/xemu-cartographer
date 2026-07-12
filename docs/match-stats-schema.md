# Match-stats persistence — schema & read API

**Audience:** the Discord `/stats` + leaderboards task, and anyone reading
persisted match results.

**TL;DR:** match-stats persistence is **already live** as the `games` +
`game_players` collections (the M13–M18 stack). A "match" is one `games` row.
This doc is the source of truth for those collections' fields, the write
trigger, and the Go read helpers — read it before building anything that reads
match stats. There is **no** separate `matches`/`match_players` collection;
`games`/`game_players` **are** the match-stats tables (see the note at the end).

---

## The write trigger

The scraper writes one match at **match end** — the `Live → Ready` phase edge
(the engine leaving `in_game`, i.e. the post-game / carnage-report transition).
Path:

```
scraper runLive (Live→Ready) 
  → manager.persistFinishedGame               internal/scraper/manager/games_persist.go
  → finishedGameFromGameData (GameData→FinishedGame projection)
  → games.PersistFinishedGame(app, FinishedGame)   internal/games/persist.go
      → 1 games row + N game_players rows
      → auto-creates a 1-game `series` if none supplied
      → stamps this instance's in-window game_events with the game id
      → advances the series standing (internal/series)
      → applies a per-gametype Elo update into `ratings` (internal/rating)
```

**Idempotent.** Each match gets a stable `dedup_key`
(`container | ended_at(RFC3339Nano,UTC) | map | gametype`). `PersistFinishedGame`
no-ops if a game with that key already exists (returns the existing ids with
`Result.Duplicate = true`), so re-processing the same end-of-match snapshot never
double-writes. A partial-unique index enforces it at the DB level.

**Players are keyed by the raw gamertag string** the scraper reads from guest
memory (`game_players.gamertag`), stored verbatim so a stat survives a gamertag
rename or a player who never registered an account. Join to a `gamertags` row /
user by matching that string (lower/trim) when you need account identity.

> **Live gap:** the `GameData → FinishedGame` projection is fully unit-tested
> but only runs against a real Halo: CE match, which is host-box-only (no xemu
> in CI). The persistence layer itself (`internal/games`, `internal/stats`) is
> exercised by unit/integration tests against synthetic end-of-match state.

---

## Collections

### `series` — a set of games (a match series / casual pickup)

Every game belongs to a series; a one-off pickup match auto-creates a 1-game
series. Format logic lives in `internal/series`.

| Field        | Type              | Notes                                                        |
| ------------ | ----------------- | ----------------------------------------------------------- |
| `format`     | select            | `single` \| `exact-n` \| `best-of-n` \| `first-to-x`        |
| `target_n`   | number (int)      | target for the format (e.g. best-of-**3**)                  |
| `category`   | select            | `casual` \| `competitive` \| `tournament` \| `custom`       |
| `started_at` | date              |                                                             |
| `ended_at`   | date              | stamped when the format's termination condition is met      |
| `created`    | autodate          |                                                             |

### `games` — one match (**the match record**)

| Field               | Type          | Notes                                                                    |
| ------------------- | ------------- | ------------------------------------------------------------------------ |
| `series`            | relation      | → `series` (required)                                                     |
| `container`         | text          | provisioning instance name the match ran on                              |
| `host_machine_name` | text          | Xbox console name of the local (hosting) machine                         |
| `map`               | text          | e.g. `Blood Gulch` (presentable)                                         |
| `gametype`          | text          | e.g. `ctf`, `slayer` — **the leaderboard/aggregation key**               |
| `variant_name`      | text          | full variant label, e.g. `MLG Tournament v7`                             |
| `started_at`        | date          | may be zero (see projection note)                                        |
| `ended_at`          | date          | match-end wall time                                                      |
| `winner_team`       | number (int)  | winning team; see the **winner caveat** below                            |
| `is_team_game`      | bool          | whether the gametype scores by team                                      |
| `score_limit`       | number (int)  | configured score/round limit (0 = none)                                  |
| `team_scores`       | json          | `[{"team":0,"score":3},{"team":1,"score":1}]` — **use this, not parsing** |
| `score_summary`     | text          | compact human string, e.g. `"3 — 1"` (UI convenience)                    |
| `dedup_key`         | text          | idempotency key (partial-unique); empty for manual writes                |
| `snapshot_blob`     | json          | optional trimmed cache snapshot for replay/debug                         |
| `created`           | autodate      | insertion time (**sort key for "recent"**)                              |

**Winner caveat:** an unrecorded winner (FFA / tie) reads back as `winner_team = 0`,
indistinguishable from "team 0 won" (PocketBase stores an unset number as 0).
When the distinction matters, check `is_team_game` + `team_scores`. Same known
v1 limitation as the series/stats projections.

### `game_players` — one player's line in a match

| Field           | Type          | Notes                                                    |
| --------------- | ------------- | -------------------------------------------------------- |
| `game`          | relation      | → `games` (required)                                     |
| `gamertag`      | text          | raw string from guest memory (presentable)               |
| `team`          | number (int)  |                                                          |
| `kills`         | number (int)  |                                                          |
| `deaths`        | number (int)  |                                                          |
| `assists`       | number (int)  |                                                          |
| `score`         | number (int)  | per-player gametype score                                |
| `ctf_score`     | number (int)  | objective — flag captures (0 outside CTF)                |
| `team_kills`    | number (int)  | betrayals                                                |
| `suicides`      | number (int)  |                                                          |
| `kill_streak`   | number (int)  | best streak                                              |
| `multikill`     | number (int)  | best multikill                                           |
| `shots_fired`   | number (int)  | for accuracy = `shots_hit / shots_fired`                 |
| `shots_hit`     | number (int)  |                                                          |
| `time_alive_ms` | number (int)  |                                                          |
| `weapon_loadout`| json          | reserved (currently unset)                               |
| `created`       | autodate      |                                                          |

Objective/detail counters are `0` for gametypes that don't populate a given one.

### `ratings` — per-(gamertag, gametype) Elo

Maintained by the game-end chain; the leaderboard reads it.

| Field      | Type          | Notes                              |
| ---------- | ------------- | ---------------------------------- |
| `gamertag` | text          |                                    |
| `gametype` | text          | leaderboard key                    |
| `rating`   | number        | Elo (default 1000)                 |
| `games`    | number (int)  | games played at this gametype      |
| unique idx | —             | `(gamertag, gametype)`             |

### `game_events` — per-tick event firehose (context, not stats)

Instance-keyed event log; the game-end path stamps each in-window event with its
`game` id. Not needed for `/stats` — listed for completeness.

---

## Read helpers (Go)

Prefer these over hand-rolled queries so the Discord surface and the web UI
share one projection.

### `internal/stats` — matches, aggregates, leaderboard

```go
// Recent match history, newest first, each with its per-player breakdown.
stats.RecentMatches(app, limit int) ([]stats.Match, error)

// One match by games-row id, players included.
stats.MatchByID(app, id string) (*stats.Match, error)

// A player's aggregate stats (roll a gamertag's — or a whole user's — lines).
stats.PlayerGamesForGamertag(app, gamertag string) ([]stats.PlayerGame, error)
stats.PlayerGamesForGamertags(app, gamertags []string) ([]stats.PlayerGame, error)
stats.Roll(lines) stats.Totals                 // Totals.KD() / .KDA() / .WinRate()
stats.RollByGametype(lines) map[string]Totals  // per-gametype split

// Leaderboard: ranked TopN for a gametype (reads `ratings`).
stats.Leaderboard(app, gametype string, limit int) ([]rating.Entry, error)
```

`stats.Match` / `stats.MatchPlayer` mirror the schema above (incl. `TeamScores`
and the objective counters). `stats.Totals` derives `KD`, `KDA`, `WinRate`.

### `internal/rating` — pure leaderboard math

`rating.Rank`, `rating.TopN`, `rating.RankOf(entries, gamertag)` (1-based rank).
`stats.Leaderboard` already applies `TopN`; use `RankOf` for a `/rank` command.

### Existing Discord commands (reference implementations)

`internal/disgo/commands/` already ships `/recent`, `/stats`, `/leaderboard`,
`/rank`, reading exactly these helpers — extend/mirror them rather than
re-querying.

---

## Note for the Discord task: why `games`, not `matches`

The persistence backbone this task set out to build already existed on `main` as
the `games`/`game_players` stack (M13–M18), wired to match-end, and already read
by the Discord commands + web stats UI. Rather than fork a duplicate
`matches`/`match_players` collection (two sources of truth, a second write at
match-end, and a break for every existing reader), the stats-persistence work
**hardened the existing stack**: added the idempotency guard, the structured
`team_scores`, and the per-player objective counters the scraper already read but
dropped, plus the `RecentMatches` / `Leaderboard` read helpers. So: build
`/stats` against `games` + `game_players` as documented here.
