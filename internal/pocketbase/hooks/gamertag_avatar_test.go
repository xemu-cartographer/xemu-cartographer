package hooks

import (
	"io"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

// Integration test for the M29 cached-avatar path: profile appearance changes
// must land a rendered avatar FILE on the owner's gamertag rows, in the same
// app, readable back through the PB filesystem. Reuses the profile-collection
// bootstrap from save_artifact_test.go.

func ensureGamertagsCollection(t *testing.T, app core.App) {
	t.Helper()
	if _, err := app.FindCollectionByNameOrId("gamertags"); err == nil {
		return
	}
	usersCol, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatalf("users collection: %v", err)
	}
	c := core.NewBaseCollection("gamertags")
	c.Fields.Add(
		&core.RelationField{Name: "user", Required: true, CollectionId: usersCol.Id, MaxSelect: 1},
		&core.TextField{Name: "tag", Required: true, Max: 12},
		&core.TextField{Name: "sanitized", Max: 12},
		&core.SelectField{Name: "status", Values: []string{"approved", "allowed", "pending", "blocked"}},
		&core.FileField{Name: "avatar", MaxSelect: 1, MaxSize: 512 << 10,
			MimeTypes: []string{"image/svg+xml", "image/png", "image/webp"}},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	if err := app.Save(c); err != nil {
		t.Fatalf("save gamertags: %v", err)
	}
}

func bindAvatarHooks(app core.App) {
	app.OnRecordCreate("gamertags").BindFunc(gamertagAvatarOnCreate)
	app.OnRecordUpdate("gamertags").BindFunc(gamertagAvatarOnUpdate)
	for _, col := range []string{"ce_profiles", "h2_profiles"} {
		app.OnRecordAfterCreateSuccess(col).BindFunc(profileAvatarRefresh)
		app.OnRecordAfterUpdateSuccess(col).BindFunc(profileAvatarRefresh)
	}
}

func makeGamertag(t *testing.T, app core.App, user *core.Record, tag string) *core.Record {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("gamertags")
	if err != nil {
		t.Fatalf("gamertags: %v", err)
	}
	g := core.NewRecord(col)
	g.Set("user", user.Id)
	g.Set("tag", tag)
	g.Set("sanitized", strings.ToLower(strings.TrimSpace(tag)))
	g.Set("status", "allowed")
	if err := app.Save(g); err != nil {
		t.Fatalf("save gamertag: %v", err)
	}
	return g
}

// readAvatar re-fetches the gamertag row and reads its avatar file back.
func readAvatar(t *testing.T, app core.App, rowID string) (string, string) {
	t.Helper()
	row, err := app.FindRecordById("gamertags", rowID)
	if err != nil {
		t.Fatalf("refetch gamertag: %v", err)
	}
	filename := row.GetString("avatar")
	if filename == "" {
		t.Fatal("avatar is empty — the hook did not attach a file")
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		t.Fatalf("NewFilesystem: %v", err)
	}
	defer fsys.Close()
	r, err := fsys.GetReader(row.BaseFilesPath() + "/" + filename)
	if err != nil {
		t.Fatalf("GetReader: %v", err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read avatar: %v", err)
	}
	return string(data), filename
}

func TestGamertagAvatarRenderOnChange(t *testing.T) {
	t.Setenv("EMBLEM_ASSETS_DIR", "../../../sveltekit/static/emblems")

	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureProfileCollections(t, app)
	ensureGamertagsCollection(t, app)
	bindAvatarHooks(app)

	user := makeUser(t, app, "CARTOG")
	tag := makeGamertag(t, app, user, "CARTOG")

	// No profiles yet → no avatar (viewers use their generic fallback).
	if got := tag.GetString("avatar"); got != "" {
		t.Fatalf("avatar before any profile = %q, want empty", got)
	}

	// An H2 profile with emblem bytes lands the emblem SVG on the tag row.
	h2col, _ := app.FindCollectionByNameOrId("h2_profiles")
	h2 := core.NewRecord(h2col)
	h2.Set("user", user.Id)
	h2.Set("appearance", map[string]int{
		"armor_primary": 10, "armor_secondary": 11,
		"emblem_primary": 2, "emblem_secondary": 0,
		"emblem_foreground": 12, "emblem_background": 0,
	})
	if err := app.Save(h2); err != nil {
		t.Fatalf("save h2 profile: %v", err)
	}
	svg, filename := readAvatar(t, app, tag.Id)
	if !strings.Contains(svg, "data:image/png;base64,") {
		t.Error("emblem avatar should inline masks")
	}
	if !strings.Contains(svg, "#003fb7") { // Cobalt armor primary
		t.Error("emblem avatar missing armor colour")
	}
	// PB normalizes stored filenames (dashes → underscores + random suffix).
	if !strings.HasPrefix(filename, "avatar_cartog") || !strings.HasSuffix(filename, ".svg") {
		t.Errorf("unexpected avatar filename %q", filename)
	}

	// Editing the appearance re-renders (new colour shows up).
	h2.Set("appearance", map[string]int{
		"armor_primary": 2, "armor_secondary": 11,
		"emblem_primary": 2, "emblem_secondary": 0,
		"emblem_foreground": 12, "emblem_background": 0,
	})
	if err := app.Save(h2); err != nil {
		t.Fatalf("update h2 profile: %v", err)
	}
	svg, _ = readAvatar(t, app, tag.Id)
	if !strings.Contains(svg, "#ea1f2f") { // Red armor primary now
		t.Error("appearance edit did not re-render the avatar")
	}
}

func TestGamertagAvatarCEMonogramFallback(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("NewTestApp: %v", err)
	}
	t.Cleanup(app.Cleanup)
	ensureProfileCollections(t, app)
	ensureGamertagsCollection(t, app)
	bindAvatarHooks(app)

	// Distinct email — makeUser pins one.
	usersCol, _ := app.FindCollectionByNameOrId("users")
	user := core.NewRecord(usersCol)
	user.Set("email", "ce-only@dev.local")
	user.Set("password", "password1234")
	user.Set("gamertag", "Stewie")
	if err := app.Save(user); err != nil {
		t.Fatalf("save user: %v", err)
	}
	tag := makeGamertag(t, app, user, "Stewie")

	// CE-only profile → monogram in the CE armor colour with the tag initial.
	cecol, _ := app.FindCollectionByNameOrId("ce_profiles")
	ce := core.NewRecord(cecol)
	ce.Set("user", user.Id)
	ce.Set("settings", map[string]int{"color": 5}) // CE Yellow
	if err := app.Save(ce); err != nil {
		t.Fatalf("save ce profile: %v", err)
	}
	svg, _ := readAvatar(t, app, tag.Id)
	if !strings.Contains(svg, ">S</text>") {
		t.Error("monogram initial missing")
	}
	if !strings.Contains(svg, "#f3cb00") {
		t.Error("monogram missing CE armor colour")
	}
	if strings.Contains(svg, "data:image/png") {
		t.Error("CE monogram should not inline emblem masks")
	}

	// Renaming the tag re-renders (initial + filename follow the new tag).
	tag.Set("tag", "Gravemind")
	tag.Set("sanitized", "gravemind")
	if err := app.Save(tag); err != nil {
		t.Fatalf("rename tag: %v", err)
	}
	svg, filename := readAvatar(t, app, tag.Id)
	if !strings.Contains(svg, ">G</text>") {
		t.Error("rename did not re-render the monogram initial")
	}
	if !strings.HasPrefix(filename, "avatar_gravemind") {
		t.Errorf("rename did not refresh the filename: %q", filename)
	}
}
