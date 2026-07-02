package emblem

import (
	"strings"
	"testing"
)

// The real extracted masks committed under sveltekit/static/emblems — the same
// files the frontend compositor references, so the test exercises the actual
// production assets rather than fixtures.
const masksDir = "../../sveltekit/static/emblems"

func TestRenderEmblemSVGInlinesMasks(t *testing.T) {
	svg, err := RenderEmblemSVG(masksDir, Spec{
		Foreground:     12, // Jolly Roger
		Background:     0,  // solid
		ArmorPrimary:   10, // Cobalt
		ArmorSecondary: 11, // Blue
		EmblemPrimary:  2,  // Red
		EmblemSecond:   0,  // White
	})
	if err != nil {
		t.Fatalf("RenderEmblemSVG: %v", err)
	}
	s := string(svg)

	// Self-contained: three masks inlined (bg _p, fg _s, fg _p), no external refs.
	if got := strings.Count(s, "data:image/png;base64,"); got != 3 {
		t.Errorf("inlined masks = %d, want 3", got)
	}
	if strings.Contains(s, "/emblems/") {
		t.Error("external mask URL leaked into standalone SVG")
	}

	// Colour wiring: plate base = armor secondary, plate overlay = armor
	// primary, symbol = emblem primary/secondary.
	for _, hex := range []string{"#0070e5", "#003fb7", "#ea1f2f", "#f0eeeb"} {
		if !strings.Contains(s, hex) {
			t.Errorf("missing colour %s", hex)
		}
	}

	// The foreground sprite-rect registration (100/38 scaling of the 64px
	// texture) mirrors the frontend: width = 64 * 100/38 = 168.421.
	if !strings.Contains(s, `width="168.421"`) {
		t.Error("foreground sprite rect not mapped (want width=168.421)")
	}

	// The inset composition: symbol scaled to 0.78, offset (100-78)/2 = 11.
	if !strings.Contains(s, `transform="translate(11,11) scale(0.78)"`) {
		t.Error("foreground inset transform missing")
	}
}

func TestRenderEmblemSVGRangeFallbacks(t *testing.T) {
	// Out-of-range indices degrade like the frontend: solid plate + circle.
	svg, err := RenderEmblemSVG(masksDir, Spec{Foreground: 99, Background: -1})
	if err != nil {
		t.Fatalf("RenderEmblemSVG: %v", err)
	}
	s := string(svg)
	if !strings.Contains(s, "<circle") {
		t.Error("out-of-range foreground should fall back to a circle")
	}
	if strings.Contains(s, "data:image/png") {
		t.Error("fallbacks should not inline any mask")
	}
}

func TestRenderEmblemSVGMissingMasksErrors(t *testing.T) {
	if _, err := RenderEmblemSVG(t.TempDir(), Spec{}); err == nil {
		t.Fatal("expected error for missing masks dir")
	}
}

func TestRenderMonogramSVG(t *testing.T) {
	svg := string(RenderMonogramSVG("stewball", "#1a1a1d")) // CE Black
	if !strings.Contains(svg, ">S</text>") {
		t.Errorf("monogram letter missing/wrong: %s", svg)
	}
	if !strings.Contains(svg, `fill="#f5f7fa"`) {
		t.Error("dark plate should get light text")
	}

	// Bright plate flips to dark text; empty gamertag falls back to '?'.
	bright := string(RenderMonogramSVG("", "#f3cb00")) // CE Yellow
	if !strings.Contains(bright, ">?</text>") {
		t.Error("empty gamertag should monogram '?'")
	}
	if !strings.Contains(bright, `fill="#10141c"`) {
		t.Error("bright plate should get dark text")
	}

	// XML-hostile initial is escaped.
	esc := string(RenderMonogramSVG("<x>", "#1a1a1d"))
	if strings.Contains(esc, "><</text>") || !strings.Contains(esc, "&lt;") {
		t.Error("initial not XML-escaped")
	}
}

func TestColorHexClamps(t *testing.T) {
	if ColorHex(CEColors, 2) != "#ea1f2f" {
		t.Error("CE Red mismatch")
	}
	if ColorHex(CEColors, 20) != ColorHex(CEColors, 2) {
		t.Error("wrap failed")
	}
	if ColorHex(CEColors, -1) != CEColors[17].Hex {
		t.Error("negative wrap failed")
	}
	if ColorHex(nil, 3) == "" {
		t.Error("empty palette must still return a colour")
	}
}
