package preview

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// Code gets its colors when it is drawn, so blocks that are never on screen
// cost nothing. The lexer reads the text of the rows, which is already safe to
// draw, and only says where colors change. What is shown never comes from it.

const (
	maxLexed  = 64 << 10  // larger blocks stay in one color
	maxSlow   = 20        // so does everything after this many blocks took too long
	slowFrom  = 2 << 10   // a smaller block says nothing about the speed of a lexer
	keepSpans = 300 << 10 // colored spans to remember, about 10 MB
)

// lexLimit is how long one block may take. The first block in a language also
// loads its lexer, which took up to 15 ms in tests.
var lexLimit = 50 * time.Millisecond

// codeKey names a code block: its section, the row where the top-level block
// around it starts, and its number in there.
type codeKey struct {
	sec, top int
	code     int32
}

// painted has the code of each row in colors, or nothing for an empty row.
type painted struct {
	first int // row of the top-level block
	rows  [][]span
}

// painter remembers the code blocks that were on the screen.
type painter struct {
	blocks map[codeKey]*painted // nil for blocks that stay in one color
	spans  int
	slow   int
	sizes  map[string]int // by language, a size that took too long
	frame  time.Duration  // spent for the current screen
}

// begin starts a new screen.
func (p *painter) begin() {
	p.frame = 0
	if p.spans > keepSpans {
		for k, v := range p.blocks {
			if v != nil {
				delete(p.blocks, k)
			}
		}
		p.spans = 0
	}
}

// code returns the colored text of a row of code, or nil to draw it as it is.
func (p *painter) code(at place, b *placed, r *row) []span {
	key := codeKey{at.sec, b.top, r.code}
	y := at.row - b.top
	block, ok := p.blocks[key]
	if !ok {
		if p.slow >= maxSlow || p.frame > 2*lexLimit {
			return nil
		}
		start := time.Now()
		var res lexResult
		block, res = p.paint(b.rows, y, b.langs[r.code-1])
		p.frame += time.Since(start)
		if res == lexBusy {
			return nil
		}
		if p.blocks == nil {
			p.blocks = map[codeKey]*painted{}
		}
		p.blocks[key] = block
		if block != nil {
			for _, row := range block.rows {
				p.spans += len(row)
			}
		}
	}
	if block == nil {
		return nil
	}
	return block.rows[y-block.first]
}

// codeText returns the code in a row, without the frame around it.
func codeText(r *row) string {
	if n := len(r.spans); n > 0 && r.spans[n-1].sty&sCode != 0 {
		return r.spans[n-1].text
	}
	return ""
}

// paint colors the code block that row y belongs to.
func (p *painter) paint(rows []row, y int, lang string) (*painted, lexResult) {
	id, first := rows[y].code, y
	for first > 0 && rows[first-1].code == id {
		if first--; y-first > maxLexed {
			return nil, lexFailed
		}
	}
	var src strings.Builder
	end := first
	for ; end < len(rows) && rows[end].code == id; end++ {
		if end > first && !rows[end].cont {
			src.WriteByte('\n')
		}
		src.WriteString(codeText(&rows[end]))
		if src.Len() > maxLexed {
			return nil, lexFailed
		}
	}
	src.WriteByte('\n')
	if n := p.sizes[lang]; n > 0 && src.Len() >= n {
		return nil, lexFailed // it would only take that long again
	}
	tokens, res := lex(lang, src.String(), lexLimit)
	if res == lexSlow {
		p.slow++
		if src.Len() >= slowFrom {
			if p.sizes == nil {
				p.sizes = map[string]int{}
			}
			p.sizes[lang] = src.Len()
		}
	}
	if res != lexDone {
		return nil, res
	}

	out := &painted{first: first, rows: make([][]span, end-first)}
	pos := 0 // where the row starts in src
	for i := range out.rows {
		r := &rows[first+i]
		if i > 0 && !r.cont {
			pos++
		}
		text := codeText(r)
		out.rows[i] = split(text, pos, &tokens)
		pos += len(text)
	}
	return out, lexDone
}

