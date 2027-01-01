package mermaid

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func picture(rows [][]Span) string {
	var b strings.Builder
	for _, r := range rows {
		for _, s := range r {
			b.WriteString(s.Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// drawn is Draw with all the work it may take.
func drawn(src string, width int) ([][]Span, error) {
	work := MaxWork
	return Draw(src, width, &work)
}

func lines(s ...string) string { return strings.Join(s, "\n") + "\n" }

func TestDraw(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"decision", "flowchart TD\n A[Open file] --> B{Markdown?}\n B -->|yes| C[Preview]\n B -->|no| D[Edit]", lines(
			"      ┌───────────┐",
			"      │ Open file │",
			"      └─────┬─────┘",
			"            ▼",
			"      ◇───────────◇",
			"      │ Markdown? │",
			"      ◇─────┬─────◇",
			"     ╭──────┴─────╮",
			"    yes          no",
			"     ▼            ▼",
			"┌─────────┐   ┌──────┐",
			"│ Preview │   │ Edit │",
			"└─────────┘   └──────┘")},
		{"across", "graph LR; Write --> Save ==> Publish", lines(
			"┌───────┐    ┌──────┐    ┌─────────┐",
			"│ Write ├───►│ Save ├━━━►│ Publish │",
			"└───────┘    └──────┘    └─────────┘")},
		{"messages", "sequenceDiagram\n You->>rise: Ctrl+S\n rise-->>You: Saved", lines(
			"┌─────┐   ┌──────┐",
			"│ You │   │ rise │",
			"└──┬──┘   └───┬──┘",
			"   │  Ctrl+S  │",
			"   ├─────────►│",
			"   │  Saved   │",
			"   │◄╌╌╌╌╌╌╌╌╌┤",
			"   │          │")},
		// Labels stand beside the lifelines, and the edges go through them.
		{"frames", "sequenceDiagram\n autonumber\n You->>+rise: Ctrl+S\n alt nobody else wrote\n rise-->>You: Saved\n else changed on disk\n rise--xYou: Which one?\n end", lines(
			"┌─────┐                ┌──────┐",
			"│ You │                │ rise │",
			"└──┬──┘                └───┬──┘",
			"   │       1 Ctrl+S        │",
			"   ├──────────────────────►│",
			"┌──┼ alt nobody else wrote ╂──┐",
			"│  │        2 Saved        ┃  │",
			"│  │◄╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌┨  │",
			"├╌╌┼ else changed on disk ╌╂╌╌┤",
			"│  │     3 Which one?      ┃  │",
			"│  │╳╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌┨  │",
			"└──┼───────────────────────╂──┘",
			"   │                       ┃")},
	} {
		rows, err := drawn(c.src, 78)
		if got := picture(rows); err != nil || got != c.want {
			t.Errorf("%s: %v, got\n%s\nwant\n%s", c.name, err, got, c.want)
		}
	}
}

// Whatever is not drawn has to say so, instead of leaving something out.
func TestRefuses(t *testing.T) {
	for _, src := range []string{
		"", "pie\n a: 1", "flowchart TD", "flowchart XY\n a", "flowchart TD\n subgraph x\n a\n end", "flowchart TD\n a[[x]]", "flowchart TD\n a{{x}}",
		"flowchart TD\n a>x]", "flowchart TD\n a@{ shape: cat }", "flowchart TD\n a[x", "flowchart TD\n a[f(x)]", "flowchart TD\n a(-x-)", "flowchart TD\n a[|p:v|x]", "flowchart TD\n a&b --> c", "flowchart TD\n a ~--> b",
		"flowchart TD\n a --> b\n x--> c", "flowchart TD\n a x-- t --> b", "flowchart TD\n a[<img src=x>]", "flowchart TD\n accTitle --> [",
		"sequenceDiagram\n details ->> b: hi", "sequenceDiagram\n autonumber x", "sequenceDiagram\n accDescr {\n a->>b: x", "flowchart TD\n a -->", "flowchart TD\n a --> b c",
		"flowchart TD\n a -- b", "flowchart TD\n a <-- b", "flowchart TD\n a [x]", "flowchart TD\n e1@--> b", "flowchart TD\n direction LR",
		"sequenceDiagram", "sequenceDiagram\n hello", "sequenceDiagram\n loop x\n a->>b: y", "sequenceDiagram\n end", "sequenceDiagram\n else x",
		"sequenceDiagram\n box x\n participant a\n end", "sequenceDiagram\n create participant a", "sequenceDiagram\n a->>b: x\n deactivate a",
		"sequenceDiagram\n Note a: x", "sequenceDiagram\n a->>b->>c: x", "sequenceDiagram\n alt x\n a->b: y\n and z\n end", "---\ntitle: x\nflowchart TD\n a",
	} {
		if rows, err := drawn(src, 200); err == nil {
			t.Errorf("%q was drawn:\n%s", src, picture(rows))
		}
	}
	for src, want := range map[string]Error{
		"flowchart TD\n a\n\n b[[x]]":               {"it has a box of a shape that is not drawn yet", 3},
		"graph TD\n A -- text\n B --> C":            {"this line is not understood", 1},
		"graph TD\n A[foo\n B --> C":                {"a box has no end", 1},
		"graph TD\n A\n subgraph x\n end":           {"groups (subgraph) are not drawn yet", 2},
		"%%{init: {\n}}%%\nsequenceDiagram\n hello": {"this line is not understood", 3},
	} {
		if _, err := drawn(src, 80); err == nil || *err.(*Error) != want {
			t.Errorf("%q: %+v", src, err)
		}
	}
}

// Both mean the same.
func TestWaysToWrite(t *testing.T) {
	for _, c := range [][2]string{
		{"graph TD\na-->b", "---\ntitle:\n---\n\n%%{init: {}}%%\n  flowchart   TB;\n\n %% no\n a --> b;"},
		{"graph TD\na-->|x y|b", "graph TD\na-- x y -->b"},
		{"graph TD\na==>|x|b", "graph TD\na == x ==> b"},
		{"graph TD\na-.->|x|b", "graph TD\na -. x .-> b"},
		{"graph TD\na-->b\na-->c\nb-->c", "graph TD\na-->b & c\nb-->c"},
		{"graph TD\na-->b-->c", "graph TD\r\na-->b\r\nb-->c\r\n"},
		{"graph TD\na[x]-->b", "graph TD\na[\"x\"]:::big-->b\nclassDef big fill:#f9f\nstyle a color:red\nclick a \"https://x.y\"\nlinkStyle 0 stroke:red"},
		{"graph TD\na[\"1 < 2 & #\"]", "graph TD\na[\"1 #lt; 2 &amp; #35;\"]"},
		{"graph TD\na[\"x<br>y\"]", "graph TD\na[\"<b>x</b><br/>y\"]"},
		// What the review of 2027-01-01 found.
		{"graph TD\nA-->B-->C", "graph TD;A-->B;style A fill:#f9f;B-->C;click A \"https://x/?a;b\";classDef g fill:#9f6;class A g"},
		{"graph TD\na[Start]-->b[Finish]\nb-->c[d]\ne-->c", "graph TD\nend0[Start]-->end1[Finish]\nend1-->direction1[d]\naccTitle2[e]-->direction1\naccTitle: x\naccDescr {\n y\n}"},
		{"graph TD\na-->b", "%%{init: {\n  'theme': 'base'\n}}%%\ngraph TD\na-->b"},
		{"graph TD\na-.->|text|b", "graph TD\na -. text -.-> b"},
		{"graph LR\na-->b", "graph LR\na-->|\" \"|b"},
		{"graph TD\na[car]", "graph TD\na[fa:fa-car]"},
		{"graph TD\na[my car]", "graph TD\na[fa:fa-truck my car]"},
		{"graph TD\na-->b", "graph TD\na x--> b"},
		{"graph TD\na[\"→ ♥ © Δ ½\"]", "graph TD\na[\"#rarr; #hearts; &copy; #Delta; #frac12;\"]"},
		{"graph TD\na[it em b 2 * 3 snake_case_x]", "graph TD\na[\"`*it* _em_ **b** 2 * 3 snake_case_x`\"]"},
		{"graph TD\na[x y]", "graph TD\na[x <span style='color:red'>y</span>]"},
		{"graph TD\na-->b-->c", "graph TD\na\n  --> b -->\n\n  c"},
		{"graph TD\na[foo<br>bar]", "graph TD\na[foo\nbar]"},
		{"graph TD\na[x]-->c", "graph TD\na/b[x]-->c"},
		{"graph TD\na-->|\"x#124;y\"|b", "graph TD\na-->|\"x|y\"|b"},
		{"graph TD\na-->|\"x #45;#45; y\"|b", "graph TD\na -- \"x -- y\" --> b"},
		{"sequenceDiagram\na->>b: #34;x#34; and `y`", "sequenceDiagram\na->>b: \"x\" and `y`"},
		{"sequenceDiagram\na->>b: C:#92;new", "sequenceDiagram\na->>b: C:\\new"},
		{"sequenceDiagram\na->>b: x\na->>b: 2 y", "sequenceDiagram\na->>b: x\nautonumber\na->>b: y"},
		{"sequenceDiagram\na->>b: 10 x\na->>b: y\na->>b: 30 z", "sequenceDiagram\nautonumber 10 10\na->>b: x\nautonumber off\na->>b: y\nautonumber\na->>b: z"},
		{"sequenceDiagram\na->>b: 5 x\na->>b: 6 y", "sequenceDiagram\nautonumber 5 0\na->>b: x\na->>b: y"},
		{"sequenceDiagram\na->>b: Δ and ½", "sequenceDiagram\na->>b: wrap: #Delta; and #frac12;"},
		{"sequenceDiagram\nparticipant a\nparticipant z\na->>b: x", "sequenceDiagram\nparticipant\ta\nlink z: D @ https://x\n# no\n% no\naccDescr {\n loop\n}\na->>b: x"},
		{"sequenceDiagram\nloop x\na->>b: x\nend", "sequenceDiagram\nloop\tx\na->>b: x\nend %% comment"},
		{"graph TD\na[a or b, x and y, aa bb, c d, both]", "graph TD\na[\"`**a** or **b**, *x* and *y*, _aa_ _bb_, __c__ __d__, ***both***`\"]"},
		{"sequenceDiagram\nparticipant a as 100#37;#37; A\nloop 100#37;#37; sure\na->>b: 1 x\nend", "sequenceDiagram\nautonumber %% yes\nparticipant a as 100%% A\nloop 100%% sure\na->>b: x\nend %% no"},
		{"graph TD\na[\"2 ** 3 ** 4, 2 * 3 * 4, ***, ****, né_a_é, é b c d, in side\"]", "graph TD\na[\"`2 ** 3 ** 4, 2 * 3 * 4, ***, ****, né_a_é, _é_ _b_ _c_ _d_, **in *side***`\"]"},
		{"graph TD\na[\"*x* and 3 * 4\"]", "graph TD\na[\"`\\*x\\* and 3 \\* 4`\"]"},
		{"graph TD\na[C:#92;new __init__]-->b[C:#92;new]", "graph TD\na[C:\\new __init__]-->b[\"`C:\\\\new`\"]"},
		{"graph TD\na-->|x|b", "graph TD\na -- x\n  --> b"},
		{"sequenceDiagram\na->>b: x", "sequenceDiagram\naccDescr\t{\n loop\n}\na->>b: x"},
		{"graph TD\na-->b-->c", "%% old: %%{init: x\ngraph TD\na-->b\nb-->c\n%% and }%%"},
		{"---\ntitle: \"Bob's 'x'\"\n---\ngraph TD\na", "---\ntitle: Bob's 'x'\n---\ngraph TD\na"},
		{"sequenceDiagram\na->>b: x", "sequenceDiagram\n  participant a\n  participant b as b\n  rect rgb(1,2,3)\n  a ->> b : x\n  end"},
		{"sequenceDiagram\na->>+b: x\nb->>-a: y", "sequenceDiagram\na->>b: x;activate b;b->>a: y;deactivate b"},
		{"sequenceDiagram\na->>b: 1 x\na->>b: 2 y", "sequenceDiagram\nautonumber\na->>b: x\na->>b: y"},
	} {
		one, err1 := drawn(c[0], 100)
		two, err2 := drawn(c[1], 100)
		if err1 != nil || err2 != nil || picture(one) != picture(two) {
			t.Errorf("%q and %q: %v, %v\n%s\n%s", c[0], c[1], err1, err2, picture(one), picture(two))
		}
	}
}

// check finds what no drawing may have, whatever it shows.
func check(t *testing.T, src string, width int) {
	t.Helper()
	start := time.Now()
	rows, err := drawn(src, width)
	if d := time.Since(start); d > 300*time.Millisecond*testspeed.Slower {
		t.Errorf("%v for %.200q", d, src)
	}
	if err != nil {
		return
	}
	for _, r := range rows {
		w := 0
		for _, s := range r {
			if term.Safe(s.Text) != s.Text || strings.ContainsAny(s.Text, "\n\t") || textWidth(s.Text) != s.Width {
				t.Fatalf("bad span %q of %q", s.Text, src)
			}
			w += s.Width
		}
		if w > width {
			t.Fatalf("%d cells instead of %d for %q", w, width, src)
		}
	}
}

func TestHostileText(t *testing.T) {
	pieces := strings.Split("flowchart TD|sequenceDiagram|a|b|c|\n|\n|\n| |-->|---|==>|-.->|--|x|o|<-->|->>|-->>|->>+|->>-|-)|:|;|&|[|]|(|)|{|}|[(|)]|\"|\\|#35;|#|<br>|%%|---|title: |loop |alt |else |end|opt |Note over |Note left of |,|participant | as |activate |deactivate |autonumber|\x1b[31m|\x00|\u009b|\u202e|\xff|你好|👩\u200d💻|e\u0301|\t|\r|~~~|:::|subgraph |click ", "|")
	for seed := range 60_000 / testspeed.Slower {
		r := rand.New(rand.NewPCG(uint64(seed), 2))
		var b strings.Builder
		b.WriteString([]string{"flowchart LR\n", "flowchart TD\n", "sequenceDiagram\n", ""}[r.IntN(4)])
		for range r.IntN(40) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		check(t, b.String(), r.IntN(120))
	}
	for _, evil := range []string{"\x1b[31mred", "a\x00b", "\u009b31m", "\u202eabc", "\xff\xfe", "&#27;[31m", "#27;[31m", "#x1b;[2J", "#155;x", "👩\u200d💻", "e\u0301", "你好"} {
		for _, form := range []string{"graph TD\na[\"%\"]-->|\"%\"|b", "graph LR\na(\"%\")", "sequenceDiagram\na->>b: %\nNote over a: %\nloop %\na->>a: %\nend", "sequenceDiagram\nparticipant a as %", "---\ntitle: %\n---\ngraph TD\na"} {
			src := strings.ReplaceAll(form, "%", evil)
			if _, err := drawn(src, 100); err != nil && !strings.Contains(src, "#") {
				t.Errorf("%q: %v", src, err)
			}
			check(t, src, 100)
		}
	}
}

// The largest charts that are let through.
func TestLargest(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 3))
	many := func(n int, f func(i int) string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(f(i) + "\n")
		}
		return b.String()
	}
	name := func(i int) string {
		return "n" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	any := func(int) string { return name(r.IntN(maxNodes)) + "-->|t|" + name(r.IntN(maxNodes)) }
	few := func(boxes int) func(int) string {
		return func(int) string { return name(r.IntN(boxes)) + "-->" + name(r.IntN(boxes)) }
	}
	for _, src := range []string{
		"graph LR\n" + many(200, few(10)), "graph LR\n" + many(200, few(20)), "graph LR\n" + many(200, few(80)), "graph TD\n" + many(200, few(20)),
		"graph TD\n" + many(maxEdges, any),
		"graph LR\n" + many(maxEdges, any),
		"graph TD\n" + many(maxEdges, func(i int) string { return "a ----------> b" }),
		"graph LR\n" + many(maxEdges, func(i int) string { return "a --> a" }),
		"graph TD\n" + many(maxNodes-1, func(i int) string { return name(i) + "-->" + name(i+1) }) + many(maxNodes, func(i int) string { return name(0) + "-->" + name(i) }),
		"graph TD\n" + many(17, func(i int) string {
			return name(i) + " --> " + strings.TrimSuffix(many(17, func(j int) string { return name(20+j) + " &" }), " &\n")
		})[:0] + "a & b & c & d & e & f & g & h & i & j & k --> l & m & n & o & p & q & r & s & t & u & v",
		"graph TD\na[\"" + strings.Repeat("word ", 6000) + "\"]",
		"graph TD\na[\"" + strings.Repeat("w", 30000) + "\"]",
		"graph TD\n" + strings.Repeat("a&", 16000) + "a",
		"graph TD\n" + strings.Repeat("~~~", 10000),
		"sequenceDiagram\n" + many(maxItems, func(i int) string { return name(r.IntN(maxPeople)) + "->>" + name(r.IntN(maxPeople)) + ": text" }),
		"sequenceDiagram\n" + many(maxItems/2-1, func(i int) string { return "loop x\nend" }),
		"sequenceDiagram\n" + many(maxDepth, func(i int) string { return "loop x" }) + "a->>b: x\n" + many(maxDepth, func(i int) string { return "end" }),
		"sequenceDiagram\n" + strings.Repeat(";", 30000),
		"sequenceDiagram\na->>b: " + strings.Repeat("#35;", 8000),
		"sequenceDiagram\n" + strings.Repeat("-", 30000),
		"sequenceDiagram\n" + strings.Repeat("a-", 15000),
	} {
		for _, width := range []int{0, 1, 2, 40, 200, 5000} {
			start := time.Now()
			check(t, src, width)
			if d := time.Since(start); d > 50*time.Millisecond {
				_, err := drawn(src, width)
				t.Logf("%v at %d for %.40q: %v", d, width, src, err)
			}
		}
	}
}
