package hooks

import (
	"fmt"
	"os"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Stewball32/xemu-cartographer/internal/emblem"
)

func init() {
	register(registerGamertagAvatarHook)
}

// registerGamertagAvatarHook keeps the M29 cached profile avatar
// (gamertags.avatar) in sync with the owner's appearance — render-on-CHANGE,
// so viewer surfaces (the screen-overlay nameplates) fetch a static image from
// PocketBase instead of re-rendering appearance bytes client-side every tick.
//
// Renders, in preference order:
//  1. the H2 emblem (appearance carries emblem bytes) — a standalone SVG with
//     the extracted masks inlined, pixel-parity with the editor preview;
//  2. a monogram plate — CE armor colour (or H2 armor primary when only an
//     emblem-less H2 profile exists) + the tag's initial;
//  3. nothing (no profiles) — the field stays empty and viewers fall back to
//     their generic client-side placeholder.
//
// Triggers:
//   - gamertags create — attach in place, same save transaction (attachBundle
//     pattern);
//   - gamertags update — re-attach only when `tag` changed (the monogram
//     letter depends on it; guards the profile-refresh saves below from
//     re-rendering a second time);
//   - ce_profiles / h2_profiles create/update SUCCESS — re-render every
//     gamertag row the user owns (appearance changed).
//
// The avatar is cosmetic: a render failure (missing mask assets, no gamertag)
// must NEVER fail the triggering save — it logs and moves on.
func registerGamertagAvatarHook(app *pocketbase.PocketBase) {
	app.OnRecordCreate("gamertags").BindFunc(gamertagAvatarOnCreate)
	app.OnRecordUpdate("gamertags").BindFunc(gamertagAvatarOnUpdate)
	for _, col := range []string{"ce_profiles", "h2_profiles"} {
		app.OnRecordAfterCreateSuccess(col).BindFunc(profileAvatarRefresh)
		app.OnRecordAfterUpdateSuccess(col).BindFunc(profileAvatarRefresh)
	}
}

// The three handlers are named (not inline closures) so the integration test
// can bind them to a test app directly — same convention as generateH2Profile.

func gamertagAvatarOnCreate(e *core.RecordEvent) error {
	attachAvatar(e.App, e.Record)
	return e.Next()
}

func gamertagAvatarOnUpdate(e *core.RecordEvent) error {
	if e.Record.Original().GetString("tag") != e.Record.GetString("tag") {
		attachAvatar(e.App, e.Record)
	}
	return e.Next()
}

func profileAvatarRefresh(e *core.RecordEvent) error {
	refreshUserAvatars(e.App, e.Record.GetString("user"))
	return e.Next()
}

// refreshUserAvatars re-renders the avatar onto every gamertag row the user
// owns. Each app.Save fires the gamertags update hook, whose tag-changed guard
// keeps it from double-rendering.
func refreshUserAvatars(app core.App, userID string) {
	if userID == "" {
		return
	}
	rows, err := app.FindRecordsByFilter(
		"gamertags", "user = {:u}", "", 0, 0, dbx.Params{"u": userID},
	)
	if err != nil {
		app.Logger().Warn("avatar refresh: list gamertags", "user", userID, "err", err)
		return
	}
	for _, row := range rows {
		if !attachAvatar(app, row) {
			continue
		}
		if err := app.Save(row); err != nil {
			app.Logger().Warn("avatar refresh: save gamertag", "row", row.Id, "err", err)
		}
	}
}

// attachAvatar renders the row owner's current avatar and sets it on the
// record IN PLACE (no save). Returns false when there is nothing to attach —
// no profiles yet, or the render failed (logged, never fatal).
func attachAvatar(app core.App, row *core.Record) bool {
	svg, ok := renderAvatarForRow(app, row)
	if !ok {
		return false
	}
	f, err := filesystem.NewFileFromBytes(svg, "avatar-"+slugFilename(row.GetString("tag"))+".svg")
	if err != nil {
		app.Logger().Warn("avatar attach: file", "row", row.Id, "err", err)
		return false
	}
	// A single new *filesystem.File replaces the previous upload; PB deletes
	// the orphaned old file on save.
	row.Set("avatar", []*filesystem.File{f})
	return true
}

// renderAvatarForRow resolves the row's owner profiles and renders the best
// available avatar (emblem > monogram > none).
func renderAvatarForRow(app core.App, row *core.Record) ([]byte, bool) {
	userID := row.GetString("user")
	if userID == "" {
		return nil, false
	}

	h2, _ := app.FindFirstRecordByFilter("h2_profiles", "user = {:u}", dbx.Params{"u": userID})
	ce, _ := app.FindFirstRecordByFilter("ce_profiles", "user = {:u}", dbx.Params{"u": userID})
	if h2 == nil && ce == nil {
		return nil, false
	}

	// H2 emblem path — needs the appearance emblem bytes AND the mask assets.
	if h2 != nil {
		var ap map[string]int
		if err := h2.UnmarshalJSONField("appearance", &ap); err != nil {
			ap = nil
		}
		_, hasFG := ap["emblem_foreground"]
		_, hasBG := ap["emblem_background"]
		if hasFG || hasBG {
			if dir := emblemMasksDir(); dir != "" {
				svg, err := emblem.RenderEmblemSVG(dir, emblem.Spec{
					Foreground:     ap["emblem_foreground"],
					Background:     ap["emblem_background"],
					ArmorPrimary:   ap["armor_primary"],
					ArmorSecondary: ap["armor_secondary"],
					EmblemPrimary:  ap["emblem_primary"],
					EmblemSecond:   ap["emblem_secondary"],
				})
				if err == nil {
					return svg, true
				}
				app.Logger().Warn("avatar render: emblem", "row", row.Id, "err", err)
			}
		}
		// Emblem-less (or unrenderable) H2 profile → armor-primary monogram.
		if ce == nil {
			hex := emblem.ColorHex(emblem.H2Colors, ap["armor_primary"])
			return emblem.RenderMonogramSVG(row.GetString("tag"), hex), true
		}
	}

	// CE-only (or H2 emblem unavailable with a CE profile present): the CE
	// armor colour drives the monogram plate.
	var settings struct {
		Color *int `json:"color"`
	}
	if err := ce.UnmarshalJSONField("settings", &settings); err != nil || settings.Color == nil {
		zero := 0
		settings.Color = &zero
	}
	hex := emblem.ColorHex(emblem.CEColors, *settings.Color)
	return emblem.RenderMonogramSVG(row.GetString("tag"), hex), true
}

// emblemMasksDir resolves the extracted emblem-mask root for the server
// process. Priority: EMBLEM_ASSETS_DIR (explicit), the built frontend
// (pb_public — always present in the container image), the repo source tree
// (dev runs from the repo root). Empty string when none exist — the emblem
// render is skipped and the monogram fallback carries the avatar.
func emblemMasksDir() string {
	candidates := []string{
		os.Getenv("EMBLEM_ASSETS_DIR"),
		"pb_public/emblems",
		"sveltekit/static/emblems",
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if st, err := os.Stat(fmt.Sprintf("%s/fg", dir)); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}
