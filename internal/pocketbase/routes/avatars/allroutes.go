// Package avatars exposes /api/public/avatars/* — the ANONYMOUS gamertag →
// cached-profile-avatar resolver the M29 screen overlay's nameplates use.
//
// Why anonymous: the overlay is an OBS browser source authenticated only by a
// scoped WS overlay token (M10) — it has no PB session, so a rule-gated
// collection read can't serve it. The avatar itself is non-sensitive cosmetic
// art (an emblem / monogram, no PII), the gamertags.avatar file field is
// deliberately not Protected, and this route exposes exactly one narrow
// lookup: sanitized tag → 302 to the file. It never lists records and never
// returns other fields.
package avatars

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Group is the router group for /api/public/avatars. No auth middleware — see
// the package doc for why this surface is public.
var Group *router.RouterGroup[*core.RequestEvent]

var registry []func()

func register(fn func()) { registry = append(registry, fn) }

// RegisterAll creates the group and registers all handlers.
func RegisterAll(se *core.ServeEvent) {
	Group = se.Router.Group("/api/public/avatars")
	for _, fn := range registry {
		fn()
	}
}
