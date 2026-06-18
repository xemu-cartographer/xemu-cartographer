//go:build dev

package seed

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Stewball32/xemu-cartographer/internal/roles"
)

// seedFiles lists the candidate seed files in priority order. The first one that
// exists (relative to the process working directory — the repo root under
// `task dev`) is loaded. seed.local.json is gitignored for personal overrides;
// seed.example.json is the committed default.
var seedFiles = []string{"seed.local.json", "seed.example.json"}

// seedAdminEmails lists the seeded users that should hold the admin role.
//
// Roles are created by Go schema code (schema.seedBaselineRoles) with
// PocketBase-generated ids, so they can't be referenced from the static JSON
// via a fixed relation id. The admin grant therefore lives in Go: after the
// JSON records are created, grantSeedAdmins looks the admin role up by slug and
// grants it through internal/roles.Grant (which also writes the audit_log
// provenance row) — exactly as the pre-JSON seeder did. Keep this list in sync
// with the users seeded in the JSON file.
var seedAdminEmails = []string{"alice@dev.com"}

// block is one entry in the top-level ordered array: a target collection and the
// records to create in it. Block order in the array IS the dependency order —
// list parent collections before the children whose relation fields point at them.
type block struct {
	Collection string           `json:"collection"`
	Records    []map[string]any `json:"records"`
}

// stats accumulates the outcome of a run for the end-of-run summary.
type stats struct {
	created  int
	skipped  int
	failed   int
	failures []string
}

func (s *stats) fail(what string, err error) {
	s.failed++
	s.failures = append(s.failures, fmt.Sprintf("%s: %v", what, err))
	log.Printf("seed: FAIL %s: %v", what, err)
}

// Run seeds the database with dev data. Only compiled with the "dev" build tag
// (production builds get the no-op in stub.go).
//
// Order of operations:
//  1. Ensure the superuser from PB_SUPERUSER_EMAIL / PB_SUPERUSER_PASSWORD.
//     The superuser stays on env vars and is never read from the JSON.
//  2. Load the seed JSON (seed.local.json, else seed.example.json) and create its
//     records block by block, in array order.
//  3. Grant the admin role to seedAdminEmails (Go-side because role ids are
//     schema-generated — see seedAdminEmails).
//  4. Restore the record-backed snapshot of live podman state (containers.go).
//
// Idempotent: a record carrying an explicit "id" is skipped when that id already
// exists, so re-running is safe. Records without an "id" are created fresh on
// every run (PocketBase generates the id) — give a record an id if it must be
// referenced or must survive re-seeding without duplicating.
//
// Returns an error if the seed file is unreadable/invalid, or if any record
// failed to save, so the caller can surface a non-zero exit.
func Run(app *pocketbase.PocketBase) error {
	st := &stats{}

	seedSuperuser(app, st)

	if err := seedFromJSON(app, st); err != nil {
		// A file-level problem (missing/unreadable/invalid JSON) is fatal — there
		// is nothing meaningful to summarize.
		return err
	}

	grantSeedAdmins(app, st)

	// Restore the dev-only containers snapshot (separate concern from the JSON
	// record seed — see containers.go). Folded into stats rather than returned
	// so the summary still prints on a snapshot error.
	if err := ensureContainersFromSnapshot(app); err != nil {
		st.fail("containers snapshot", err)
	}

	log.Printf("seed: summary — created=%d skipped=%d failed=%d", st.created, st.skipped, st.failed)
	if st.failed > 0 {
		for _, f := range st.failures {
			log.Printf("seed:   failure: %s", f)
		}
		return fmt.Errorf("seeding finished with %d failure(s)", st.failed)
	}
	return nil
}

// seedSuperuser creates the env-configured superuser if it does not exist yet.
// Missing env vars are not an error — the project may rely on `pocketbase
// superuser upsert` or the install UI instead.
func seedSuperuser(app *pocketbase.PocketBase, st *stats) {
	email := os.Getenv("PB_SUPERUSER_EMAIL")
	password := os.Getenv("PB_SUPERUSER_PASSWORD")
	if email == "" || password == "" {
		return
	}

	label := "_superusers/" + email
	if existing, _ := app.FindAuthRecordByEmail(core.CollectionNameSuperusers, email); existing != nil {
		st.skipped++
		log.Printf("seed: %s exists, skipping", label)
		return
	}

	collection, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		st.fail(label, err)
		return
	}

	record := core.NewRecord(collection)
	record.Set("email", email)
	record.SetPassword(password)
	if err := app.Save(record); err != nil {
		st.fail(label, err)
		return
	}
	st.created++
	log.Printf("seed: %s created", label)
}

