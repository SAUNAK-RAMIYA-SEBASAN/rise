package svg

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func init() { crash, timeLimit = true, maxTime*testspeed.Slower }

const head = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 100 100">`

func draw(t *testing.T, body string) *image.RGBA {
	t.Helper()
	m, w, h, err := Draw([]byte(head+body+`</svg>`), 100, 100)
	if err != nil || w != 100 || h != 100 || m.Rect != image.Rect(0, 0, 100, 100) {
		t.Fatalf("%s: %d×%d, %v", body, w, h, err)
	}
	return m
}

var names = map[string]color.RGBA{
	"white": {255, 255, 255, 255}, "black": {0, 0, 0, 255}, "red": {255, 0, 0, 255}, "blue": {0, 0, 255, 255},
	"lime": {0, 255, 0, 255}, "pink": {255, 128, 128, 255}, "grey": {128, 128, 128, 255}, "purple": {128, 0, 128, 255},
}

// clips is a chart with n lines, all of them clipped and see-through.
func clips(n int) string {
	return `<clipPath id="a"><rect width="50" height="100"/></clipPath><rect width="100" height="100" fill="red" clip-path="url(#a)"/>` +
		strings.Repeat(`<path d="M0 90h100" stroke="blue" opacity=".5" clip-path="url(#a)"/>`, n)
}

