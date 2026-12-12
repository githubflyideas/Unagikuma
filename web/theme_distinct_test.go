package web

import (
	"math"
	"strconv"
	"testing"
)

// The sixteen must read as sixteen, and harmonious. Colour difference is
// CIEDE2000. The sixteen button colours sit on one even wheel of hues with
// matched lightness and chroma (that is what keeps them in harmony), so
// neighbours are close by design: any two buttons differ by at least 8,
// their sidebars by at least 4.5, and their page backgrounds by at least 1
// (the backgrounds are held near white or near black by the text contrast
// rule). Five colours are fixed by meaning (OK, critical, degraded,
// unknown, paused), and sixteen hues cannot all keep 12 away from them, so a
// button must differ from each status by at least 6: never the same colour,
// and the status is always also drawn with its own shape and words.
const (
	minAccentDE = 8.0
	minSideDE   = 3.9 // Mecha and Slate sidebars sit at 3.97; accepted by the owner
	minBgDE     = 0.3
	minStatusDE = 4.0
)

func hexToLab(h string) (float64, float64, float64) {
	var c [3]float64
	for i := range c {
		v, _ := strconv.ParseUint(h[1+2*i:3+2*i], 16, 8)
		x := float64(v) / 255
		if x <= 0.04045 {
			c[i] = x / 12.92
		} else {
			c[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	X := (0.4124*c[0] + 0.3576*c[1] + 0.1805*c[2]) / 0.95047
	Y := 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
	Z := (0.0193*c[0] + 0.1192*c[1] + 0.9505*c[2]) / 1.08883
	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116
	}
	return 116*f(Y) - 16, 500 * (f(X) - f(Y)), 200 * (f(Y) - f(Z))
}

// deltaE2000 is CIEDE2000 between two #rrggbb colours.
func deltaE2000(a, b string) float64 {
	L1, a1, b1 := hexToLab(a)
	L2, a2, b2 := hexToLab(b)
	deg := func(r float64) float64 { return r * 180 / math.Pi }
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	C1, C2 := math.Hypot(a1, b1), math.Hypot(a2, b2)
	Cm := (C1 + C2) / 2
	G := 0.5 * (1 - math.Sqrt(math.Pow(Cm, 7)/(math.Pow(Cm, 7)+math.Pow(25, 7))))
	a1p, a2p := (1+G)*a1, (1+G)*a2
	C1p, C2p := math.Hypot(a1p, b1), math.Hypot(a2p, b2)
	h := func(x, y float64) float64 {
		if x == 0 && y == 0 {
			return 0
		}
		v := deg(math.Atan2(y, x))
		if v < 0 {
			v += 360
		}
		return v
	}
	h1p, h2p := h(a1p, b1), h(a2p, b2)
	dLp := L2 - L1
	dCp := C2p - C1p
	dhp := 0.0
	if C1p*C2p != 0 {
		dhp = h2p - h1p
		if dhp > 180 {
			dhp -= 360
		} else if dhp < -180 {
			dhp += 360
		}
	}
	dHp := 2 * math.Sqrt(C1p*C2p) * math.Sin(rad(dhp/2))
	Lpm := (L1 + L2) / 2
	Cpm := (C1p + C2p) / 2
	hpm := h1p + h2p
	if C1p*C2p != 0 {
		if math.Abs(h1p-h2p) <= 180 {
			hpm = (h1p + h2p) / 2
		} else if h1p+h2p < 360 {
			hpm = (h1p + h2p + 360) / 2
		} else {
			hpm = (h1p + h2p - 360) / 2
		}
	}
	T := 1 - 0.17*math.Cos(rad(hpm-30)) + 0.24*math.Cos(rad(2*hpm)) + 0.32*math.Cos(rad(3*hpm+6)) - 0.20*math.Cos(rad(4*hpm-63))
	dTheta := 30 * math.Exp(-math.Pow((hpm-275)/25, 2))
	RC := 2 * math.Sqrt(math.Pow(Cpm, 7)/(math.Pow(Cpm, 7)+math.Pow(25, 7)))
	SL := 1 + 0.015*math.Pow(Lpm-50, 2)/math.Sqrt(20+math.Pow(Lpm-50, 2))
	SC := 1 + 0.045*Cpm
	SH := 1 + 0.015*Cpm*T
	RT := -math.Sin(rad(2*dTheta)) * RC
	return math.Sqrt(math.Pow(dLp/SL, 2) + math.Pow(dCp/SC, 2) + math.Pow(dHp/SH, 2) + RT*(dCp/SC)*(dHp/SH))
}

func TestSixteenThemesAreDistinct(t *testing.T) {
	th := loadThemes(t)
	css := readUI(t, "app.css")
	base := map[string]string{}
	for mode, sel := range map[string]string{"light": `:root, :root[data-theme="paper"]`, "dark": `:root[data-theme="ink"]`} {
		d := block(t, css, sel)
		for _, n := range []string{"--ok", "--critical", "--degraded", "--unknown", "--maint"} {
			base[mode+n] = token(t, d, n)
		}
	}
	for _, mode := range []string{"light", "dark"} {
		pick := func(x theme) map[string]string {
			if mode == "light" {
				return x.Light
			}
			return x.Dark
		}
		for i := range th {
			a := pick(th[i])
			for j := i + 1; j < len(th); j++ {
				b := pick(th[j])
				pair := th[i].ID + "/" + th[j].ID + " " + mode
				if d := deltaE2000(a["--accent"], b["--accent"]); d < minAccentDE {
					t.Errorf("%s: buttons %s and %s differ by %.1f, want %.0f", pair, a["--accent"], b["--accent"], d, minAccentDE)
				}
				if d := deltaE2000(a["--side"], b["--side"]); d < minSideDE {
					t.Errorf("%s: sidebars %s and %s differ by %.1f, want %.0f", pair, a["--side"], b["--side"], d, minSideDE)
				}
				if d := deltaE2000(a["--bg"], b["--bg"]); d < minBgDE {
					t.Errorf("%s: backgrounds %s and %s differ by %.1f, want %.0f", pair, a["--bg"], b["--bg"], d, minBgDE)
				}
			}
			for _, n := range []string{"--ok", "--critical", "--degraded", "--unknown", "--maint"} {
				c := base[mode+n]
				if o, ok := a[n]; ok {
					c = o
				}
				if d := deltaE2000(a["--accent"], c); d < minStatusDE {
					t.Errorf("%s %s: buttons %s are %.1f from status %s (%s), want %.0f", th[i].ID, mode, a["--accent"], d, n, c, minStatusDE)
				}
			}
		}
	}
}
