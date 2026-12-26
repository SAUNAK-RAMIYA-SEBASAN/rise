package preview

import (
	"strings"
	"testing"
)

func TestMathText(t *testing.T) {
	for src, want := range map[string]string{
		`x`:                      "x",
		`a+b=c`:                  "a + b = c",
		`-x`:                     "-x",
		`a = -b`:                 "a = -b",
		`(-1)^n`:                 "(-1)ⁿ",
		`\alpha\le\beta`:         "α ≤ β",
		`x^{n+1}`:                "xⁿ⁺¹",
		`x^10`:                   "x¹0",
		`x_1^2`:                  "x₁²",
		`x_{i,j}`:                "x_(i, j)",
		`e^{x^2}`:                "e^(x²)",
		`e^{\frac{1}{2}}`:        "e^(1/2)",
		`90^\circ`:               "90°",
		`f \circ g`:              "f ∘ g",
		`f'(x)`:                  "f′(x)",
		`\frac{a+b}{c}`:          "(a + b)/c",
		`\frac{a}{bc}`:           "a/(bc)",
		`\frac{ab}{c}`:           "ab/c",
		`\frac12`:                "1/2",
		`\frac{a}{b}c`:           "(a/b)c",
		`2\frac{a}{b}`:           "2(a/b)",
		`\frac{a}{b}+c`:          "a/b + c",
		`\frac{a}{b}^2`:          "(a/b)²",
		`\frac{\frac{a}{b}}{c}`:  "(a/b)/c",
		`c/\frac{a}{b}`:          "c / (a/b)",
		`{x+\frac{a}{b}}c`:       "x + (a/b)c",
		`\sqrt{x}`:               "√x",
		`\sqrt{x}y`:              "√(x)y",
		`\sqrt{x}^2`:             "(√x)²",
		`\sqrt{x+1}`:             "√(x + 1)",
		`\sqrt[3]{27}`:           "∛27",
		`\sum_{i=1}^{n} i`:       "∑ᵢ₌₁ⁿ i",
		`2\sin x`:                "2 sin x",
		`\sin^2(x)`:              "sin²(x)",
		`e^{\sin y}`:             "e^(sin y)",
		`\lim_{x \to 0} f`:       "lim_(x → 0) f",
		`\hat{x} \in \mathbb{R}`: "x\u0302 ∈ ℝ",
		`\left( a \right]`:       "(a]",
		`v = 5\,\text{m/s}`:      "v = 5 m/s",
		`\{ a, b \}`:             "{a, b}",
		`A \cup B \subseteq C`:   "A ∪ B ⊆ C",
		``:                       "",
		`3.14`:                   "3.14",
		`{2^3}^2`:                "(2³)²",
		`{x^2}^3`:                "(x²)³",
		`{a_1}_2`:                "(a₁)₂",
		`{{x^2}}^3`:              "(x²)³",
		`{ab}^2`:                 "(ab)²",
		`{a+b}^2`:                "(a + b)²",
		`{x'}^2`:                 "(x′)²",
		`{x}^2`:                  "x²",
		`{12}^2`:                 "12²",
		`{}^2H`:                  "²H",
		`{x^2}y`:                 "x²y",
		`\frac{x^2}{y}`:          "x²/y",
	} {
		if got, ok := mathText(src); !ok || got != want {
			t.Errorf("%s = %q, %v; want %q", src, got, ok, want)
		}
	}
	for _, src := range []string{
		`\foo`, `{a`, `a}`, `x^`, `x^{}`, `^2`, `x^2^3`, `\frac{a}`, `\frac{}{b}`, `\sqrt[n]{x}`, `\`, `a & b`,
		`a \\ b`, `\begin{matrix}`, `\left.`, `\mathbf{x}`, `\hat{xy}`, `+^2`, `\text{`, `\sqrt[3`, `a % b`,
		"a\x1b", "\xff", strings.Repeat("{", 5000), strings.Repeat("{", 100) + "a" + strings.Repeat("}", 100),
		strings.Repeat(`\frac{a}{`, 100) + "b" + strings.Repeat("}", 100), `\mathbb{X}`, `{`, `x_`, `\frac`, `\hat`,
	} {
		if got, ok := mathText(src); ok {
			t.Errorf("%.20q was accepted as %q", src, got)
		}
	}
}
