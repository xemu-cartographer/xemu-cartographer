// Package emblem renders a gamertag's PROFILE AVATAR as a small, self-contained
// SVG — the cached render-on-change image the M29 screen overlay's nameplates
// pull from PocketBase (gamertags.avatar), instead of re-rendering appearance
// bytes client-side every tick.
//
// Two renders:
//
//   - RenderEmblemSVG — the player's Halo 2 emblem (background plate + inset
//     foreground symbol). The markup is a byte-faithful port of the frontend
//     compositor (sveltekit/src/lib/utils/emblem-art.ts + emblem-foregrounds.ts
//
//   - emblem-backgrounds.ts) so the cached avatar matches the editor's
//     EmblemPreview pixel-for-pixel. The frontend references the grayscale
//     luminance mask PNGs by URL; a standalone SVG file can't (SVG-as-image
//     forbids external resources), so this port INLINES the masks as
//     data:image/png;base64 URIs. Result: one ~10–40 KB .svg that renders
//     anywhere an <img> does, including OBS browser sources.
//
//   - RenderMonogramSVG — the CE-only fallback: an armor-colour plate with the
//     gamertag's initial. CE profiles carry a colour but no emblem, so the
//     monogram is the personalized stand-in.
//
// Pure: no PocketBase, no Svelte — just os.ReadFile on the mask assets. The
// mask directory is resolved by the caller (see hooks/gamertag_avatar.go).
package emblem

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// PaletteColor mirrors the frontend's PaletteColor (emblem.ts).
type PaletteColor struct {
	Name string
	Hex  string
}

// H2Colors is e_player_color (18) — the Halo 2 armor/emblem palette in enum
// order. Ported from sveltekit/src/lib/utils/emblem.ts H2_COLORS; keep in sync.
var H2Colors = []PaletteColor{
	{"White", "#f0eeeb"}, {"Steel", "#69737d"}, {"Red", "#ea1f2f"},
	{"Orange", "#f87300"}, {"Gold", "#e3ae28"}, {"Olive", "#757628"},
	{"Green", "#00a327"}, {"Sage", "#7a9a69"}, {"Cyan", "#1ad1d1"},
	{"Teal", "#00918b"}, {"Cobalt", "#003fb7"}, {"Blue", "#0070e5"},
	{"Violet", "#6b2ae3"}, {"Purple", "#7a31ca"}, {"Pink", "#fe8dc5"},
	{"Crimson", "#ae002b"}, {"Brown", "#6d3714"}, {"Tan", "#ccb48c"},
}

// CEColors is the Halo: CE armor palette (18) in blam.sav enum order. Ported
// from sveltekit/src/lib/utils/emblem.ts CE_COLORS; keep in sync.
var CEColors = []PaletteColor{
	{"White", "#f0eeeb"}, {"Black", "#1a1a1d"}, {"Red", "#ea1f2f"},
	{"Blue", "#0070e5"}, {"Gray", "#84868c"}, {"Yellow", "#f3cb00"},
	{"Green", "#00a327"}, {"Pink", "#fe8dc5"}, {"Purple", "#7a31ca"},
	{"Cyan", "#1ad1d1"}, {"Cobalt", "#003fb7"}, {"Orange", "#f87300"},
	{"Teal", "#00918b"}, {"Sage", "#7a9a69"}, {"Brown", "#6d3714"},
	{"Tan", "#ccb48c"}, {"Maroon", "#850e2c"}, {"Salmon", "#eb827b"},
}

// ColorHex returns the palette hex for an index, clamped defensively (mirrors
// the frontend's colorHex, which never faults on a bad byte).
func ColorHex(palette []PaletteColor, index int) string {
	if len(palette) == 0 {
		return "#9aa4b2"
	}
	i := ((index % len(palette)) + len(palette)) % len(palette)
	return palette[i].Hex
}

