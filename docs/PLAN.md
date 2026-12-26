# Plan: `rise`, a terminal Markdown editor and preview

## Approach
- **Stack:** Go 1.27 (installed), Bubble Tea v2, Lip Gloss v2, and Bubbles v2 for small inputs, lists and help. Import paths are now `charm.land/.../v2`, not the GitHub links.
- **Editor: write our own.** The Bubbles `textarea` has selection and wrapping, but caps at 10,000 lines and has no undo or per-token highlighting.
- **Preview: our own renderer on goldmark**, the parser Glamour uses. Glamour returns one finished string, with no source-line map for keeping your place, finding links or caching blocks. It is still a good style reference.
- **Font and colors:** the font is automatically the terminal's. We use only its default foreground/background and 16 ANSI colors, never hex values, so your theme carries over.
- **Platforms:** Windows first, with macOS and Linux builds from the same code. Only a few parts differ (atomic save, opening links, clipboard, config folder), so they sit behind one small platform layer. Explorer registration stays Windows-only.

## Layout
- **Top row:** file tabs on the left, `[ Edit | Preview ]` centered, file state on the right. Click it or press `Ctrl+E`.
- **Middle:** one full-width view, never both. Outline, find and file picker open as temporary overlays.
- **Bottom row:** line/column, words, encoding, line endings and key hints. On narrow windows, details drop out before the toggle does.
- **Wrap:** recalculated on every resize, at word boundaries, with hanging indents for lists and quotes, and correct emoji/CJK widths. The file itself is never re-wrapped. Preview text is capped near 100 columns and centered, adjustable; tables and code can use the full width.
- **Keymap help:** `?` in Preview opens an overlay of all shortcuts, grouped by task; `Esc` or `?` closes it. In Edit, `?` has to type a question mark, so `F1` or clicking the `?` in the bottom row opens it from either view.

## Your features: keep
- **Editing:** highlighting, list continuation, find/replace, word wrap, tabs with separate undo, command-line opening, ten recent files, BOM and line endings preserved.
- **Preview:** tables, task lists, strikethrough, autolinks, footnotes, definition lists, frontmatter, curly quotes and dashes, marked text.
- **Local images (added):** PNG, JPG/JPEG, WebP and GIF (first frame), scaled to fit. Bubble Tea 2.4 draws them itself (`View.Images`): sharp where the terminal supports it, otherwise coarse colored blocks, or alt text if you prefer. Images keep their own colors, the one exception to the 16-color rule.
- **Image safety:** local files only, with file-size and pixel limits checked before decoding. Web addresses and Windows network paths (`\\server\...`) never load, since they can reveal you to a server; those show alt text.
- **Safety:** atomic saves, unsaved-changes prompts, reload/keep on disk change, 30-second crash recovery. Auto-save is optional and off by default.
- **Privacy:** HTML shown as text, no remote images, web/mail links open outside, relative links open only existing Markdown/text files. We also strip terminal escape codes from files, which could otherwise control your terminal.
- **Interface:** outline, scrollbar, status bar.

## Your features: change to fit a terminal
- **Scroll sync** becomes "same place when you toggle", since only one view shows. **Changed-block updates** become a cache of rendered blocks.
- **Drag and drop:** many terminals paste the dropped file's path; we can offer to open it. This depends on the terminal.
- **Explorer opening:** optional "Open with" registration, later. **Light/dark/high contrast:** inherited from the terminal, plus `NO_COLOR` support.
- **Drawn menus** become one searchable command palette. **Reading view** becomes Preview with the bars hidden.
- **Sub/superscript:** easy; Unicode where characters exist (x², H₂O), otherwise `^(...)` or `_(...)`.
- **Math:** we support a common LaTeX subset. Inline math becomes Unicode (α ≤ β, √x, a/b); block math is drawn over several lines for fractions, roots, sums, integrals and matrices. Anything unsupported shows its source, never a wrong formula.
- **128 MB limit:** 25 MB, checked before reading. To stay responsive, we wrap and highlight only what is near the screen, store undo as small edits, render Preview in the background, and write recovery copies only after changes.

## Your features: drop
- **Not possible or not ours:** window size and position (the terminal owns them), and Windows UI Automation (the terminal exposes the text). A plain-text `rise --print file.md` helps screen readers instead.
- **Pointless here:** resizable panes, menu access keys, preview tab-stop rules, a settings panel (a small config file is enough).
- **Complex, little value:** complete LaTeX (custom macros, packages, exact typesetting), abbreviations (no hover in a terminal).