func TestDraw(t *testing.T) {
	const blue = `<rect width="100" height="100" fill="blue"/>`
	for body, want := range map[string]string{
		// Shapes, and the paper behind them.
		`<rect x="10" y="10" width="30" height="30"/>`:                                   "20,20 black 50,50 white 9,9 white",
		`<rect width="100" height="100" rx="50"/>`:                                       "50,50 black 5,5 white",
		`<rect x="10%" y="1cm" width="50%" height="10" fill="red"/>`:                     "12,40 red 8,40 white 58,40 red 62,40 white",
		`<circle cx="50" cy="50" r="20" fill="red"/>`:                                    "50,50 red 68,50 red 72,50 white 65,65 white",
		`<ellipse cx="50" cy="50" rx="40" ry="10" fill="red"/>`:                          "85,50 red 50,62 white",
		`<polygon points="10,10 90,10 10,90" fill="red"/>`:                               "20,20 red 80,80 white",
		`<line x1="0" y1="50" x2="100" y2="50" stroke="red" stroke-width="10"/>`:         "50,47 red 50,57 white",
		`<rect width="100" height="100" fill="white"/><path d="M0 0h1v1z" fill="none"/>`: "50,50 white",
		`<circle cx="50" cy="50" r="20" fill="white"/>`:                                  "50,50 white 2,2 black",
		`<path d="M10,10 L90,10 90,90 10,90z M30 30h40v40h-40z" fill-rule="evenodd"/>`:   "20,20 black 50,50 white",
		`<path d="M10,10 L90,10 90,90 10,90z M30 30h40v40h-40z"/>`:                       "50,50 black",
		`<path d="m10 10h80v80h-80zm20 20v40h40v-40z"/>`:                                 "20,20 black 50,50 white",
		`<path fill="red" d="M10 50a40 40 0 0180 0z"/>`:                                  "50,20 red 50,60 white",
		`<path fill="red" d="M10 50A40 40 0 1 0 90 50z"/>`:                               "50,80 red 50,40 white",
		`<path fill="red" d="M0 50C0 0 50 0 50 50S100 100 100 50z"/>`:                    "25,30 red 75,70 red 25,70 white",
		`<path fill="red" d="M0 50Q25 0 50 50T100 50z"/>`:                                "25,35 red 75,65 red 25,65 white",
		`<path fill="red" d="M10 10h30v30h-30z oops M50 50h40v40z"/>`:                    "20,20 red 85,60 white",
		// Lines.
		`<path d="M20 50H80" stroke="red" stroke-width="20" stroke-linecap="square"/>`:                      "13,50 red 87,50 red 7,50 white",
		`<path d="M20 50H80" stroke="red" stroke-width="20" stroke-linecap="round"/>`:                       "13,50 red 11,42 white",
		`<path d="M20 50H80" stroke="red" stroke-width="20"/>`:                                              "17,50 white 22,50 red",
		`<path d="M0 50H100" stroke="red" stroke-width="20" stroke-dasharray="20"/>`:                        "10,50 red 30,50 white 50,50 red",
		`<path d="M0 50H100" stroke="red" stroke-width="20" stroke-dasharray="20" stroke-dashoffset="20"/>`: "10,50 white 30,50 red",
		`<path d="M20 80V20H80" fill="none" stroke="red" stroke-width="20"/>`:                               "12,12 red",
		`<path d="M20 80V20H80" fill="none" stroke="red" stroke-width="20" stroke-linejoin="bevel"/>`:       "12,12 white 18,18 red",
		`<path d="M20 20H80V80H20z" fill="none" stroke="red" stroke-width="10" stroke-opacity=".5"/>`:       "20,20 pink 50,20 pink 50,50 white",
		// Placement.
		`<g transform="translate(50 50) scale(2) rotate(90)"><rect width="10" height="20" fill="red"/></g>`:                                     "20,60 red 60,60 white",
		`<rect width="20" height="20" fill="red" transform="matrix(1 0 0 1 40 40)"/>`:                                                           "50,50 red 20,20 white",
		`<svg x="50" y="50" width="50" height="50" viewBox="0 0 10 10"><rect width="20" height="5" fill="red"/></svg>`:                          "60,60 red 60,80 white 40,60 white",
		`<defs><g id="a"><rect width="20" height="20"/></g></defs><use href="#a" x="50" fill="red"/>`:                                           "60,10 red 10,10 white",
		`<symbol id="a" viewBox="0 0 10 10"><rect width="10" height="10"/></symbol><use xlink:href="#a" x="50" y="50" width="40" height="40"/>`: "70,70 black 20,20 white",
		// Style.
		`<style>/* x */ @media print{rect{fill:lime}} .a{fill:red} #b{fill:lime} g .c{fill:blue}</style><rect class="z a" width="20" height="20"/><rect id="b" class="a" x="30" width="20" height="20"/><g><rect class="c" x="60" width="20" height="20"/></g><rect class="c" x="80" width="20" height="20"/>`: "10,10 red 40,10 lime 70,10 blue 90,10 black",
		`<rect width="50" height="50" fill="blue" style="fill:#F00;"/>`:                                                     "20,20 red",
		`<g color="red" fill="currentColor"><rect width="50" height="50"/></g>`:                                             "20,20 red",
		`<rect width="50" height="50" fill="rgb(255, 0,0)"/><rect x="50" width="50" height="50" fill="hsl(240 100% 50%)"/>`: "20,20 red 70,20 blue",
		`<rect width="50" height="50" fill="light-dark(rgb(255,0,0), blue)"/>`:                                              "20,20 red",
		`<rect width="50" height="50" display="none"/><rect x="50" width="50" height="50" visibility="hidden"/>`:            "20,20 white 70,20 white",
		// Transparency counts once for a group.
		blue + `<g opacity=".5"><rect width="50" height="50" fill="red"/><rect width="50" height="50" fill="red"/></g>`: "20,20 purple 70,70 blue",
		`<rect width="50" height="50" fill="red" fill-opacity="50%"/>`:                                                  "20,20 pink",
		// Clips and masks.
		`<clipPath id="a"><rect width="50" height="100"/></clipPath><g clip-path="url(#a)"><rect width="100" height="50" fill="red"/></g>`:                                               "20,20 red 70,20 white 20,70 white",
		`<mask id="a"><rect width="50" height="100" fill="white"/><rect x="50" width="50" height="100" fill="#808080"/></mask><rect mask="url(#a)" width="100" height="50" fill="red"/>`: "20,20 red 70,20 pink 20,70 white",
		// Gradients.
		`<linearGradient id="a"><stop offset="0" stop-color="red"/><stop offset="100%" style="stop-color:blue"/></linearGradient><rect width="100" height="100" fill="url(#a)"/>`:                                   "0,50 red 99,50 blue 50,50 purple",
		`<linearGradient id="b" x2="0" y2="1" xlink:href="#a"/><linearGradient id="a"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient><rect width="100" height="100" fill="url(#b)"/>`: "50,0 red 50,99 blue",
		`<radialGradient id="a" gradientUnits="userSpaceOnUse" cx="50" cy="50" r="50"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></radialGradient><rect width="100" height="100" fill="url(#a)"/>`: "50,50 red 0,50 blue 25,50 purple 2,2 blue",
		`<rect width="100" height="100" fill="url(#none) red"/>`:                                                                               "50,50 red",
		`<mask id="a" style="mask-type:alpha"><rect width="50" height="100"/></mask><rect mask="url(#a)" width="100" height="50" fill="red"/>`: "20,20 red 70,20 white",
		// What cards and drawing programs write.
		`<style>rect{x:50px;width:50px;height:50px}</style><rect width="9" fill="red"/>`:                                                                                      "60,20 red 20,20 white",
		`<style>.s{opacity:0;animation:f .3s forwards}@keyframes f{to{opacity:1}}</style><g class="s"><rect width="50" height="50" fill="red"/></g>`:                          "20,20 red",
		`<g fill="red" stroke="blue" stroke-width="20" paint-order="stroke"><rect x="20" y="20" width="60" height="60"/></g>`:                                                 "25,50 red 15,50 blue",
		`<path transform="scale(10)" d="M0 5h10" stroke="red" stroke-width="6" vector-effect="non-scaling-stroke"/>`:                                                          "50,51 red 50,60 white",
		`<style>.s{transform-box:fill-box;transform-origin:center;animation:spin 1s infinite;background:var(--b)}</style><rect class="s" width="50" height="50" fill="red"/>`: "20,20 red",
		`<text x="0" y="90" font-size="120" style="opacity:.5;fill:red"><tspan style="fill:red;fill-opacity:1">HHH</tspan></text>`:                                            "15,50 pink",
		`<rect width="50" height="50" fill="NONE"/>`:                                                                       "20,20 white",
		`<rect width="50" height="50" fill="red" opacity="0"/>`:                                                            "20,20 white",
		`<g style="transform:rotate(180deg);transform-origin:50px 50px"><rect width="20" height="20" fill="red"/></g>`:     "90,90 red 10,10 white",
		`<switch><rect width="100" height="100" systemLanguage="xx"/><rect width="100" height="100" fill="red"/></switch>`: "50,50 red",
		clips(60): "20,20 red 70,20 white",
		// Scripts, notes and other files change nothing.
		`<script>x</script><metadata><rect/></metadata><use href="https://a.b/c.svg#d"/><use href="//server/c.svg"/>` + blue: "50,50 blue",
		`<switch><foreignObject/><rect width="100" height="100" fill="red"/></switch>`:                                       "50,50 red",
	} {
		m := draw(t, body)
		words := strings.Fields(want)
		for i := 0; i < len(words); i += 2 {
			var x, y int
			fmt.Sscanf(words[i], "%d,%d", &x, &y)
			got, c := m.RGBAAt(x, y), names[words[i+1]]
			far := func(a, b uint8) bool { return max(a, b)-min(a, b) > 6 }
			if far(got.R, c.R) || far(got.G, c.G) || far(got.B, c.B) || got.A != 255 {
				t.Errorf("%s\n%s is %v, not %s", body, words[i], got, words[i+1])
			}
		}
	}
}

