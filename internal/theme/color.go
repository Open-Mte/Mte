package theme

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
)

func rgbaBytes(r, g, b, a uint8) s.Color {
	if a == 255 {
		return s.RGB(r, g, b)
	}
	return s.RGBA(r, g, b, float32(a)/255.0)
}

// ParseColor parses #RGB, #RGBA, #RRGGBB, or #RRGGBBAA hex strings.
func ParseColor(raw string) (s.Color, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return s.Color{}, nil
	}
	if !strings.HasPrefix(raw, "#") {
		return s.Color{}, fmt.Errorf("invalid color %q: must start with #", raw)
	}
	c, err := s.ParseHex(raw)
	if err != nil {
		return s.Color{}, fmt.Errorf("invalid color %q: %w", raw, err)
	}
	return c, nil
}

func mustHex(raw string) s.Color {
	c, err := ParseColor(raw)
	if err != nil {
		panic(err)
	}
	return c
}

// relativeLuminance computes WCAG 2.1 relative luminance in [0, 1].
func relativeLuminance(c s.Color) float64 {
	lin := func(v uint8) float64 {
		x := float64(v) / 255.0
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// contrastText returns white or near-black for legible text over bg.
func contrastText(bg s.Color) s.Color {
	if relativeLuminance(bg) > 0.36 {
		return s.RGB(0x1f, 0x1f, 0x1f)
	}
	return s.RGB(0xff, 0xff, 0xff)
}

// rgbToHSL converts an sRGB color into HSL with h in [0, 360), s and l in [0, 1].
func rgbToHSL(c s.Color) (h, sat, l float64) {
	r := float64(c.R) / 255.0
	g := float64(c.G) / 255.0
	b := float64(c.B) / 255.0
	maxV := math.Max(r, math.Max(g, b))
	minV := math.Min(r, math.Min(g, b))
	l = (maxV + minV) / 2.0
	d := maxV - minV
	if d == 0 {
		return 0, 0, l
	}
	if l > 0.5 {
		sat = d / (2.0 - maxV - minV)
	} else {
		sat = d / (maxV + minV)
	}
	switch maxV {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	case b:
		h = (r-g)/d + 4
	}
	h *= 60
	return h, sat, l
}

func hslToRGB(h, sat, l float64, a uint8) s.Color {
	l = math.Max(0, math.Min(1, l))
	sat = math.Max(0, math.Min(1, sat))
	clampU8 := func(v float64) uint8 {
		return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255))
	}
	if sat == 0 {
		v := clampU8(l)
		return rgbaBytes(v, v, v, a)
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + sat)
	} else {
		q = l + sat - l*sat
	}
	p := 2*l - q
	hue2rgb := func(t float64) float64 {
		for t < 0 {
			t++
		}
		for t > 1 {
			t--
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6
		default:
			return p
		}
	}
	hk := h / 360.0
	return rgbaBytes(
		clampU8(hue2rgb(hk+1.0/3.0)),
		clampU8(hue2rgb(hk)),
		clampU8(hue2rgb(hk-1.0/3.0)),
		a,
	)
}

// hslLighten increases relative HSL lightness by factor, matching VS Code's
// Color.lighten(factor): L' = L + L * factor. Very dark bases (near black) use
// a small floor so lightening still produces a visible step.
func hslLighten(c s.Color, factor float64) s.Color {
	h, sat, l := rgbToHSL(c)
	base := math.Max(l, 0.06)
	return hslToRGB(h, sat, l+base*factor, c.A)
}

// hslDarken decreases relative HSL lightness by factor, matching VS Code's
// Color.darken(factor): L' = L - L * factor.
func hslDarken(c s.Color, factor float64) s.Color {
	h, sat, l := rgbToHSL(c)
	return hslToRGB(h, sat, l-l*factor, c.A)
}

// lighten mixes c toward white by t in [0, 1].
func lighten(c s.Color, t float32) s.Color {
	return c.Mix(s.RGB(0xff, 0xff, 0xff), t)
}

// darken mixes c toward black by t in [0, 1].
func darken(c s.Color, t float32) s.Color {
	return c.Mix(s.RGB(0x00, 0x00, 0x00), t)
}

// shift adjusts lightness away from the theme polarity using VS Code's relative
// HSL lighten/darken math (positive moves lighter on dark themes / darker on
// light themes).
func shift(c s.Color, dark bool, factor float32) s.Color {
	if factor == 0 {
		return c
	}
	if factor < 0 {
		dark = !dark
		factor = -factor
	}
	if dark {
		return hslLighten(c, float64(factor))
	}
	return hslDarken(c, float64(factor))
}

// tint composites accent at alpha over bg.
func tint(bg, accent s.Color, alpha float32) s.Color {
	return accent.Alpha(alpha).Over(bg)
}

// withAlpha scales c's alpha channel to alpha in [0, 1] relative to opaque.
func withAlpha(c s.Color, alpha float32) s.Color {
	return c.Alpha(alpha)
}
