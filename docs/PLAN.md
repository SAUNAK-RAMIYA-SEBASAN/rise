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
- **Line numbers:** a column on the left in Edit, Preview and reading view, always numbering the lines of the file. Wrapped rows and rows with no line of their own stay blank. It hides when the window is very narrow.
- **Bottom row:** words, encoding, line endings and key hints. On narrow windows, details drop out before the toggle does.
- **Wrap:** recalculated on every resize, at word boundaries, with hanging indents for lists and quotes, and correct emoji/CJK widths. The file itself is never re-wrapped. Preview text is capped near 100 columns and centered, adjustable; tables and code can use the full width.
- **Keymap help:** `?` in Preview opens an overlay of all shortcuts, grouped by task; `Esc` or `?` closes it. In Edit, `?` has to type a question mark, so `Ctrl+G` opens it from every view (`F1` and clicking the `?` in the bottom row work too; some terminals, such as Zed's, keep `F1`). The bottom row always shows the key that works.

## Your features: keep
- **Editing:** highlighting, list continuation, find/replace, word wrap, tabs with separate undo, command-line opening, ten recent files, BOM and line endings preserved.
- **Preview:** tables, task lists, strikethrough, autolinks, footnotes, definition lists, frontmatter, curly quotes and dashes, marked text.
- **Local images (added):** PNG, JPG/JPEG, WebP, SVG and GIF (first frame), scaled to fit. Bubble Tea 2.4 draws them itself (`View.Images`): sharp where the terminal supports it, otherwise coarse colored blocks, or alt text if you prefer. Images keep their own colors, the one exception to the 16-color rule.
- **Image safety:** local files only, with file-size and pixel limits checked before decoding. Web addresses and Windows network paths (`\\server\...`) never load, since they can reveal you to a server; those show alt text.
- **Safety:** atomic saves, unsaved-changes prompts, reload/keep on disk change, crash recovery. Auto-save is optional and off by default.
- **Privacy:** HTML shown as text, no remote images, web/mail links open outside, relative links open only existing Markdown/text files in rise, and video and audio in your own player. We also strip terminal escape codes from files, which could otherwise control your terminal.
- **Interface:** outline, scrollbar, status bar.

## Your features: change to fit a terminal
- **Scroll sync** becomes "same place when you toggle", since only one view shows. **Changed-block updates** become a cache of rendered blocks.
- **Drag and drop:** many terminals paste the dropped file's path; we can offer to open it. This depends on the terminal.
- **Explorer opening:** optional "Open with" registration, later. **Light/dark/high contrast:** inherited from the terminal, plus `NO_COLOR` support.
- **Drawn menus** become one searchable command palette. **Reading view** becomes Preview with the bars hidden.
- **Sub/superscript:** easy; Unicode where characters exist (x², H₂O), otherwise `^(...)` or `_(...)`.
- **Math:** we support a common LaTeX subset. Inline math becomes Unicode (α ≤ β, √x, a/b); block math is drawn over several lines for fractions, roots, sums, integrals and matrices. Anything unsupported shows its source, never a wrong formula.
- **128 MB limit:** 10 MB, checked before reading. To stay responsive, we wrap and highlight only what is near the screen, store undo as small edits, render Preview in the background, and write recovery copies only after changes.

## Your features: drop
- **Not possible or not ours:** window size and position (the terminal owns them), and Windows UI Automation (the terminal exposes the text). `rise --print file.md`, which is plain text when piped, helps screen readers instead.
- **Pointless here:** resizable panes, menu access keys, preview tab-stop rules, a settings panel (a small config file is enough).
- **Complex, little value:** complete LaTeX (custom macros, packages, exact typesetting), abbreviations (no hover in a terminal).

## Worth adding
- Preview from a pipe (`cat x.md | rise`), jump to heading, click a task checkbox in Preview, table auto-align, copy a code block, restore last tabs and cursor positions.

## Feature adds (after the first release)
- **Mermaid** (v2): simple flowcharts and sequence diagrams drawn with box characters. See "Decisions".

## Build order
Step 1 is groundwork; from step 2 on, each step ends with a usable app. The next step starts only when the current one's checks pass.

1. **Files and safety base**
   - Open from the command line, 10 MB check, encoding, BOM and line endings kept, atomic save.
   - Strip terminal escape codes from everything shown.
   - Project setup: Go module, `.gitignore`, GitHub Actions workflow.
2. **Editor**
   - Text storage, cursor, selection, clipboard, mouse, undo/redo, dynamic word wrap, scrollbar.
   - Top toggle, status bar, keymap help, unsaved-changes prompt, terminal colors and `NO_COLOR`.
3. **Preview**
   - Headings, lists, quotes, code, tables, task lists, strikethrough, autolinks, footnotes, definition lists, frontmatter, marked text, curly quotes and dashes.
   - Sub/superscript, inline math, HTML as text, Mermaid as its source in one color (drawn since v2), alt text for images.
   - Safe links, block cache, same place kept on toggle, reading view, `--print`.
4. **Daily editing**
   - Syntax highlighting, list continuation, find/replace, tabs with separate undo.
   - Recent files, file picker, outline with jump to heading, command palette, config file.
5. **Protection**
   - Crash recovery, reload/keep on disk change, optional auto-save.
6. **Rich preview**
   - Local images with their safety limits, then multi-line block math.
7. **Extras and release**
   - Pipe input, clickable task checkboxes, table auto-align, copy code block, restore last session.
   - Local video and audio: one line with name, kind and size, opened in your own player by a click or a key.
   - Dropped file paths, Explorer "Open with", README, and builds for Windows, macOS and Linux.
8. **After release:** the "Feature adds" section (drawn Mermaid), built by the lead in `internal/mermaid` and attacked by a reviewer.

**Checks at every step**
- Automated tests for that step's features, plus all earlier tests.
- Screen snapshots at 40, 80 and 200 columns, and a manual run on Windows, in Windows Terminal and your current terminal.
- macOS and Linux must compile at every step. A GitHub Actions workflow, added in step 1, runs the automated tests on all three systems at each push. Nobody will have tried macOS and Linux by hand, and the README will say so.
- Step 1: open/save is byte-exact, and an interrupted save never damages the original.
- Step 2: wrapping, undo, and smooth typing in a file at the size limit.
- Step 3: hostile files (HTML, escape codes, unsafe links) do nothing. Step 5: kill the app and recover the text.
- Step 6: oversized, corrupt and network-path images are refused.
- Step 7: programs, scripts, playlists, network paths and symbolic links are never handed to a player, whatever the file calls them.

## Who builds it
Agents run side by side in herdr, following `docs/CONTRACT.md` (file ownership, APIs, edge cases, review).
- **Wave 1, steps 1 to 3:** lead plus two workers, one for the editor and one for Preview. They are the two biggest parts and share almost nothing. This wave ends with a usable app, so steps 1 to 3 are checked together.
- **Wave 2, step 4:** lead plus the same two workers.
- **Waves 3 to 5, steps 5, 6 and 7:** one agent each, because the work sits in the same files. The lead builds them, and one reviewer in its own pane checks the result.

## Known limits
- **Pictures:** only images on a line of their own or in a table cell become pictures, at most 50 in one table. Images inside a sentence, a footnote or a block larger than 16 KB show their text. So do HTML `<img>` tags and absolute paths. Animated GIFs show the first frame.
- **SVG:** embedded pictures and HTML, patterns, arrow heads made with markers, text along a line and letters outside the built-in fonts are not drawn. Such a file shows its text and the reason. Shadows and other filters are left out. Text uses the built-in Go fonts, so it looks a little different than in a browser.
- **Mermaid:** groups (`subgraph`), rare box shapes, `box`, `create` and `destroy` in sequence diagrams, and all other types such as pie or gantt show their source. So do charts with over 150 boxes or 300 lines, very dense ones that would take too long, and the few whose lines would get tangled. Circles and stadiums look like rounded boxes. A drawn diagram has no `[copy]`; its source is in Edit.
- **Coarse pictures:** terminals without image support get colored blocks. With `NO_COLOR` those would show nothing, so the text is shown.
- **Block math** that is wider than the window falls back to one line, or to its source.
- **A crash can lose the last few seconds:** usually about 2, at most about 10 while typing without a pause, and 30 in files over 1 MB. Closing the terminal window normally loses nothing.
- Recovery copies are plain text on this computer. They are deleted once the text is saved or discarded.
- When two versions of a file exist, rise asks which one to keep. It shows the differences but cannot merge them. Versions with over 400,000 lines between the first and the last difference are not compared, and where two parts have too little in common, one is shown as removed and the other as added.
- If another program writes in the same instant as a save, that cannot be noticed.
- **Very large files in Preview:** 10 MB of ordinary text appears in 1 to 1.5 s. Lists inside lists, definition lists and single list items with thousands of paragraphs are the slowest: several seconds for 4 to 10 MB. It happens in the background. Hostile files, such as lists nested 200 deep, can make one key press take up to a second.
- **Code colors:** only the first screen with a long code block can lag (about 40 ms for 4 KB of Python). Blocks that take over 50 ms stay in one color. Loading chroma adds about 35 ms to every start.
- **Edit colors** look at one line at a time, so emphasis or a link that goes on in the next line is not colored.
- The outline lists the first 5,000 headings.
- **Dropped files:** only terminals that paste the path of a dropped file, and only Markdown and text files on this computer.
- **Replies of the terminal:** rise asks the terminal what it can do, and the reply comes in like typing. If a pause cuts it in two, `internal/app/answer.go` still recognizes the rest, also after the first character, which looks like the `Esc` key. Keys in doubt are kept for at most a second and then typed, so nothing is lost. Two gaps are left: text that a program (not a person) types right after `Esc` is swallowed if it looks exactly like a reply. And one case cannot be seen, since Bubble Tea does not report it: a longer reply cut between its last two characters leaves a `\`. Such replies come only when Preview shows its first picture, where a `\` does nothing. When the window gets the focus, a code cut after its second character leaves an `I`.
- **Held keys:** a key that answers a question or opens something from the file list does not go on in the text when it is held. If it is let go right after its first repeat, one letter can appear, since that looks the same as typing it.
- **Piped text** is not kept when rise ends, unless you save it. Windows PowerShell 5 damages letters outside plain English before rise gets them; the README has the fix.
- **Aligning a table** does nothing when one very long cell would fill the file with spaces, above 5,000 rows, when a row ends in an escaped bar, or when the table starts on the line of a definition. It also does nothing if a line above that cannot be aligned may belong to the same table.
- **Video and audio** in HTML tags such as `<video>` are shown as text.
- **Huge blocks in Preview:** a single paragraph, quote or list item is cut in two after 1 MB or 100,000 lines. Files made to waste memory can still take several hundred MB for a while, and a file that is one 10 MB line of tabs or unusual characters up to 10 seconds to open.
- The released programs are not signed, so Windows and macOS warn about them once.
- Settings changed by another program apply at the next start, or at once if the settings file is open in rise.
- **One enormous line:** a line of several MB that is not plain English text is slow to open and to resize (2 s for 5 MB). Normal files are not affected.
- Extreme documents end with "Preview stops here" or show markup as text. The limits are in `internal/preview`.
- Saving replaces the file, so other hard links to it keep the old text.
- **File list:** stops after 5,000 files, 12 folders deep, or 5 seconds, and says so. On a whole drive, files can therefore be missing.
- macOS and Linux get the automated tests on GitHub. By hand, Linux was tried briefly in WSL, and macOS not at all.

## Decisions
- **Speed and memory:** the app must feel instant and stay light. Targets: everyday files open and switch views without a visible wait, no key press takes over 16 ms, and memory stays under about 50 MB. Preview lays out only what is near the screen.
- **Code colors:** chroma, mapped to the 16 terminal colors. Tree-sitter was rejected because its Go version needs a C compiler and one grammar per language.
- **Shortcuts:** standard keys, no Vim mode: `Ctrl+S` save, `Ctrl+F` find, `Ctrl+Z`/`Ctrl+Y` undo/redo, `Ctrl+C`/`Ctrl+X`/`Ctrl+V` clipboard, `Ctrl+Q` quit, `Ctrl+O` open, `Ctrl+N`/`Ctrl+W` new and close tab, `Ctrl+PgUp`/`Ctrl+PgDn` and `Alt+1` to `9` switch tabs, `Ctrl+R` replace, `Ctrl+L` headings, `Ctrl+P` commands. These work in terminals; where one reserves a key (such as `Ctrl+Tab`), we pick another and list it in the keymap help.
- **Tabs and links:** a file opens in its own tab, and a file already open is shown instead of opened twice. Links to local files open a tab too.
- **Changes on disk:** open files are checked every 3 seconds and when the terminal gets focus. A tab without unsaved text takes the new contents, and `Ctrl+Z` undoes that. Otherwise the tab is only marked, and `Ctrl+S` asks: overwrite, reload or save under another name. A question never opens by itself, since the next key typed would answer it. Every save first compares the whole file with what rise last saw.
- **Recovery copies:** written in the background 2 seconds after the last change, and at least every 10 seconds while typing. Files over 1 MB, and retries after a failed copy, wait 30 seconds. Kept in `%LOCALAPPDATA%\rise\recovery` (the settings folder on macOS and Linux), one locked folder for each running rise. A folder whose lock is free was left by a crash, and is offered at the next start. Restored text counts as unsaved, and the file itself is not touched.
- **Auto-save:** off by default, set in the command palette or with `auto_save`. It saves 1.5 seconds after the last change. It leaves new, deleted and conflicting files and the settings file to the user.
- **Pictures:** loaded one at a time in the background, first what is on the screen, then a page around it. Limits: 20 MB per file, 24 million pixels, 200 MB while decoding, 100 scans in a JPEG. Only a copy that fits the window is kept, 32 MB in total. An image that cannot be shown says why, except for web and network addresses, which are never opened. Phone photos are turned the right way up. The words of an image stay below its picture.
- **SVG** has its own small renderer in `internal/picture/svg`. The library we tried put centered text in the wrong place and had no limit on its work. Ours counts every step, stops at a limit or after 5 seconds, opens nothing and ignores scripts. See-through drawings get a white background (black if they are nearly white), or they would vanish on a dark terminal.
- **Video and audio** (wave 5) are not played inside rise: a decoder would be far bigger than the app and a target for harmful files. rise reads only the name and size, and hands the file to the default player when the user asks. Only a fixed list of types is allowed (such as `.mp4`, `.webm`, `.mkv`, `.mov`, `.mp3`, `.wav`, `.ogg`, `.flac`, `.m4a`), with the same path checks as images. Playlists and Windows Media files (`.wmv`, `.wma`, `.asf`) are left out, since they can point to web addresses. A bug in the player itself is outside our control.
- **Headings in Preview** never show their `#` signs. The levels differ by the line below (double, single, dotted), then bold only, then bold and italic. Levels 5 and 6 look the same.
- **Preview can do three things to click on:** links, check boxes, and `[copy]` on fenced code. `Tab` and `Enter` reach all of them. Ticking a box changes one letter of the source, as one undo step. Copied code loses characters that cannot be seen, and its last line ending, so a shell does not run it at once.
- **Aligning tables** happens only when asked (`Ctrl+T`), so rise never changes text by itself.
- **Start without a file** (v2): a list of the Markdown files in the folder and the folders in it, like Glow, newest first. A file opens in Preview (an empty one in Edit), and `Esc` goes back; from Edit only while nothing has been typed. It replaces reopening the last tabs by itself. Only this list is limited to Markdown; any text file named on the command line opens. Links and junctions are not followed, so the search stays inside the folder. A file that was only read from the list does not stay as a tab.
- **Reopening tabs:** `T` in the file list opens the tabs of the window that was closed last, with their places. The start waits at most 2 seconds for them. A file that cannot be opened is mentioned once and tried again at the next 5 starts, since its drive may only be unplugged. `restore_tabs` turns it off. Files named on the command line are opened alone.
- **First view** (v2): an existing Markdown file with text opens in Preview, wherever it is opened from, since most files are opened to be read. New, empty and other text files open in Edit, and so does text restored after a crash. Once the reader has scrolled, `Ctrl+E` moves the cursor along if it would be off the screen, since typing would otherwise go to the start of the file. Tabs of the last time keep their view.
- **Mermaid** (v2, step 8, plan agreed on 2027-01-01): `internal/mermaid` draws flowcharts in all four directions (boxes, rounded boxes, decisions, cylinders, labels, dotted and thick arrows, loops back) and sequence diagrams (arrows, notes, active people, `loop`, `alt`, `opt`, `par`, `critical`, `break`, numbers).
  - All or nothing: whatever is not known for sure shows the source and "Not drawn: ..." with the reason.
  - A left-to-right chart that is too wide is tried from top to bottom. Texts are wrapped before that.
  - Checked against the grammar of Mermaid 11.12. Differences on purpose: `*` and `_` are marks only in texts within `` "`...`" ``, as its documentation says (Mermaid takes them from all texts of boxes and lines, so `__init__` would lose its signs); a `#` inside a message is shown (Mermaid cuts the text there, which loses "issue #5"), and a line that starts with `x--` or `o--` is refused, since Mermaid reads the letter as an arrow head and the writer most likely meant a box.
  - Where two lines cross, the vertical one is drawn through and the other seems to pass below it. `┼` means that lines are joined, except at the edge of a frame such as `loop` in a sequence diagram: it leads nowhere, and with gaps it looked broken to the user. Labels of frames and texts of messages stand beside the lifelines, so that these are not cut.
  - Colors, links and scripts in a diagram are ignored. Size, number of parts and work are limited: `mermaid.MaxWork` for one diagram, and three times that for all diagrams in one section of Preview. Work is paid for before it is done.
  - The tests read the finished picture, follow every line from box to box, and compare that with the source.
- **Differences** (v2): `V` in the question about two versions, and in the one after a crash, shows them on a page of their own that can change nothing. The comparison is our own (`internal/textdiff`), with limits on time and memory. If the file changes meanwhile, it is compared again, and overwriting only ever hits the version the user was asked about. No merging.
- **Code in a sentence** (v2) is green and italic in Preview, without backticks. They stay only where the look alone could not tell, such as code made of spaces or `NO_COLOR`.
- **Pictures in tables** (v2) are drawn in their cells if every picture column gets at least 30 cells. Otherwise the cells hold numbers and the pictures follow below the table.
- **Web addresses** of web pictures, and of links around a picture, are cut to their site if they are over 40 bytes long. Other links show the whole address. An address with `@` or `\` is always shown whole, since it can hide the real site.
- **`--print`** (v2) uses the colors of Preview, but only when it writes to a terminal and `NO_COLOR` is not set.
- **Help** (v2): only `-h` and `--help` show it. `rise help` opens a file with that name.
- **Installing with Go** (v2): the module is `github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2`. Go demands the `/v2` from version 2 on.
- **Dropped files** cannot be told from pasted text. Preview opens them; Edit takes the path as text and offers `Ctrl+O`, since a question would be answered by the next key typed.
- **"Open with" in Explorer** is added only by `rise --register`, for this user, and never makes rise the default.
- **Releases:** pushing a tag such as `v1.0.0` builds six programs and puts them in a draft on GitHub, which you publish by hand. Version 2.0.0 contains the small update and drawn Mermaid.
- **Restored text** is never auto-saved until you save it once yourself.
- **WebP** needs `golang.org/x/image`, which you approved. Go's own library has no WebP decoder.
- **Settings** (`config.json`: `line_numbers`, `colors`, `text_width`, `images`, `auto_save`, `restore_tabs`), recent files and the last tabs are kept in `%APPDATA%\rise`, or the matching folder on macOS and Linux.
- **Git:** the project goes on GitHub, and you run every git command. At the end of each step I give you the commands to copy, with messages tagged `feat:`, `fix:`, `docs:`, `test:`, `chore:` and so on. I never run git myself.