// ink returns the columns between which something dark is drawn.
func ink(m *image.RGBA) (from, to int) {
	from = -1
	for x := range m.Rect.Dx() {
		for y := range m.Rect.Dy() {
			if m.RGBAAt(x, y).G < 100 {
				if from < 0 {
					from = x
				}
				to = x
			}
		}
	}
	return from, to
}

func TestText(t *testing.T) {
	for body, want := range map[string][2]int{
		`<text x="50" y="50">HHHH</text>`:                                                            {51, 95},
		`<text x="50" y="50" text-anchor="middle">HHHH</text>`:                                       {27, 72},
		`<text x="50" y="50" text-anchor="end">HHHH</text>`:                                          {4, 49},
		"<text x='50' y='50'>\n  HH<tspan>HH</tspan>\n  </text>":                                     {51, 95},
		`<text x="10" y="50" textLength="80">HHHH</text>`:                                            {12, 88},
		`<text x="10" y="50"><tspan x="60">H</tspan><tspan x="10" dy="1em">H</tspan></text>`:         {11, 70},
		`<text y="50" x="10 60">HH</text>`:                                                           {11, 70},
		`<style>text{font:bold 40px/1.5 'Segoe UI', sans-serif}</style><text x="5" y="50">HH</text>`: {8, 59},
		`<text x="10" y="50" font-size="2em">H</text>`:                                               {12, 30},
	} {
		if from, to := ink(draw(t, body)); max(from, want[0])-min(from, want[0]) > 2 || max(to, want[1])-min(to, want[1]) > 2 {
			t.Errorf("%s: from %d to %d, not %v", body, from, to, want)
		}
	}
}

