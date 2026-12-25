# Handoff: wave 1, paused 2026-12-26

Delete this file when wave 1 is finished. The workers' own notes, `.agents/editor-handoff.md` and `.agents/preview-handoff.md`, have more detail but are not committed.

## State

- The app builds for Windows, macOS and Linux. `gofmt` and `go vet` are clean.
- Tests pass for `app`, `fileio`, `platform`, `term` and `editor`. **`preview` fails 4 tests.**
- `rise --print` gave the right output on a small sample. **The full-screen app has never been opened in a real terminal.**
- No cross-review has happened. Nobody has reviewed any code.

## Known problems

1. **Real bug:** 1 MB of `[a]: b` lines keeps `preview.Render` busy for over 52 s, and it cannot be canceled. The time goes into goldmark's link reference parsing. Bound it in `internal/preview/parse.go`, the way `tables` wraps the table transformer. The other 24 `TestHostileSpeed` cases have no result yet.
2. **Probably wrong expected values, to be checked one by one:** `TestDeepNesting`, `TestLinks/escape_by_entity`, `TestTables` (width 18), `TestSnapshots` (width 80).
3. **Slow tests:** `app` takes about 31 s (cause unknown) and `editor` about 16 s. Aim for about 10 s without dropping cases.
4. **No 25 MB numbers:** benchmarks exist for both views, but no result has been read. The editor's target is under 16 ms per key.

## Next steps

1. Start the panes and both workers as `docs/CONTRACT.md` section 10 says. Tell each to read its handoff note, then finish its tests, benchmarks and report.
2. Lead: find out why the `app` tests are slow, then run `go mod tidy` once both workers are done.
3. Cross-review, fixes, then a real run (contract section 8). Look hard at pasting, the clipboard, resizing, and whether herdr or Windows Terminal takes any of our keys.
4. Final report to the user, then remove this file and update the status in `CLAUDE.md`.

## Decide or mention at the end of wave 1

- Saving does not yet notice that another program changed the file. That is step 5; until then a save overwrites the other change.
- Code blocks have one color: a highlighter needs a new dependency, so ask the user in wave 2.
- Typing a letter and deleting it leaves the file marked unsaved.
- The module is named `rise`, so `go install` from GitHub needs a rename once the repository address is known.
