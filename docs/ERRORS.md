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

## 2026-12-25: Python crashed printing Unicode on Windows
- Happened: a script updated a file, then failed with `UnicodeEncodeError` when printing it, so a successful write looked like a failure.
- Cause: Python's console output here defaults to cp1252, which lacks characters such as `₂`.
- Rule: don't print file contents from Python scripts; read the file instead. After an error, check what was already written before retrying.
- Guard: none
