# Open regression priority

The 30 open historical records from the frozen regression manifest,
ordered by missing evidence, wrong reasoning, ambiguous questions,
formatting and other causes. Within a tier, deterministic
reproductions and retry-related records come first. The manifest and
its original graders stay unchanged; this report is read-only over
them.

| Priority | Id | Tier | Failure type | Plan category | Status | Retry |
| ---: | --- | --- | --- | --- | --- | --- |
| 1 | config-focus-unguided | missing evidence | tool-misuse | configuration-lookup | evidence-incomplete | yes |
| 2 | mcp-column-lookup-recovery | missing evidence | recovery-failure | mcp-recovery | evidence-incomplete | yes |
| 3 | mcp-focus-initial-config-retry | missing evidence | tool-misuse | mcp-recovery | evidence-incomplete | yes |
| 4 | mcp-focus-initial-diagnosis-retry | missing evidence | tool-misuse | mcp-recovery | evidence-incomplete | yes |
| 5 | mcp-focus-unguided-diagnosis | missing evidence | recovery-failure | mcp-recovery | evidence-incomplete | yes |
| 6 | mcp-opencode-focus-call-errors | missing evidence | recovery-failure | mcp-recovery | evidence-incomplete | yes |
| 7 | config-values-versions | missing evidence | model-reasoning | configuration-lookup | evidence-incomplete | no |
| 8 | grouped-path-listing | missing evidence | incorrect-selection | grouped-path | evidence-incomplete | no |
| 9 | migration-delay-units | missing evidence | model-reasoning | migration | evidence-incomplete | no |
| 10 | smaller-bisect-insert | missing evidence | model-reasoning | smaller-client | evidence-incomplete | no |
| 11 | smaller-deploy-log | missing evidence | model-reasoning | smaller-client | evidence-incomplete | no |
| 12 | smaller-migration-inventory | missing evidence | model-reasoning | smaller-client | evidence-incomplete | no |
| 13 | smaller-reader-go-seek | missing evidence | model-reasoning | smaller-client | evidence-incomplete | no |
| 14 | codex-exhaustive-job-count | wrong reasoning | model-reasoning | exhaustive-listing | documented | no |
| 15 | codex-runtime-state-bucket | wrong reasoning | model-reasoning | runtime-state | documented | no |
| 16 | codex-runtime-state-ring | wrong reasoning | model-reasoning | runtime-state | documented | no |
| 17 | runtime-state-ring | wrong reasoning | model-reasoning | runtime-state | documented | no |
| 18 | exact-format-build-suffix | ambiguous questions | ambiguous-question | exact-format | documented | no |
| 19 | exact-format-navigation-status | ambiguous questions | ambiguous-question | exact-format | documented | no |
| 20 | exhaustive-post-legacy-prefix | ambiguous questions | ambiguous-question | exhaustive-listing | documented | no |
| 21 | preloaded-navigation-fallback | ambiguous questions | ambiguous-question | preloaded-correctness | documented | no |
| 22 | exact-format-implementation-priority | formatting | formatting | exact-format | documented | no |
| 23 | exact-format-implementation-sale | formatting | formatting | exact-format | documented | no |
| 24 | exact-format-testfix-average | formatting | formatting | exact-format | documented | no |
| 25 | exact-format-testfix-balance | formatting | formatting | exact-format | documented | no |
| 26 | exact-format-testfix-discount | formatting | formatting | exact-format | documented | no |
| 27 | exact-format-testfix-subtotal | formatting | formatting | exact-format | documented | no |
| 28 | focus-diff-limit | formatting | formatting | focus-correctness | documented | no |
| 29 | focus-diff-workers | formatting | formatting | focus-correctness | documented | no |
| 30 | preloaded-diff-limit | formatting | formatting | preloaded-correctness | documented | no |

Total open records: 30.
