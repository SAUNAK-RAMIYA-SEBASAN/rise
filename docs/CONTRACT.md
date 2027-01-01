# Agent contract

How several agents build `rise` at once in herdr without breaking each other's work. `docs/PLAN.md` says **what** to build; this file says **who** builds it, against which API, and what counts as done. If the two disagree, stop and ask the lead.

"Must" is a requirement. Your prompt gives you your role name.

## 1. Roles

- **lead**: the main session, in the user's own pane. Owns the shared code, wires everything together, runs the real app, and reports to the user. The only role that talks to the user.
- **editor**: a worker that owns the Edit view.
- **preview**: a worker that owns the Preview view.
- **reviewer**: a worker that reviews what the lead built alone. It changes no project file and writes only below `.agents/`.
- **build**: not an agent. A pane running `scripts/watch.ps1`.

## 2. When to use more than one agent

Split only when **all three** are true:

1. Each part has its own folder, and no file needs two writers.
2. The API between the parts can be written down before anyone starts.
3. Each part is big enough to outweigh the cost of briefing, review and merging: roughly 500 lines or more, with its own tests.

If any one is false, one agent does the work. Never add a third worker: the lead has to review and merge everything, and becomes the bottleneck.

- **Wave 1 (plan steps 1, 2, 3): lead + 2 workers.** Editing and Markdown rendering are the two largest parts, share nothing but `internal/term`, and need different knowledge. Step 1 is small and both views depend on it, so the lead does it alone.
- **Wave 2 (step 4): lead + 2 workers.** `editor` does highlighting, list continuation and find/replace. `preview` does the outline data. Tabs, file lists, palette and config all change `internal/app`, so the lead keeps them.
- **Wave 3 (step 5): one agent, the lead.** Recovery, disk changes and auto-save all share the same save path. Splitting it risks losing the user's text.
- **Wave 4 (step 6): one agent, the lead.** Images and block math both change the renderer, and images also need `internal/app`, `internal/platform` and the settings. A **reviewer** checks waves 3 and 4 by the rules in section 8.
- **Wave 5 (step 7): one agent, the lead.** Many small changes across shared files. A **reviewer** checks the result, as in wave 4.

A wave starts only when the previous one's checks pass and the user agrees. Before each new wave, the lead adds its API to this file.

## 3. File ownership

Only the owner may create, change or delete a file. Everyone may read everything.

- **editor:** `internal/editor/**`
- **preview:** `internal/preview/**`
- **lead:** everything else, including `main.go`, `go.mod`, `go.sum`, `internal/term`, `internal/fileio`, `internal/recovery`, `internal/picture`, `internal/platform`, `internal/mdfind` (the file list), `internal/textdiff` (differences), `internal/app`, `scripts`, `.github`, `docs`, `CLAUDE.md`
- **Reports:** each worker also writes `.agents/<role>-*.md`. That folder is not committed.

Why these lines: each folder is one Go package, so an unfinished edit in one cannot stop the other's tests from compiling.

## 4. Rules for workers

- Read `CLAUDE.md`, this file, then `internal/term/term.go`, before writing code.
- Never run git. There are no branches or worktrees: everyone shares this one folder.
- Never run `go mod tidy`, `go get`, or anything else that changes `go.mod`. Every module you may use is already there. Need another? Ask (section 9).
- Run `gofmt`, `go vet` and `go test` only on your own package. The whole repo may be broken at times; the build pane watches it.
- Do not import `internal/app`, `internal/fileio`, `internal/platform` or the other worker's package.
- The exported API in section 5 is fixed. Adding unexported code is free; changing or adding exported names needs the lead.
- Do not read files outside the project; it stops you at a permission prompt. For library code use `go doc`, or `go doc -src` to see the implementation.
- Do not weaken, skip or delete a test to make it pass.
- Do not start subagents, or build features from a later wave.
- Leave no placeholder that looks finished. If something is missing, say so in your report.

## 5. API

Both views draw exactly the size they are given: `View()` returns `height` lines joined by `\n`, with no trailing newline, each exactly `width` cells. This holds for every size, including 0 and 1. Mouse coordinates arrive relative to the view's own top-left cell. The last column is the scrollbar, from `term.Scrollbar`. Line numbers in the API are 0-based lines of the full source text, frontmatter included; a line ends at `\n`.

### `internal/term` (lead, finished)

`Safe`, `SafeRune`, `Clusters`, `Fit`, `Theme`, `NewTheme`, `Scrollbar`. Use these; do not reimplement them.

### `internal/editor`