// grantSeedAdmins gives the admin role to each seeded user in seedAdminEmails.
// roles.Grant looks the role up by slug, writes the user_roles row plus the
// matching audit_log provenance row, and is idempotent (a duplicate grant is a
// silent no-op), so this is safe to run on every boot.
//
// A listed user that is not present (no seed file, or removed from the JSON) is
// skipped with a notice rather than failed — a genuine record-creation failure
// is already recorded by seedFromJSON, so the exit code stays correct without
// double-counting it here.
func grantSeedAdmins(app *pocketbase.PocketBase, st *stats) {
	for _, email := range seedAdminEmails {
		user, _ := app.FindAuthRecordByEmail("users", email)
		if user == nil {
			log.Printf("seed: admin-grant %s skipped (user not present)", email)
			continue
		}
		if err := roles.Grant(app, user.Id, "admin", nil); err != nil {
			st.fail("admin-grant/"+email, err)
			continue
		}
		log.Printf("seed: admin-grant %s ensured", email)
	}
}

// seedFromJSON loads the seed file and creates every record block by block.
// Per-record problems are recorded in stats and do not abort the run; only a
// file-level problem (unreadable/invalid JSON) returns an error.
func seedFromJSON(app *pocketbase.PocketBase, st *stats) error {
	path, data, err := readSeedFile()
	if err != nil {
		return err
	}
	if data == nil {
		log.Printf("seed: no seed file found (looked for %v) — skipping JSON records", seedFiles)
		return nil
	}
	log.Printf("seed: loading %s", path)

	var blocks []block
	if err := json.Unmarshal(data, &blocks); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}

	for bi, b := range blocks {
		if b.Collection == "" {
			st.fail(fmt.Sprintf("block[%d]", bi), errors.New(`missing "collection" name`))
			continue
		}
		collection, err := app.FindCollectionByNameOrId(b.Collection)
		if err != nil {
			// The whole block is unusable — count each record so the summary
			// reflects the true number of records left unseeded.
			for ri := range b.Records {
				st.fail(fmt.Sprintf("%s[%d]", b.Collection, ri), fmt.Errorf("collection not found: %w", err))
			}
			continue
		}
		for ri, rec := range b.Records {
			seedRecord(app, collection, rec, ri, st)
		}
	}
	return nil
}

// seedRecord creates one record. If it carries an explicit "id" that already
// exists, it is skipped. Auth-collection passwords go through SetPassword; every
// other field (including a custom "id") is applied verbatim via record.Set.
func seedRecord(app *pocketbase.PocketBase, collection *core.Collection, rec map[string]any, idx int, st *stats) {
	label := fmt.Sprintf("%s[%d]", collection.Name, idx)

	if id, _ := rec["id"].(string); id != "" {
		label = collection.Name + "/" + id
		exists, err := recordExists(app, collection, id)
		if err != nil {
			st.fail(label, err)
			return
		}
		if exists {
			st.skipped++
			log.Printf("seed: %s exists, skipping", label)
			return
		}
	}

	record := core.NewRecord(collection)
	for key, val := range rec {
		if key == "password" && collection.IsAuth() {
			pw, ok := val.(string)
			if !ok {
				st.fail(label, errors.New(`"password" must be a string`))
				return
			}
			record.SetPassword(pw)
			continue
		}
		record.Set(key, val)
	}

	if err := app.Save(record); err != nil {
		st.fail(label, err)
		return
	}
	st.created++
	log.Printf("seed: %s created", label)
}

// recordExists reports whether a record with the given id already exists,
// distinguishing a genuine "not found" (sql.ErrNoRows) from a real query error
// so a transient failure is never mistaken for "safe to create".
func recordExists(app *pocketbase.PocketBase, collection *core.Collection, id string) (bool, error) {
	_, err := app.FindRecordById(collection, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, err
}

// readSeedFile returns the name and contents of the first existing seed file.
// When no candidate exists it returns ("", nil, nil); a read error other than
// not-exist is returned as an error.
func readSeedFile() (string, []byte, error) {
	for _, name := range seedFiles {
		data, err := os.ReadFile(name)
		if err == nil {
			return name, data, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return name, nil, fmt.Errorf("read %s: %w", name, err)
		}
	}
	return "", nil, nil
}
