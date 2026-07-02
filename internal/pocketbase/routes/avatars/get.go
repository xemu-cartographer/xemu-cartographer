package avatars

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func init() {
	register(registerGet)
}

// registerGet handles GET /api/public/avatars/{gamertag}: resolve the
// (sanitized, non-blocked) gamertag to its cached avatar file and 302 to the
// plain PB file URL. 404 when the tag is unknown or has no avatar yet — the
// overlay's <img> onerror is the graceful-fallback path, so a miss must be a
// plain error status, not a placeholder image.
//
// Lookup mirrors the M09 roster-matching convention: lowercase+trim the
// incoming name and test it against gamertags.sanitized, skipping blocked
// rows. (user, sanitized) is the unique key — two USERS may own the same tag
// string — so rows WITH an avatar are preferred, then newest; the roster name
// alone can't disambiguate further.
func registerGet() {
	Group.GET("/{gamertag}", func(e *core.RequestEvent) error {
		raw, _ := url.PathUnescape(e.Request.PathValue("gamertag"))
		sanitized := strings.ToLower(strings.TrimSpace(raw))
		if sanitized == "" {
			return e.NotFoundError("no gamertag", nil)
		}

		rows, err := e.App.FindRecordsByFilter(
			"gamertags",
			"sanitized = {:s} && status != 'blocked'",
			"-updated", 8, 0,
			dbx.Params{"s": sanitized},
		)
		if err != nil || len(rows) == 0 {
			return e.NotFoundError("unknown gamertag", err)
		}

		for _, row := range rows {
			filename := row.GetString("avatar")
			if filename == "" {
				continue
			}
			// Cacheable for a minute: OBS reloads re-fetch cheaply, while an
			// appearance edit (which renames the stored file) shows up fast.
			e.Response.Header().Set("Cache-Control", "public, max-age=60")
			return e.Redirect(http.StatusFound,
				fmt.Sprintf("/api/files/gamertags/%s/%s", row.Id, url.PathEscape(filename)))
		}
		return e.NotFoundError("gamertag has no avatar", nil)
	})
}