const (
	foregroundCount = 64
	backgroundCount = 32

	// fgInset mirrors EMBLEM_FG_INSET — the fraction of the emblem cell the
	// foreground symbol spans, centred over the background plate.
	fgInset = 0.78
)

// fgSpriteRect mirrors FG_SPRITE_RECT: the foreground masks are 64x64 padded
// textures whose art fills only the top-left (0,0)..(38,38) sprite rect; the
// compositor maps THAT rect onto the 0..100 cell to centre the symbol.
var fgSpriteRect = srcRect{x: 0, y: 0, w: 38, h: 38, texW: 64, texH: 64}

type srcRect struct{ x, y, w, h, texW, texH float64 }

// Spec is one avatar's emblem parameters — the H2 appearance bytes that drive
// the render, already decoded to ints (see hooks/gamertag_avatar.go).
type Spec struct {
	Foreground     int // e_emblem_foreground 0..63
	Background     int // e_emblem_background 0..31
	ArmorPrimary   int // e_player_color 0..17 (plate primary)
	ArmorSecondary int // e_player_color 0..17 (plate base)
	EmblemPrimary  int // e_player_color 0..17 (symbol primary)
	EmblemSecond   int // e_player_color 0..17 (symbol secondary)
}

// round3 mirrors the frontend's Number(v.toFixed(3)) so the generated markup's
// coordinates match the client compositor's output exactly.
func round3(v float64) string {
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

// inlineMask reads a grayscale mask PNG and returns it as a data URI usable as
// an SVG <image> href inside a standalone file.
func inlineMask(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("emblem mask %s: %w", filepath.Base(path), err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b), nil
}

// maskTag ports emblem-art.ts maskTag: a luminance <mask> whose <image> either
// stretches the whole texture over the 0..100 cell, or (with src) scales so the
// sprite rect lands on 0..100 and the power-of-two padding clips away.
func maskTag(id, href string, src *srcRect) string {
	var image string
	if src != nil {
		sx := 100 / src.w
		sy := 100 / src.h
		image = fmt.Sprintf(
			`<image href="%s" x="%s" y="%s" width="%s" height="%s" preserveAspectRatio="none"/>`,
			href, round3(-src.x*sx), round3(-src.y*sy), round3(src.texW*sx), round3(src.texH*sy),
		)
	} else {
		image = fmt.Sprintf(`<image href="%s" x="0" y="0" width="100" height="100" preserveAspectRatio="none"/>`, href)
	}
	return fmt.Sprintf(`<mask id="%s" maskUnits="userSpaceOnUse" x="0" y="0" width="100" height="100">%s</mask>`, id, image)
}

func fillRect(color, mask string) string {
	if mask == "" {
		return fmt.Sprintf(`<rect x="0" y="0" width="100" height="100" fill="%s"/>`, color)
	}
	return fmt.Sprintf(`<rect x="0" y="0" width="100" height="100" fill="%s" mask="url(#%s)"/>`, color, mask)
}

// backgroundInner ports backgroundSvg + plate(): an opaque plate — solid
// secondary armor fill, primary armor overlaid through the coverage mask.
func backgroundInner(masksDir string, index int, a, b string) (string, error) {
	if index < 0 || index >= backgroundCount {
		return fillRect(a, ""), nil
	}
	href, err := inlineMask(filepath.Join(masksDir, "bg", fmt.Sprintf("%02d_p.png", index)))
	if err != nil {
		return "", err
	}
	return fillRect(b, "") + maskTag("ab-p", href, nil) + fillRect(a, "ab-p"), nil
}

// foregroundInner ports foregroundSvg + two(): the transparent two-tone symbol
// — secondary colour through the _s mask, primary through the _p mask, both
// registered via the shared sprite rect.
func foregroundInner(masksDir string, index int, fg, fg2 string) (string, error) {
	if index < 0 || index >= foregroundCount {
		return fmt.Sprintf(`<circle cx="50" cy="50" r="26" fill="%s"/>`, fg), nil
	}
	pHref, err := inlineMask(filepath.Join(masksDir, "fg", fmt.Sprintf("%02d_p.png", index)))
	if err != nil {
		return "", err
	}
	sHref, err := inlineMask(filepath.Join(masksDir, "fg", fmt.Sprintf("%02d_s.png", index)))
	if err != nil {
		return "", err
	}
	return maskTag("af-s", sHref, &fgSpriteRect) +
		maskTag("af-p", pHref, &fgSpriteRect) +
		fillRect(fg2, "af-s") +
		fillRect(fg, "af-p"), nil
}

// RenderEmblemSVG composes the full emblem — plate in the two ARMOR colours,
// symbol inset in the two EMBLEM colours (the in-game composition) — as a
// standalone SVG with the masks inlined. masksDir is the extracted-mask root
// (contains fg/ and bg/); an unreadable mask returns an error so the caller
// can degrade rather than cache a broken avatar.
func RenderEmblemSVG(masksDir string, s Spec) ([]byte, error) {
	armorA := ColorHex(H2Colors, s.ArmorPrimary)
	armorB := ColorHex(H2Colors, s.ArmorSecondary)
	emblemA := ColorHex(H2Colors, s.EmblemPrimary)
	emblemB := ColorHex(H2Colors, s.EmblemSecond)

	bg, err := backgroundInner(masksDir, s.Background, armorA, armorB)
	if err != nil {
		return nil, err
	}
	fg, err := foregroundInner(masksDir, s.Foreground, emblemA, emblemB)
	if err != nil {
		return nil, err
	}

	// Inset mirrors EmblemPreview: translate + scale the symbol over the plate.
	off := round3((100 - 100*fgInset) / 2)
	inner := bg + fmt.Sprintf(`<g transform="translate(%s,%s) scale(%s)">%s</g>`, off, off, round3(fgInset), fg)

	svg := fmt.Sprintf(
		`<svg viewBox="0 0 100 100" width="128" height="128" preserveAspectRatio="xMidYMid meet" xmlns="http://www.w3.org/2000/svg">%s</svg>`,
		inner,
	)
	return []byte(svg), nil
}

// RenderMonogramSVG renders the CE-only fallback avatar: an armor-colour plate
// with the gamertag's first letter. Text colour flips dark/light on the plate's
// relative luminance so Yellow/White plates stay legible.
func RenderMonogramSVG(gamertag, plateHex string) []byte {
	letter := "?"
	for _, r := range strings.TrimSpace(gamertag) {
		letter = string(unicode.ToUpper(r))
		break
	}
	// XML-escape the two injected strings (letter can be any rune; hex is ours
	// but escape anyway for symmetry).
	letter = xmlEscape(letter)

	text := "#f5f7fa"
	if luminance(plateHex) > 150 {
		text = "#10141c"
	}
	svg := fmt.Sprintf(
		`<svg viewBox="0 0 100 100" width="128" height="128" xmlns="http://www.w3.org/2000/svg">`+
			`<rect x="0" y="0" width="100" height="100" fill="%s"/>`+
			`<text x="50" y="50" text-anchor="middle" dominant-baseline="central" `+
			`font-family="system-ui, 'Segoe UI', sans-serif" font-size="58" font-weight="700" fill="%s">%s</text>`+
			`</svg>`,
		plateHex, text, letter,
	)
	return []byte(svg)
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

// luminance is the quick perceptual brightness (0..255) of a #rrggbb hex —
// enough to pick a legible monogram text colour, not colour science.
func luminance(hex string) float64 {
	h := strings.TrimPrefix(hex, "#")
	if len(h) != 6 {
		return 0
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0
	}
	r := float64((v >> 16) & 0xff)
	g := float64((v >> 8) & 0xff)
	b := float64(v & 0xff)
	return 0.299*r + 0.587*g + 0.114*b
}
