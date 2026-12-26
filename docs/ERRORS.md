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
