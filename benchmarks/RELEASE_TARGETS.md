# Release targets

Engineering targets from the project plan, compared with recorded
evidence. Targets are not weakened; when a target is unreachable or no
qualifying recording exists, the observed result is reported as unknown
or unverified. Recorded historical samples are distinguished from the
live 288-session release gate, which has not been run.

| Target | Threshold | Observed | Status | Evidence and limitation |
| --- | ---: | ---: | --- | --- |
| Deterministic evidence preservation | 100% | 100.00% | met | Complete checks only (holdout-exhaustive-after-fixes.json, not a release gate): 20 of 20 synthetic cases preserved every record; incomplete: none. 9 of them returned the raw output unchanged, so they test no reducer. Not counted here, because they are sampled checks of hand-picked facts: 170 observations from historical holdouts, 138 unique input hashes and 139 distinct input/fact-hash pairs across 4 files, 0 lost facts (holdout-first.json keeps the one historical lost fact that was fixed) |
| Known unresolved correctness regressions | 0 | 30 | not met | 0 deterministic records are unresolved across 32 frozen entries; the 30 open records are model-dependent historical failures kept documented or evidence-incomplete |
| Paired accuracy regressions | 0 | 0 | met | Historical paired sample (not the release gate): 24 tasks, 2 agents; the live 288-session release study has not been run |
| Paired exact-format regressions | 0 | 0 | met | Historical paired sample (not the release gate): exact-format answers in the recorded workflow sample |
| Useful workflow coverage | ≥90% | 59.50% | not met | Historical paired sample (not the release gate): weighted correct-and-cheaper task success over the total planned weight; unrecorded families (bug-diagnosis, multi-file-change, infrastructure; 18% of the weight) count as not covered |
| Aggregate whole-session savings | ≥90% | 61.72% | not met | Historical paired sample (not the release gate); live release study not run; Layer B holdout (sampled checks of hand-picked facts) recorded a 19.88% reduction with older code (SUITE.md has the rerun) across 118 workloads and 28 families with 0 lost facts, plus a separate fresh unseen holdout of 12 workloads across 3 families with 0 lost facts |
| Median whole-session savings | ≥90% | 53.85% | not met | Historical paired sample (not the release gate): median of per-task savings |
| Correct tasks saving at least 90% | ≥80% | 0.00% | not met | Historical paired sample (not the release gate): 0 of 24 recorded paired tasks saved at least 90% |
| Tasks with negative savings | ≤5% | 8.33% | not met | Historical paired sample (not the release gate): 2 of 24 recorded paired tasks used more tokens after optimization |
| Failed MCP calls | <5% | 42.08% | not met | Historical OpenCode sample (not the release gate): 404 MCP calls, 170 failed for model subq/subq-savant-1.5 with nonzero reported cost 0.2168; the recorded study note says it is not the release gate |
| Repeated identical failures | <1% | unknown | unverified | unknown: the historical OpenCode sample records total repeated requests only, not failure-specific repeated identical failures |
| Invalid recovery suggestions | 0 | unknown | unverified | unknown: no recorded sample of recovery suggestions; the counting and wording are pinned by internal/server/retry_test.go and internal/analytics/recovered_test.go |
| Benchmark provenance validation | 100% | unknown | unverified | unknown: no current modern release recording to validate; the validator accept and reject paths are covered by benchmarks/test_provenance.py |
| Supported client setup success | 100% of verified configurations | unknown | unverified | unverified: no auditable configuration test artifact. Configuration parsing and installers are covered by repository tests for 7 clients (Claude Code, Codex, Gemini, Copilot, OpenCode, Kiro, Vibe); client discovery is covered by desktop agent tests; real tool invocation has no current live recording. Cursor configuration is generated only |

3 of 14 targets are met, 7 are not met
and 4 are unverified by current evidence. Unverified
rows are not counted as met. The live 288-session release study is the
missing evidence for most session-level targets.
