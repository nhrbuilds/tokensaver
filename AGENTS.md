# TokenSaver implementation policy

Follow [Original work](CONTRIBUTING.md#original-work) for every change.
Use external projects for ideas, documentation and observable behavior only.
Write all project code, regular expressions, filters and fixtures from scratch.
Do not import, translate or paraphrase another repository’s implementation.
Reviewed Go modules, app icons and free and open-source fonts are allowed.
Credit inspiration separately and preserve the applicable notices.

## Incremental reviews

For a code review, read the local ignored `.tokensaver/reviews/` ledger if
present. Use the last reviewed commit on the current branch as the exclusive
base after checking ancestry. Review later commits and any new staged,
unstaged or untracked work. Skip unchanged material unless needed to check a
regression, an open finding or an explicit full review. If history changed,
compare against the recorded tree and reconcile equivalent patches first.
After each review, append the exact commit range, reviewed working-file
hashes if applicable, findings, checks and gaps. Keep earlier entries.
