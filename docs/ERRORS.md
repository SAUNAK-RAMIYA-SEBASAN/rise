# Error log

Mistakes made on this project and the rule that prevents each one. Loaded into every session through `CLAUDE.md`, so keep entries short.

**When to add one:** a bug that got past a check, a wrong assumption about a library, a command that failed for a non-obvious reason, or a correction from the user. Skip typos and expected test failures.

**How:** newest first, using the format below. If a mistake is already here, strengthen its rule instead of adding a duplicate. Remove entries that no longer apply, such as after a library upgrade.

```
## YYYY-MM-DD: short title
- Happened: what went wrong
- Cause: the real reason, not the symptom
- Rule: what to do from now on
- Guard: the test that catches it, or "none"
```

---

## 2027-01-02: Right by the tests, but it looked broken
- Happened: in a sequence diagram, the label of an `alt` frame cut through the lines of the people, so the arrows seemed to lead nowhere. The user found it, after the lead had seen the same picture and called it right.
- Cause: the tests and the reviewer checked what a drawing means, and the lead looked only for that too.
- Rule: when looking at a drawing, also ask whether somebody who has never seen it would take it for broken: cut lines, gaps, ends that touch nothing.
- Guard: `TestTextsInSequences`, which now fails if a lifeline is cut

## 2027-01-01: Tested the largest diagrams, not the slowest
- Happened: a chart of 1.6 KB took over a second to refuse, and a jump to several of them 4.7 s. The reviewer found it, after the lead had called the slowest case 0.1 s.
- Cause: the tests used the most boxes and lines, but the slow charts are smaller and denser, and are tried up to 24 times. The limit counted bytes of source, which says little about work.
- Rule: limit the work itself, for all tries together and for everything done at once. Look for the slowest input by varying size and density, not only at the limits.
- Guard: `TestLargest` in `internal/mermaid`, `TestManyDiagrams` in `internal/preview`

## 2027-01-01: A check of the picture did not check everything in it
- Happened: dotted and thick lines looked like ordinary ones from top to bottom, though 3,000 random charts were read back without an error.
- Cause: the test compared where lines lead, but not their style, and nothing said what it leaves out.
- Rule: when a test reads back a result, list everything the input can say, and compare each of them or write down what is missing.
- Guard: `TestLinesLeadWhereTheyShould`, which now compares styles, shapes and texts too

## 2027-01-01: A time limit of one tick passed only on Windows
- Happened: the Linux CI run failed with "the search never ends", though Windows and macOS passed.
- Cause: the test gave each step 1 ns. The Windows clock often stands still that long, but on Linux the time was over before the step did anything.
- Rule: work done in timed steps must get further in every step, whatever the clock says. Test it with a step of 0, which behaves the same everywhere.
- Guard: `TestSearch` in `internal/mdfind`

## 2027-01-01: A new default made an old gap the normal way
- Happened: once files opened in Preview, reading down, `Ctrl+E` and typing put the text at the start of the file. The reviewer found it.
- Cause: switching views had always scrolled Edit without moving the cursor. It hardly showed while files opened in Edit, and the test helper still started there.
- Rule: after changing a default, walk through the whole path a user now takes, from opening to saving, and test it from the real start, not from a helper that sets the old one.
- Guard: `internal/app/firstview_test.go`

## 2027-01-01: A new screen let input through to the one behind it
- Happened: in the file list, the second half of a double click ticked a box in the file that had just opened, a held key typed into it, and a dropped file undid an edit in a hidden tab. The reviewer found all three.
- Cause: the list was added on top of the tabs, and code for keys, clicks and pasted text still asked only `m.mode`, which belongs to the hidden tab.
- Rule: when adding a screen, check every kind of input (key, held key, click, double click, paste, drop, late message) for what it does while the screen is open and just after it changes.
- Guard: `internal/app/review4_test.go`

## 2027-01-01: The terminal's answer was typed into the file
- Happened: in one window test, `My ` arrived as `yMy `.
- Cause: most likely the terminal's answer about itself, which ends in `y`, came in two pieces. Bubble Tea waits only 50 ms, then takes the rest for keys.
- Rule: do not wave away a strange result that happens once. Keep keys in doubt for a moment instead of dropping them, so that nothing typed is lost.
- Guard: `TestLateAnswer`, `TestRealAnswers`