```go
type Position struct{ Line, Col int } // 0-based; Col counts clusters before the caret

func New(text string, theme term.Theme) *Editor
func (e *Editor) SetSize(width, height int)
func (e *Editor) Update(msg tea.Msg) tea.Cmd // KeyPressMsg, PasteMsg, Mouse*Msg
func (e *Editor) View() string
func (e *Editor) Cursor() (x, y int, visible bool) // for the real terminal cursor

func (e *Editor) Text() string        // exact text, original line endings included
func (e *Editor) Version() uint64     // changes on every text change, including undo
func (e *Editor) Dirty() bool         // text differs from the last saved state
func (e *Editor) MarkSaved(v uint64)  // version v was written; later edits stay dirty

func (e *Editor) Position() Position
func (e *Editor) LineCount() int
func (e *Editor) TopLine() int
func (e *Editor) ScrollToLine(line int) // puts line at the top; clamps

func (e *Editor) SelectedText() string  // "" when nothing is selected
func (e *Editor) DeleteSelection()      // one undo step
func (e *Editor) Insert(text string)    // replaces the selection; one undo step
```

Keys the editor handles: arrows, `home`, `end`, `pgup`, `pgdown`, `ctrl+home`, `ctrl+end`, `ctrl+left`, `ctrl+right`, all of those with `shift` to select, `ctrl+a`, `ctrl+z`, `ctrl+y`, `enter`, `tab` (spaces to the next tab stop), `backspace`, `delete`, `ctrl+backspace`, `ctrl+delete`, and typed text. Mouse: click, drag to select, double-click a word, wheel.

Keys the editor never sees, because the lead handles them first: `ctrl+s`, `ctrl+q`, `ctrl+e`, `ctrl+c`, `ctrl+x`, `ctrl+v`, `f1`. The clipboard belongs to the lead, through `SelectedText`, `DeleteSelection` and `Insert`.

### `internal/preview`

```go
type OpenLinkMsg struct{ URL string; From *Preview } // From: the view it was clicked in; the raw target; the lead decides whether it is safe
type TickMsg struct{ Offset int; From *Preview } // wave 5: turn the check box at this byte of the text on or off
type CopyMsg struct{ Text string; From *Preview } // wave 5: copy the text of a code block

type Options struct {
	Width int // from Preview.ContentWidth
	Theme term.Theme
}

func NewCache() *Cache // rendered blocks; safe for concurrent use; bounded in size

// Render has no side effects besides the cache, runs in a tea.Cmd, and stops soon after ctx ends.
func Render(ctx context.Context, src string, opt Options, cache *Cache) (*Document, error)
func (p *Preview) Empty() bool // nothing to show, such as only link definitions
func Plain(src string, width int) string // for --print: no escape codes, no centering
func Colored(src string, width int, theme term.Theme, highlight bool) string // for --print in a terminal

func New(theme term.Theme) *Preview
func (p *Preview) SetSize(width, height int)
func (p *Preview) ContentWidth() int
func (p *Preview) SetDocument(d *Document) // keeps the current source line at the top
func (p *Preview) Update(msg tea.Msg) tea.Cmd
func (p *Preview) View() string
func (p *Preview) TopLine() int          // source line of the first visible row
func (p *Preview) ScrollToLine(line int) // nearest block at or before line; clamps
```

A `*Document` never changes after `Render` returns it. Keys: `up`, `down`, `pgup`, `pgdown`, `space`, `home`, `end`, `tab` and `shift+tab` to move between links, `enter` to open one. Mouse: wheel, and click on a link. `?` and `f1` go to the lead.

### Wave 2 additions

Everything above still holds unless this section changes it. Each worker does **part A first**, gets its package green, writes `.agents/<role>-partA.md` (a few lines with the measured numbers), then goes straight on to part B.

**Shared, finished:** `term.GutterWidth` and `term.Gutter` draw the line-number column; `term.Theme` has `Match`, `LineNumber`, `LineNumberCurrent` and the code styles `Keyword`, `String`, `Comment`, `Number`, `Function`, `Type`.

**editor, part A: line numbers**

- The column is at the left, its width from `term.GutterWidth(LineCount(), width)`. The caret's line is current. Wrapped rows are blank. `Cursor()` and mouse positions account for it; a click on a number puts the caret at the start of that row.
- When the width of the column changes (999 to 1,000 lines), text rewraps correctly and the caret stays visible.

```go
func (e *Editor) SetLineNumbers(on bool) // on by default
```

**editor, part B: highlighting, lists, find and replace**