## Worth adding
- Preview from a pipe (`cat x.md | rise`), jump to heading, click a task checkbox in Preview, table auto-align, copy a code block, restore last tabs and cursor positions.

## Feature adds (after the first release)
- **Mermaid:** simple flowcharts and sequence diagrams drawn with box characters. Until then, diagrams show as highlighted source.

## Build order
Step 1 is groundwork; from step 2 on, each step ends with a usable app. The next step starts only when the current one's checks pass.

1. **Files and safety base**
   - Open from the command line, 25 MB check, encoding, BOM and line endings kept, atomic save.
   - Strip terminal escape codes from everything shown.
   - Project setup: Go module, `.gitignore`, GitHub Actions workflow.
2. **Editor**
   - Text storage, cursor, selection, clipboard, mouse, undo/redo, dynamic word wrap, scrollbar.
   - Top toggle, status bar, keymap help, unsaved-changes prompt, terminal colors and `NO_COLOR`.
3. **Preview**
   - Headings, lists, quotes, code, tables, task lists, strikethrough, autolinks, footnotes, definition lists, frontmatter, marked text, curly quotes and dashes.
   - Sub/superscript, inline math, HTML as text, highlighted Mermaid source, alt text for images.
   - Safe links, block cache, same place kept on toggle, reading view, `--print`.
4. **Daily editing**
   - Syntax highlighting, list continuation, find/replace, tabs with separate undo.
   - Recent files, file picker, outline with jump to heading, command palette, config file.
5. **Protection**
   - 30-second crash recovery, reload/keep on disk change, optional auto-save.
6. **Rich preview**
   - Local images with their safety limits, then multi-line block math.
7. **Extras and release**
   - Pipe input, clickable task checkboxes, table auto-align, copy code block, restore last session.
   - Dropped file paths, Explorer "Open with", README, and builds for Windows, macOS and Linux.
8. **After release:** the "Feature adds" section (drawn Mermaid).

**Checks at every step**
- Automated tests for that step's features, plus all earlier tests.
- Screen snapshots at 40, 80 and 200 columns, and a manual run on Windows, in Windows Terminal and your current terminal.
- macOS and Linux must compile at every step. A GitHub Actions workflow, added in step 1, runs the automated tests on all three systems at each push. Nobody will have tried macOS and Linux by hand, and the README will say so.
- Step 1: open/save is byte-exact, and an interrupted save never damages the original.
- Step 2: wrapping, undo, and smooth typing in a 25 MB file.
- Step 3: hostile files (HTML, escape codes, unsafe links) do nothing. Step 5: kill the app and recover the text.
- Step 6: oversized, corrupt and network-path images are refused.

## Who builds it
Agents run side by side in herdr, following `docs/CONTRACT.md` (file ownership, APIs, edge cases, review).
- **Wave 1, steps 1 to 3:** lead plus two workers, one for the editor and one for Preview. They are the two biggest parts and share almost nothing. This wave ends with a usable app, so steps 1 to 3 are checked together.
- **Wave 2, step 4:** lead plus the same two workers.
- **Waves 3 to 5, steps 5, 6 and 7:** one agent each, because the work sits in the same files.

## Known limits after wave 1
- Saving does not notice that another program changed the file, so it overwrites that change. Step 5 fixes this.
- **Very large files in Preview:** a 25 MB file takes from 4 s to over 20 s to appear, and dense ones use up to 2.7 GB of memory. Rendering only what is near the screen would fix both.
- **One enormous line:** a line of several MB that is not plain English text is slow to open and to resize (2 s for 5 MB). Normal files are not affected.
- Extreme documents end with "Preview stops here" or show markup as text. The limits are in `internal/preview`.
- Code blocks have one color. A highlighter needs a new dependency, so ask first.
- Saving replaces the file, so other hard links to it keep the old text.
- The module is named `rise`, so `go install` from GitHub will not work until it is renamed.
- macOS and Linux compile and pass `go vet`, but nobody has run them.

## Decisions
- **Shortcuts:** standard keys, no Vim mode: `Ctrl+S` save, `Ctrl+F` find, `Ctrl+Z`/`Ctrl+Y` undo/redo, `Ctrl+C`/`Ctrl+X`/`Ctrl+V` clipboard, `Ctrl+Q` quit. These work in terminals; where one reserves a key (such as `Ctrl+Tab`), we pick another and list it in the keymap help.
- **Git:** the project goes on GitHub, and you run every git command. At the end of each step I give you the commands to copy, with messages tagged `feat:`, `fix:`, `docs:`, `test:`, `chore:` and so on. I never run git myself.