## 2026-12-27: Preview showed source marks on purpose
- Happened: `###` and smaller headings kept their `#` signs in Preview. The user took it for a bug after v1.0.0 was published.
- Cause: the signs were meant to show the level, and nobody asked how it looks in a finished page.
- Rule: Preview shows no Markdown marks for things it understands. Look at every level or variant of a construct in a real window.
- Guard: `TestPlain`, case "headings"

## 2026-12-27: Tested hostile files at 1 MB, but 10 MB are allowed
- Happened: files that repeat one small thing took up to 3.7 GB in Preview, and a line of `\r` or tabs froze the editor for up to 27 s. The reviewer found the first ones, a sweep the rest.
- Cause: goldmark parses one block as a whole, and the tests looked at time but not memory, at a tenth of the size.
- Rule: test limits at the full file size, and measure memory too. After one such finding, sweep every construct instead of fixing the one that was named.
- Guard: `TestHostileMemory`, `TestOpenHostileLine`

## 2026-12-27: A goldmark paragraph that refuses a line loses it
- Happened: while cutting long paragraphs, a wrapper answered `Close` in `Continue`, and the text of that line would have vanished from Preview.
- Cause: goldmark has already decided that the line belongs to the paragraph, and goes on to the next one.
- Rule: end a paragraph only by a block parser that may interrupt it. After any change to the parsers, check that all text is still shown.
- Guard: `TestCutKeepsText`

## 2026-12-27: Quitting hung after piped input
- Happened: with `program | rise`, `Ctrl+Q` cleared the screen, but the program ended only after one more key. "Piping works" had already been reported.
- Cause: on Windows, Bubble Tea can stop reading only from the standard input, not from a console it opened itself. The window test looked at the screen, not at whether the program ended.
- Rule: call `platform.UseConsole` before the program starts. End every window test by checking that the process is gone.
- Guard: `TestUseConsole`, which needs a console

## 2026-12-27: Hid a warning when there was no room for it
- Happened: the file list was to say where a link leads, but left it out exactly when the target was long, which an attacker chooses.
- Cause: the text used a place that is dropped when the line is full.
- Rule: a safety note must always be visible in part. Test it with the longest value and the smallest window.
- Guard: `TestLinksInFileList`

## 2026-12-27: Refused network paths by their spelling
- Happened: a pasted `/\server\share\x.md` got past the check for `\\` and `//`, so rise would have asked a server for the file. The reviewer found it.
- Cause: Windows accepts any mix of slashes, and the check listed the bad spellings.
- Rule: allow what is known to be good (a drive letter), never list what is bad.
- Guard: `TestDroppedFiles`

## 2026-12-27: Aligning a table changed the text below it
- Happened: `Ctrl+T` turned an HTML line, a quote or a footnote under a table into table rows.
- Cause: the random test compared with goldmark, but its rows never started another kind of block.
- Rule: a random test must also produce what may come next to the thing it tests.
- Guard: `TestAlignTableMeaning`

## 2026-12-27: Pasted text was full of replacement characters in WezTerm
- Happened: text pasted by WezTerm on Windows got a `�` before each capital letter. It had been so since wave 1.
- Cause: Windows passes input on as key events, and Shift alone arrives as a NUL inside the pasted text. Tests only used clean text, and `Ctrl+V` reads the clipboard itself.
- Rule: try input in a real window of each terminal too, with capitals and symbols. A NUL in pasted text is noise: remove it.
- Guard: `TestPasteNul`

## 2026-12-27: Called SVG safe after testing only my own attacks
- Happened: the user was told that hostile SVG files always stop in time. The reviewer then found files that ran for minutes or could use up all memory.
- Cause: a work budget only covers what is counted, and the tests were written by the one who wrote the counting. Work was also paid for after it was done.
- Rule: pay before the work, also for reading text again, and keep a clock as a second limit. Don't call code for hostile files safe before somebody else has attacked it.
- Guard: `TestHostile` in `internal/picture/svg`

## 2026-12-27: Pictures looked right in tests and wrong in WezTerm
- Happened: in WezTerm on Windows every picture landed in the bottom right corner. Tests and herdr showed nothing wrong, and the user found it.
- Cause: Windows puts ConPTY between a program and its terminal. The one WezTerm brings passes pictures on at once, but tells where the cursor is only while the cursor is visible.
- Rule: look at a picture of the real window in each kind of terminal before saying that something drawn works. Reading a pane as text does not show pictures.
- Guard: `TestOrderedOutput` for the workaround, none for the look