```go
func (e *Editor) SetHighlight(on bool) // on by default
func (e *Editor) GoTo(line int)        // caret to the start of line, near the top of the view; clamps

type Query struct {
	Text      string
	MatchCase bool
}

func (e *Editor) SetQuery(q Query)            // marks visible matches; empty Text clears
func (e *Editor) FindNext(forward bool) bool  // selects the next match from the selection, wrapping round; false if none
func (e *Editor) FindFrom(line, col int) bool // selects the first match at or after a position, wrapping round; for search while typing
func (e *Editor) Matches() (current, total int) // current is 1-based, 0 if no match is selected; cheap when nothing changed
func (e *Editor) Replace(with string) bool    // if a match is selected, replaces it; then selects the next one
func (e *Editor) ReplaceAll(with string) int  // one undo step; returns the count
```

- Highlighting marks Markdown source: headings, emphasis, code, fenced blocks, links, lists, quotes, frontmatter, math. It colors only, never moves or hides text, and works per line from a cached state so an edit does not rescan the file. Embedded code is one color.
- `enter` in a list, task or quote continues it: same indent and marker, the next number, an unchecked box. On an empty item it removes the marker instead. Not inside a code block, with a selection, or before the marker's end. Marker and line break are one undo step. Following numbers are not renumbered.
- Find is plain text, not patterns. Ignoring case must never return positions that split a cluster or a `\r\n`, even where upper and lower case differ in length (`İ`, `ß`). Replacement text is inserted as is and is not searched again. A query cannot span lines.

**preview, part A: line numbers, and less memory**

```go
func (p *Preview) SetSourceLines(n int)   // lines in the file, for the width of the column; set before ContentWidth
func (p *Preview) SetLineNumbers(on bool) // on by default
```

- A row shows the number of the source line it starts from. Rows that continue a paragraph, table row or code line, and decoration, stay blank. No number appears twice, and numbers never go down. `ContentWidth` leaves out the column. No row is current.
- **Lay out only what is near the screen.** `Render` keeps its signature but may do much less: parse, and prepare blocks for layout on demand. `*Document` no longer has to be unchanged after `Render`, but only the UI goroutine touches it then. The scrollbar may be an estimate that is exact at both ends. `NewCache` stays; the cache may become small or do nothing.
- Everything found in wave 1 must still hold: same place on toggle, output limits, cancelling, hostile input, links reachable in order with `tab` across the whole document, `end` reaching the true end.
- **Targets:** a 100 KB file renders in under 50 ms and holds under 10 MB. A 10 MB ordinary file: under 2 s, and under 300 MB at peak. A dense 10 MB file (short list items): under 5 s, and under 700 MB. No key press or `View()` over 16 ms on ordinary text. Report real numbers, met or not.

**preview, part B: code colors and headings**

```go
type Heading struct {
	Level int    // 1 to 6
	Text  string // plain and sanitized
	Line  int    // 0-based source line
}

func Headings(ctx context.Context, src string) ([]Heading, error) // same headings Preview shows; none from frontmatter or code

// Options gains:
//	MaxText   int  // widest text column; 0 means 100
//	Highlight bool // color code blocks
```

- Code blocks use `github.com/alecthomas/chroma/v2` lexers only, mapped to the theme styles. No chroma styles, formatters or language guessing: a missing or unknown language stays in one color. Mermaid is drawn by `mermaid.Draw(src, width, work) ([][]Span, error)`, which has no Bubble Tea in it; what it refuses stays plain, with the reason below.
- Color only blocks near the screen, load lexers only when needed, and leave blocks over 64 KB, or that take over 50 ms, in one color. The text shown must be the same with and without color. Token text still goes through the sanitizer.

**preview, after review:** looking for the next link may take many key presses' worth of time, so `Update` works for about 10 ms and then returns a command that delivers a `preview.SeekMsg`. The app passes that message to the current tab's `Update`. A `SeekMsg` for another `Preview` or document, or one that arrives after any later key, click or `SetDocument`, does nothing.

**lead:** tabs, open dialog with recent files, outline, find bar, command palette, config file, all in `internal/app` and `internal/config`. The lead handles these keys first, so no view sees them: `ctrl+f`, `ctrl+r`, `ctrl+o`, `ctrl+n`, `ctrl+w`, `ctrl+p`, `ctrl+l`, `ctrl+g`, `ctrl+pgup`, `ctrl+pgdown`, `alt+1` to `alt+9`.

## 6. Edge cases that must work and be tested

**Both views**
- Width and height of 0, 1 and 2; a resize while selecting or scrolled to the end.
- Empty text; no final newline; `\r\n`; mixed endings; a lone `\r` in the middle of a line.
- Tabs, CJK, joined emoji, combining accents, invalid UTF-8, one line of 1 MB.
- Escape codes, C0, C1 and bidirectional override characters never reach `View()` output raw. Test with a file that contains all of them.
- A wide character that does not fit in the last column moves to the next row. If the view is narrower than the character, still make progress; never loop forever.