// What cannot be drawn right is refused, with a reason that holds no text from
// the file.
func TestUnsupported(t *testing.T) {
	for body, want := range map[string]string{
		`<foreignObject><div>x</div></foreignObject>`:                  "<foreignObject>",
		`<image href="https://a.b/c.png"/>`:                            "<image>",
		`<pattern id="a"/><rect width="9" height="9" fill="url(#a)"/>`: "patterns",
		`<path d="M0 0h9" marker-end="url(#a)"/>`:                      "arrow heads",
		`<text>漢字</text>`:                                              "letters",
		`<text><textPath href="#a">x</textPath></text>`:                "text along",
		`<style>a > b{fill:red}</style>`:                               "complex styles",
		`<rect fill="var(--x)"/>`:                                      "variables",
		`<rect width="9q" height="9"/>`:                                "damaged",
		`<g transform="turn(9)"/>`:                                     "transformation",
		`<style>:root{--c:red}</style><rect fill="var(--c, blue)"/>`:   "variables",
		`<g>`: "damaged",
	} {
		if m, _, _, err := Draw([]byte(head+body+`</svg>`), 100, 100); err == nil || m != nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
	}
	for _, s := range []string{"", "x", "<html/>", `<svg xmlns="http://other"/>`, `<!DOCTYPE s [<!ENTITY x SYSTEM "file:///c:/x">]>` + head + `<text>&x;</text></svg>`} {
		if _, _, _, err := Draw([]byte(s), 9, 9); err != ErrBroken {
			t.Errorf("%q: %v", s, err)
		}
	}
}

