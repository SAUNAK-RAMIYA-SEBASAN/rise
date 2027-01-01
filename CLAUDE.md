# rise

A terminal Markdown editor and preview, written in Go. One full-width view at a time, switched by an `[ Edit | Preview ]` toggle centered in the top row. Windows is the main target; macOS and Linux builds come from the same code.

- `docs/PLAN.md`: features, layout, build order and checks. Read it before starting a step.
- `docs/CONTRACT.md`: who owns which files, the API between packages, edge cases, and how agents work together in herdr.
- `README.md` and `docs/GUIDE.md`: for users. Update them when a feature, shortcut, setting or safety rule changes.
- `.agents/HANDOFF.md`: where things stand and what comes next (loaded below). Only on the main computer, not on GitHub.
- `docs/ERRORS.md`: past mistakes and the rules that prevent them (loaded below).

**Status:** waves 1 to 5 (steps 1 to 7) are finished and v1.0.1 is released. The small update is built and reviewed, and step 8 (drawn Mermaid) follows once the user agrees to its plan; both are released as v2.0.0; `.agents/HANDOFF.md` has the details. The lead updates this line and `.agents/HANDOFF.md` when a wave or a release is finished.

@.agents/HANDOFF.md
@docs/ERRORS.md

## Working rules

If your prompt gives you a worker role, `docs/CONTRACT.md` applies first: change only the files you own, and report to the lead instead of the user.