**editor**
- `Text()` returns exactly what `New` received when nothing was edited. An edit changes only the endings of the lines it touches.
- New lines use the ending most common in the file, or `\n` if there is none. Text pasted with other endings is converted to it.
- Backspace at the start of a line joins lines and removes the whole `\r\n`. The caret never lands inside a `\r\n` or a cluster.
- Undo groups typing into words; a paste or a selection delete is one step; typing after an undo clears redo. Undoing back to the saved text makes `Dirty()` false, but not if the saved state was discarded by a new edit.
- `MarkSaved(v)` with an older `v` than the current one leaves the editor dirty.
- Moving up and down across wrapped rows keeps the desired column. The caret at a wrap point has one defined place.
- Wrapped list and quote lines get a hanging indent, dropped when it would use more than half the width.
- **10 MB (the size limit):** a key press plus `View()` averages under 16 ms, measured by a benchmark with the caret in the middle. Do not wrap or copy the whole text on each key.

**preview**
- Every feature in step 3 of the plan has a test.
- Frontmatter counts only when `---` is the very first line and is closed; otherwise it is ordinary Markdown. Later source lines stay correct.
- HTML, inline or block, appears as text. Images appear as alt text plus the target, and nothing is read from disk or the network.
- Link text and target are both sanitized. The target is shown when it differs from the text, so a link cannot hide where it goes.
- Tables wider than the view shrink their columns and wrap cells. A table with more columns than fit falls back to one `header: value` line per cell.
- Nesting of 100 levels of quotes or lists does not crash, and indentation stops growing before the text has no room.
- Unsupported or unclosed math shows its source. `$5 and $10` is not math. Nothing inside code is changed.
- A repeated or undefined footnote does not crash.
- The same block rendered twice at the same width comes from the cache; a different width does not.
- Report the time and memory `Render` takes for a 10 MB file, whatever they are.

## 7. Definition of done, for a worker

1. The API in section 5 is complete and every edge case in section 6 for your package has a test.
2. `gofmt -l internal/<yours>` prints nothing, and `go vet` and `go test` pass for your package.
3. `.agents/<role>-report.md` says what works, what does not, what you could not check, what you left out, and the measured numbers.
4. Your last message is one line: `DONE <role>`, or `BLOCKED <role>: <reason>`.

## 8. Review

1. When both workers are done, they swap: `editor` reviews `internal/preview`, and `preview` reviews `internal/editor`. Nobody reviews their own code. Reviewers also read the lead's code: `editor` takes `internal/fileio` and `internal/platform`, `preview` takes `internal/app` and `main.go`.
2. Reviewers change nothing. They write `.agents/<role>-review.md`, worst finding first. Each finding needs the file and line, the exact input that triggers it, and what goes wrong. To prove one, use a throwaway test under `.agents/`, never in the other package. No style opinions.
3. The lead checks each finding and sends confirmed ones to the **owner**, who fixes it and adds a regression test. Rejected findings are listed in the final report with the reason.
4. One more pass covers only the fixes. Anything still open after two rounds goes to the user instead of a third round.
5. The lead then tests the real program in its own pane: open, type, save, toggle, resize, and open a hostile file. Passing unit tests do not replace this.

## 9. When things go wrong

- **The API is wrong or unclear:** the worker stops that part, writes the question in `.agents/<role>-question.md`, continues with whatever does not depend on it, and ends with `BLOCKED`. The lead answers by changing this file first, then telling **both** workers.
- **You need a change in a file you do not own:** ask the same way. Do not work around it with a copy.
- **The build pane is red:** the owner of the failing package fixes it. Failures in the other package are not yours.
- **A worker waits at a permission prompt:** the lead reads it. The lead may approve go commands and edits inside that worker's own folder; anything else goes to the user.
- **A worker crashes, stalls or runs out of context:** the lead reads the pane first, then starts a replacement in the same pane with the same role. It continues from the files on disk. Never run two agents with the same role.
- **A prompt times out:** that does not prove it was not delivered. Read the pane before sending it again.
- **Someone changed a file they do not own:** the owner decides whether to keep it. There may be no commit to restore from, so never overwrite it blindly.

## 10. Running it in herdr (lead only)

- Create panes with `herdr pane split ... --no-focus` and read each pane ID from the JSON reply.
- Workers: `herdr agent start <role> --kind claude --pane <id>`, with edits allowed in the project, go commands allowed, and git denied. Never use a mode that skips all permission checks.
- Build pane: `herdr pane run <id> "powershell -NoProfile -File scripts/watch.ps1"`.
- `idle` or `done` is not proof of completion. Check for the `DONE` line, the report file, and passing tests.
- Close only panes the lead created, and only after saving what they reported.