func TestWholeOpacity(t *testing.T) {
	m, _, _, err := Draw([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9" opacity=".5"><path fill="red" d="M0 0h9v9H0z"/></svg>`), 9, 9)
	if err != nil || m.RGBAAt(4, 4).G < 120 || m.RGBAAt(4, 4).G > 135 {
		t.Fatal(m, err)
	}
}

func TestOwnBackground(t *testing.T) {
	m, _, _, err := Draw([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9" style="background-color: light-dark(#00f, #000)"><path fill="#fff" d="M0 0h4v4H0z"/></svg>`), 9, 9)
	if err != nil || m.RGBAAt(8, 8) != names["blue"] || m.RGBAAt(2, 2) != names["white"] {
		t.Fatal(m, err)
	}
}

func TestSize(t *testing.T) {
	for attrs, want := range map[string][4]int{
		`width="200" height="100"`:                       {200, 100, 50, 25},
		`width="20mm" viewBox="0 0 10 20"`:               {76, 151, 25, 50},
		`width="100%" height="100%" viewBox="5 5 30 20"`: {30, 20, 30, 20},
		``: {300, 150, 50, 25},
	} {
		m, w, h, err := Draw([]byte(`<svg xmlns="http://www.w3.org/2000/svg" `+attrs+`/>`), 50, 50)
		if err != nil || [4]int{w, h, m.Rect.Dx(), m.Rect.Dy()} != want {
			t.Errorf("%s: %d×%d as %v, %v", attrs, w, h, m, err)
		}
	}
}

// Small files that ask for endless work are stopped.
// TestRound checks that no line of a curve is visibly away from it.
func TestRound(t *testing.T) {
	for _, r := range []float64{2, 30, 400, 2000} {
		k := r * 0.5522847498 // a quarter of a circle as a cubic curve
		for name, d := range map[string]string{
			"arc":   fmt.Sprintf("M%v 0A%v %v 0 0 1 0 %v", r, r, r, r),
			"cubic": fmt.Sprintf("M%v 0C%v %v %v %v 0 %v", r, r, k, k, r, r),
		} {
			for _, wide := range []float64{0, r} {
				c := &canvas{work: maxWork, end: time.Now().Add(timeLimit)}
				p := &pen{c: c, scale: 1, wide: wide}
				p.path(d)
				pts := p.lines[0].pts
				for i := 1; i < len(pts); i++ {
					a, b := pts[i-1], pts[i]
					mid := math.Hypot((a.x+b.x)/2, (a.y+b.y)/2)
					// A cubic curve is itself up to 0.03% off.
					if off := math.Abs(mid-r) * (r + wide) / r; off > 0.11+0.0003*(r+wide) {
						t.Fatalf("%s with radius %v, stroke %v: %v pixels off after %d lines", name, r, wide, off, len(pts))
					}
				}
			}
		}
	}
}

func TestHostile(t *testing.T) {
	rep := strings.Repeat
	nested := `<defs><g id="a0"><rect width="9" height="9"/></g>`
	for i := 1; i < 15; i++ {
		nested += fmt.Sprintf(`<g id="a%d">%s</g>`, i, rep(fmt.Sprintf(`<use href="#a%d"/>`, i-1), 10))
	}
	const clip = `<clipPath id="a"><rect width="99" height="99"/></clipPath>`
	uses := func(def string) string {
		return `<defs>` + def + `<g id="b">` + rep(`<use href="#a"/>`, 10) + `</g><g id="c">` + rep(`<use href="#b"/>`, 10) + `</g></defs>` + rep(`<use href="#c"/>`, 1000)
	}
	zigzag := rand.New(rand.NewPCG(1, 1))
	var points strings.Builder
	for i := range 100000 {
		fmt.Fprintf(&points, "%d %d ", zigzag.IntN(100), i%2*100)
	}
	for name, body := range map[string]string{
		"rules times properties": `<style>` + rep("*,", 4000) + `*{` + rep("a:b;", 100000) + `}</style><rect width="1" height="1"/>`,
		"nested colors":          rep(`<g fill="`+rep("light-dark(", 20000)+`red`+rep(",a)", 20000)+`"/>`, 2),
		"long viewBox":           uses(`<symbol id="a" viewBox="` + rep("1 ", 200000) + `"/>`),
		"long transform":         uses(`<g id="a" transform="` + rep("scale(1)", 25000) + `"/>`),
		"long spaces":            uses(`<text id="a">` + rep(" ", 400000) + `</text>`),
		"many ids":               `<style>` + rep("#q{x:y}", 4900) + `</style>` + uses(`<g id="a"/>`),
		"zigzag":                 `<polygon points="` + points.String() + `"/>`,
		"classes above":          `<style>` + rep(rep(".a", 20000)+" rect{x:y}", 10) + `</style><g class="` + rep("a ", 20000) + `"><g class="` + rep("b ", 20000) + `">` + rep(`<rect width="1" height="1"/>`, 100) + `</g></g>`,
		"nested use":             nested + `</defs><use href="#a14"/>`,
		"use itself":             `<g id="a"><use href="#a"/></g>`,
		"clip itself":            `<clipPath id="a"><g clip-path="url(#a)"><rect width="9" height="9"/></g></clipPath><rect width="9" height="9" clip-path="url(#a)"/>`,
		"deep":                   rep("<g>", 5000) + rep("</g>", 5000),
		"large areas":            rep(`<rect width="100" height="100" fill-opacity=".9"/>`, 40000),
		"clips":                  clip + rep(`<g clip-path="url(#a)" transform="scale(2)"><g clip-path="url(#a)"/></g>`, 20000),
		"layers":                 rep(`<g opacity=".5"/>`, 40000),
		"long path":              `<path stroke="red" d="M0 0` + rep("L99 9L1 80", 150000) + `"/>`,
		"arcs":                   `<path stroke="red" d="M0 0` + rep("A5 5 0 1 0 9 9A5 5 0 1 0 1 1", 60000) + `"/>`,
		"dashes":                 `<path d="M0 0L1e7 1e7" stroke="red" stroke-dasharray="0.0001"/>`,
		"letters":                `<text>` + rep("MW@", 500000) + `</text>`,
		"styles":                 `<style>` + rep("a b c d e f g{x:y}", 4900) + `</style>` + rep("<g>", 90) + rep(`<g class="a b"/>`, 40000) + rep("</g>", 90),
		"stops":                  `<linearGradient id="g">` + rep(`<stop/>`, 900) + `</linearGradient>` + rep(`<rect width="1" height="1" fill="url(#g)"/>`, 40000),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			_, _, _, err := Draw([]byte(head+body+`</svg>`), 1600, 1200)
			if d := time.Since(start); err != ErrCostly || d > 20*time.Second*testspeed.Slower {
				t.Errorf("%v after %v", err, d)
			}
		})
	}
	short := `<!DOCTYPE svg [<!ENTITY a "` + rep("a", 100) + `">]>` + head + `<text>` + rep("&a;", 600000) + `</text></svg>`
	if _, _, _, err := Draw([]byte(short), 9, 9); err != ErrCostly {
		t.Error(err)
	}
}

// Whatever is in a file, drawing it ends without a crash.
func TestRandom(t *testing.T) {
	parts := strings.Split(`<g>|</g>|<rect width="50" height="1e3"/>|<circle r="-5"/>|<path d="|M0 0|L1e30 5|a5 5 0 0 1 9 9|C1 2 3|z"/>|" |transform="scale(0)"|transform="skewX(90)"|stroke="red"|stroke-width="1e9"|stroke-dasharray="0 1e-9"|stroke-dasharray="3"|clip-path="url(#a)"|<clipPath id="a">|</clipPath>|<mask id="a">|</mask>|mask="url(#a)"|<linearGradient id="a">|</linearGradient>|<stop offset="NaN"/>|fill="url(#a)"|<use href="#a"/>|<use href="#b" width="0"/>|<symbol id="b" viewBox="0 0 0 0">|</symbol>|<text x="1 2 3">|abc|</text>|<tspan dy="1e308">|</tspan>|textLength="0"|<svg width="-5">|</svg>|opacity=".5"|<style>|.a{fill|:|red}|</style>|&amp;|<path d="M0 0C9 9 0 9 9 0S1 1 1 1T5 5Q1 2 3 4H5V6z" stroke="blue"/>|viewBox="0 0 1e-300 1"`, "|")
	rng := rand.New(rand.NewPCG(3, 3))
	drawn := 0
	for range 30000 {
		var b strings.Builder
		b.WriteString(head)
		for range rng.IntN(9) {
			b.WriteString(parts[rng.IntN(len(parts))] + " ")
		}
		b.WriteString(`</svg>`)
		c := b.String()
		m, w, h, err := Draw([]byte(c), 20, 20)
		if err == nil {
			drawn++
			if m == nil || w <= 0 || h <= 0 || m.Rect.Dx() > 20 {
				t.Fatalf("%s: %d×%d", c, w, h)
			}
		}
	}
	if drawn < 500 {
		t.Fatalf("only %d were drawn", drawn)
	}
}

func FuzzDraw(f *testing.F) {
	f.Add(head + `<style>.a{fill:red}</style><g transform="rotate(5)" opacity=".5"><path class="a" d="M0 0L5 5a5 5 0 0 1 9 9C1 2 3 4 5 6z" stroke="red" stroke-dasharray="3 1"/></g><text x="5" y="50">abc</text></svg>`)
	f.Add(head + `<linearGradient id="a" gradientTransform="scale(2)"><stop offset="0" stop-color="#fff"/><stop offset="1"/></linearGradient><clipPath id="b"><circle r="50"/></clipPath><rect width="99" height="99" fill="url(#a)" clip-path="url(#b)"/><use href="#c"/></svg>`)
	f.Fuzz(func(t *testing.T, s string) { Draw([]byte(s), 30, 30) })
}