// split cuts the text of a row, which starts at pos, where tokens end. A
// character of several code points stays whole, since its parts can have another
// width than all of it.
func split(text string, pos int, tokens *[]token) []span {
	var clusters []term.Cluster
	if !plainASCII(text) {
		clusters = term.Clusters(text, 0)
	}
	var out []span
	for start := 0; start < len(text); {
		for len(*tokens) > 0 && (*tokens)[0].end <= pos+start {
			*tokens = (*tokens)[1:]
		}
		end, sty := len(text), sCode
		if len(*tokens) > 0 {
			end, sty = min(end, (*tokens)[0].end-pos), (*tokens)[0].sty
		}
		for len(clusters) > 0 && clusters[0].Start < end {
			if clusters[0].End > end {
				end = clusters[0].End
			}
			clusters = clusters[1:]
		}
		if n := len(out); n > 0 && out[n-1].sty == sty {
			out[n-1].text = text[start-len(out[n-1].text) : end]
		} else {
			out = append(out, span{text: text[start:end], sty: sty})
		}
		start = end
	}
	return out
}

// --- lexers ---

// token is a stretch of code up to end with one color.
type token struct {
	end int
	sty style
}

type lexResult int

const (
	lexDone   lexResult = iota
	lexFailed           // the block stays in one color
	lexSlow             // the same, because it took too long
	lexBusy             // an earlier block still runs; try again later
)

// lexing is held while a lexer runs. One that takes too long cannot be
// stopped inside a regular expression, so it goes on in the background, and
// this keeps it at one.
var lexing = make(chan struct{}, 1)

// lex finds the tokens of src, which must end in a line ending.
func lex(lang, src string, limit time.Duration) ([]token, lexResult) {
	select {
	case lexing <- struct{}{}:
	default:
		return nil, lexBusy
	}
	var stop atomic.Bool
	done := make(chan []token, 1)
	go func() {
		var out []token
		defer func() {
			if recover() != nil { // a bug in a lexer must not end the program
				out = nil
			}
			<-lexing
			done <- out
		}()
		out = tokens(lang, src, &stop)
	}()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case out := <-done:
		if out == nil {
			return nil, lexFailed
		}
		return out, lexDone
	case <-timer.C:
		stop.Store(true)
		return nil, lexSlow
	}
}

// tokens returns nil when the lexer fails or changes the text.
func tokens(lang, src string, stop *atomic.Bool) []token {
	lexer := lexers.Get(lang)
	if lexer == nil {
		return nil
	}
	next, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root"}, src)
	if err != nil {
		return nil
	}
	var out []token
	pos := 0
	for t := next(); t != chroma.EOF; t = next() {
		if stop.Load() || !strings.HasPrefix(src[pos:], t.Value) {
			return nil
		}
		if t.Value == "" {
			continue
		}
		pos += len(t.Value)
		sty := tokenStyle(t.Type)
		if n := len(out); n > 0 && out[n-1].sty == sty {
			out[n-1].end = pos
		} else {
			out = append(out, token{pos, sty})
		}
	}
	return out
}

func tokenStyle(t chroma.TokenType) style {
	switch t {
	case chroma.KeywordType, chroma.NameClass, chroma.NameException:
		return sType
	case chroma.NameTag, chroma.NameKeyword, chroma.GenericDeleted:
		return sKeyword
	case chroma.NameAttribute, chroma.NameDecorator, chroma.GenericHeading, chroma.GenericSubheading:
		return sFunction
	case chroma.LiteralDate, chroma.GenericInserted:
		return sString
	}
	switch {
	case t.InSubCategory(chroma.CommentPreproc), t.InCategory(chroma.Keyword):
		return sKeyword
	case t.InCategory(chroma.Comment):
		return sComment
	case t.InSubCategory(chroma.LiteralString):
		return sString
	case t.InSubCategory(chroma.LiteralNumber):
		return sNumber
	case t.InSubCategory(chroma.NameFunction), t.InSubCategory(chroma.NameBuiltin):
		return sFunction
	}
	return sCode
}

// languages has the names chroma knows. Asking it for any other name makes it
// compare file name patterns, which takes 30 ms.
var languages = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, n := range lexers.Names(true) {
		m[strings.ToLower(n)] = true
	}
	return m
})

// otherNames are common names that chroma may only know as file endings.
var otherNames = map[string]string{
	"yml": "yaml", "htm": "html", "mjs": "js", "cjs": "js", "jsonc": "json", "json5": "json", "patch": "diff",
	"cc": "cpp", "hpp": "cpp", "h": "c", "cs": "csharp", "kts": "kotlin", "cmd": "bat",
}

// language returns the lexer name for the label of a code block, or "" to
// leave it in one color.
func language(label string) string {
	name, _, _ := strings.Cut(strings.Trim(label, "{}."), ",")
	name = strings.ToLower(name)
	if name == "mermaid" {
		return "" // for diagrams, later
	}
	if !languages()[name] {
		name = otherNames[name]
	}
	if !languages()[name] {
		return ""
	}
	return name
}