## 2026-12-27: Background work outlived the last save
- Happened: when the program ended during a backup, the backup wrote its older text over the newest copy, and brought discarded text back.
- Cause: the two shared a lock for each write, but nothing said which one was the last.
- Rule: before final work, take the resource away from background work (`Session.Take`), not only lock it.
- Guard: `TestLateBackup`

## 2026-12-27: Checked a file header less strictly than the decoder reads it
- Happened: one extra byte in a JPEG hid that it was progressive, so a 74-byte file could take 343 MB, and a small one with many scans could decode for hours.
- Cause: our reader stopped at bytes that the decoder skips, and only the size was limited, not the work.
- Rule: a check before a decoder must accept everything the decoder accepts, and must bound time as well as memory.
- Guard: `TestCostlyJPEGs`

## 2026-12-27: Ran a git command by habit
- Happened: the lead added a read-only `git diff --stat` to a long command, although the user runs all git commands.
- Cause: long command chains were written from habit and not reread against the rules.
- Rule: no git in any command, not even read-only. To see what changed, read the files.
- Guard: none

## 2026-12-26: Tests that only passed on this computer
- Happened: the first GitHub run failed on Windows and on Linux, though the app was fine.
- Cause: a test compared a long Windows path with its short form (`RUNNER~1`), and time limits did not allow for the race detector, which had never been run.
- Rule: compare paths with `platform.SamePath` or by file name. Multiply time limits in tests by `testspeed.Slower`.
- Guard: CI

## 2026-12-26: Typed into a shell instead of the app
- Happened: a test sent its text before `rise` had started, so the text went to the shell.
- Cause: it waited a fixed 4 seconds instead of looking at the screen.
- Rule: before sending keys to a pane, wait until the screen shows the state you expect. After a mix-up, use a new pane.
- Guard: none

## 2026-12-26: Measured somebody else's process
- Happened: memory was measured for every process named `rise`, which was the user's own open window, while the build under test had not even started.
- Cause: processes were picked by name, and nothing checked that the app had started.
- Rule: pick processes by path or ID, check the screen first, and never close a `rise` you did not start.
- Guard: none

## 2026-12-26: Dialogs acted on things the user could not see
- Happened: a repeated `Ctrl+Q` or `D` answered a question before it was drawn, a late link replaced a question but left its plan to quit, and small windows hid the answers that still worked.
- Cause: a dialog and its plan (`m.then`) could change separately, and keys were handled without checking what was on the screen.
- Rule: end a dialog only through `giveUp` or `advance`, ignore late messages while one is open, and never act on a key whose effect is not visible.
- Guard: `internal/app/review_test.go`

## 2026-12-26: Background work raced the next key press
- Happened: quitting could cut off a running save, a second `Ctrl+S` was dropped, keys overtook a paste, and "Discard" threw text away before the next file had loaded.
- Cause: `Update` was written as if a `tea.Cmd` finished before the next message. Bubble Tea also does not wait for running commands when it quits.
- Rule: for every command, decide what each key does while it is still running, and never drop the user's text until its replacement is ready.
- Guard: `internal/app/race_test.go`

## 2026-12-26: Library parsers were slow on hostile input
- Happened: 1 MB of link definitions or footnotes froze Preview for 25 s or more, and a 64 KB file could use 692 MB.
- Cause: goldmark repeats work over the whole paragraph for each link, and our output size had no limit.
- Rule: test each construct repeated to 1 MB, and bound output as well as input. In inline parsers, don't call `Value` on the block reader for every match.
- Guard: `TestHostileSpeed`

## 2026-12-26: Benchmark measured the cache
- Happened: rendering 25 MB of repeated text looked more than twice as fast as it is.
- Cause: every block after the first was a cache hit.
- Rule: when a cache is involved, measure without it too.
- Guard: `BenchmarkRender25MB`

## 2026-12-26: Treated an idle worker as a finished one
- Happened: `herdr agent wait` returned while a worker was only at a permission prompt, and later while its tests ran in the background.
- Cause: `idle` and `blocked` both end the wait, and neither means the work is done.
- Rule: wait for the worker's report file, and check for `blocked` along the way. Look at workers by name: the lead's own pane is idle too while it waits.
- Guard: none

## 2026-12-25: Python crashed printing Unicode on Windows
- Happened: a script updated a file, then failed with `UnicodeEncodeError` when printing it, so a successful write looked like a failure.
- Cause: Python's console output here defaults to cp1252, which lacks characters such as `₂`.
- Rule: don't print file contents from Python scripts; read the file instead. After an error, check what was already written before retrying.
- Guard: none
