---
id: flag-check-reads-several-sources-and-patterns
type: decision
status: accepted
date: 2026-12-01
summary: The refs flag check reads flags from a list of directories and recognises, beside standard flag definitions, whatever definition patterns the config adds.
features: []
tags: [config]
files: [internal/kb/config.go, internal/kb/refs.go]
tests: [TestRefs_FlagsAreReadFromEverySourceAndByConfiguredPatterns, TestLoadConfig_RejectsAFlagPatternThatCannotNameAFlag]
refs: []
supersedes: []
---
**Context.** `refs.flags` checked a backticked `<binary> -flag` token against one directory's
standard-library `flag` definitions. A consumer's binary grew subcommands whose flags live in a
second package and are declared as rows of a table, not through `flag`. Every documented example
of such a command failed the check, and the only ways round it were a fenced block or splitting
the backticked span. Nothing recorded the single directory or the single definition shape as a
choice; both were what the first consumer happened to need.

**Options.** (A) A whitelist of flag names in the config — a second list to keep in step with
the code, which is what the check exists to avoid. (B) Skip a token whose word after the binary
is not a flag — every subcommand example would go unchecked. (C) `refs.flags.sources`, a list of
directories beside `source`, and `refs.flags.patterns`, regular expressions that name a flag in
their first capture group, added to the built-in standard-library pattern.

**Decision.** C. `source` keeps its meaning and is merged with `sources`. A pattern that does not
compile or has no capture group fails the config load. `-h` and `-help` always pass, because the
`flag` package answers them without a definition.

**Consequences.** Flags from every source form one set: a flag one subcommand defines passes on
any command line of the binary, so the check catches a flag that exists nowhere, not one used on
the wrong subcommand. How a consumer declares its flags is a regular expression in its `kb.yaml`,
not code here.