- **Never run git commands**, not even read-only ones. When a step is done, give the user the commands to copy, with messages tagged `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `chore:` or `ci:`.
- Follow the plan's waves. Don't start the next wave until the current one's checks pass and the user agrees.
- If a decision changes, update `docs/PLAN.md` in the same piece of work.
- **Log mistakes.** When something matches the "when to add one" list in `docs/ERRORS.md`, add it right after fixing it, with a regression test if it can have one.
- The user can only test on Windows. Never claim macOS or Linux works beyond what the build and CI show.

## Commands

- Run: `go run . file.md`
- Check before calling anything done: `gofmt -l .` (must print nothing), `go vet ./...`, `go test ./...` (`RISE_LONG_TESTS=1` and `RISE_SEEDS=2000` run the long random tests)
- Build what a release would contain, into `dist`: `go run ./scripts/release v0.0.1`
- Cross-compile check, in Bash: `GOOS=linux go build -o /dev/null .` and `GOOS=darwin go build -o /dev/null .`

## Decisions not to undo

- **Own editor widget**, not Bubbles `textarea`: that caps at 10,000 lines and has no undo or per-token styling.
- **Own preview renderer on the goldmark AST**, not Glamour: Glamour returns one string with no source positions.
- **Colors:** only the terminal's default foreground/background and the 16 ANSI colors. No hex, no 256-color values, no `LightDark` pairs. Images are the one exception. Never rely on color alone; `NO_COLOR` must stay usable.
- **Shortcuts:** standard keys, no Vim mode. `?` opens help in Preview only, because in Edit it must type a character. `Ctrl+G` works everywhere; `F1` too, but some terminals keep it. Always show the working key on screen.
- **Files:** 10 MB limit, checked before reading. Editing never changes the BOM or line endings the user didn't touch.

## Safety rules

- Treat every opened file as hostile. Its text, link targets and file name go through one shared sanitizer before reaching the screen.
- **`ansi.Strip` is not a sanitizer.** It leaves control characters such as NUL and backspace, and the C1 character U+009B, which some terminals treat as the start of an escape sequence. Remove or visibly replace all C0 (except newline and tab, handled separately), DEL and C1 characters too.
- Sanitize for display only. Never alter the buffer or the saved file.
- One part of Preview is parsed as a whole, so its size is limited in `internal/preview/parse.go` (`maxLines`, `maxInlines` and so on). Keep each new construct under those limits.
- HTML is shown as text. Nothing is fetched from the network. Refuse `\\server\...` paths for images and links, since opening one can leak Windows credentials.
- Open only `http`, `https` and `mailto` links outside the app, passing the URL as a single argument, never through a shell such as `cmd /c start`. The one exception: local video and audio files of the types in `platform.MediaKind`, only through `platform.OpenMedia`, and only when the user clicks or presses a key. Never widen that list to anything that can run or that points to other files.
- Check image file size, then dimensions with `image.DecodeConfig`, before a full decode. Only `internal/picture` opens images, and only paths from `platform.LocalImage`.
- In `internal/picture/svg`, every loop whose length a file decides must call `spend`, and layers must call `hold`. Refuse what cannot be drawn right, and never put text from the file into an error.
- Save by writing a temp file in the same folder, syncing it, then renaming it over the original. A failed save must leave the original intact.
- Every save tells `fileio.Save` what the disk should hold (`tab.believed`). Only the user's own choice may overwrite anything else.

## Library notes

Checked against these versions on 2026-12-25. If `go.mod` differs, recheck with `go doc` before relying on a note, then update it here.

- `charm.land/bubbletea/v2` v2.4.1
- `charm.land/bubbles/v2` v2.2.2
- `charm.land/lipgloss/v2` v2.1.1
- `github.com/yuin/goldmark` v1.8.8
- `github.com/alecthomas/chroma/v2` v2.27.0 (code blocks in Preview only)
- `golang.org/x/image` v0.49.0 (WebP decoder, and the Go fonts for text in SVG; it brings `golang.org/x/text`)

Most examples online are for v1. Never import `github.com/charmbracelet/{bubbletea,bubbles,lipgloss}`; when unsure of an API, run `go doc charm.land/bubbletea/v2.Name` instead of guessing.

### Bubble Tea v2

- `View()` returns `tea.View`, built with `tea.NewView(s)`. Alt screen, mouse mode, cursor, window title and focus reporting are **fields on it**, set on every render. `tea.WithAltScreen`, `tea.WithMouseCellMotion` and similar options are gone.
- Match `tea.KeyPressMsg`; `tea.KeyMsg` also covers key releases. `msg.String()` gives `"ctrl+s"`, `"?"`, and `"space"` for the space bar.
- To insert typed text use `msg.Text`, which can hold several characters. Never build it from `msg.Code`.
- Pasted text arrives as `tea.PasteMsg` (`.Content`), not as key presses. Insert it as one undo step.
- Mouse messages are split by type: `MouseClickMsg`, `MouseReleaseMsg`, `MouseMotionMsg`, `MouseWheelMsg`. Coordinates start at 0.
- Keys such as `shift+enter` and `ctrl+i` only exist if the terminal sends `KeyboardEnhancementsMsg`. Never make one the only way to do something.
- `tea.SetClipboard` uses OSC 52, which not every terminal supports, and gives no sign of failure. Keep an internal clipboard as well.
- Show the real terminal cursor with `View.Cursor` instead of drawing one.
- Images: use `View.Images` (`tea.Image`), which picks the protocol and falls back to half blocks. Reuse the same decoded image value or set `Key`, and set `Clip` to the preview area. Images draw **over** text, so clip or omit them while an overlay is open.
- In WezTerm on Windows, pictures need a visible cursor to land in the right place. `platform.Output` takes care of it, and relies on Bubble Tea writing each screen in one piece.
- Never block in `Update` or `View`. File access, parsing and image decoding go in a `tea.Cmd`. Don't change the model from a goroutine; return a message.
- Tag background results with a document ID and version, and drop stale ones. `tea.Batch` gives no ordering; use `tea.Sequence` when order matters.
- `tea.Tick` fires once; return it again to repeat.
- Stdout belongs to the UI. Debug with `tea.LogToFile`, never `fmt.Println`.

### Lip Gloss v2

- `lipgloss.Color(...)` is a function returning `color.Color`, not a type. Use the named constants (`lipgloss.Red`, `lipgloss.BrightBlack`).
- There is no renderer, and `AdaptiveColor` is gone from the main package.
- `Style.Width(n)` **includes** borders and padding: `Width(20)` with a border is 20 cells in total.
- **Nested styles break the outer one.** An inner `Render` ends with a full reset, so text after it loses the outer style. Style separate spans and join them; never wrap already styled text.
- Tabs: `Render` replaces each with 4 spaces, and `lipgloss.Width` counts them as 0. Expand tabs to real tab stops ourselves before measuring or rendering.
- Measure with `lipgloss.Width`, never `len()` or a rune count. CJK characters and emoji are 2 cells, including joined emoji such as 👩‍💻. Move the cursor by grapheme cluster, not by rune.
- Build overlays (help, palette, outline) with `lipgloss.NewLayer` and `NewCompositor`; its `Hit` method handles mouse clicks.

### Bubbles v2

- Use it for small pieces: `textinput`, `list`, `help`, `key`.
- Sizes use methods: `SetWidth(n)` and `Width()`, not fields. Key maps come from functions: `textinput.DefaultKeyMap()`.
- Default styles contain non-ANSI colors. Replace them with our own.
- Define shortcuts once with `key.Binding`, and build the help screen from those same bindings so it can't go out of date.

### goldmark

- Extensions: `GFM` (tables, strikethrough, autolinks, task lists), `Footnote`, `DefinitionList`, `Typographer`. Marked text, sub/superscript and math need our own inline parsers.
- **Frontmatter isn't supported.** It parses as a rule plus a heading, so cut it off before parsing and add its length back to every source position.
- Map nodes to source with `node.Pos()`. `Lines()` is empty for containers such as lists and tables, and panics on inline nodes.
- Line segments can end in `\r\n`. Trim both characters before rendering.
- Positions are byte offsets, not runes or columns.
- `ChildCount()` is wrong after goldmark inserts nodes itself. Walk the siblings instead.

### chroma

- Use only the lexers. Its styles and formatters are not ANSI-16.
- `lexers.Get` takes about 30 ms for an unknown name, so remember failures.
- A lexer cannot be stopped inside a regular expression. Bound the input and don't wait for it.

## Code and tests

- Keep text storage, wrapping, undo, Markdown and file code free of Bubble Tea imports so they can be tested without a terminal.
- OS-specific code lives only in the platform package, in `_windows.go` and `_unix.go` files.
- Wrap and highlight only lines near the screen. Typing must stay smooth in a 10 MB file. Everyday files should keep the whole app under about 50 MB of memory.
- Cover these cases in tests: empty file, no final newline, CRLF, mixed line endings, BOM, tabs, CJK, joined emoji, one very long line, and widths of 40, 80 and 200 columns.
- Prefer the standard library. Ask the user before adding a dependency the plan doesn't mention.
