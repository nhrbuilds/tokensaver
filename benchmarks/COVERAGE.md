# Coverage audit

What tokensaver does with the command families the project plan lists. The
table below is generated from the real decision pipeline by
`go test ./cmd/tokensaver -run TestCoverageAudit`; regenerate it with
`-update`. Every command moves through the same order the runner uses: an
analyzer when one claims the command, a built-in TOML filter otherwise, the
generic condenser for a known verbose family, or lossless passthrough when
nothing covers it.

Support kinds:

- **analyzer** — a structured reducer in `internal/analyze`; when it does not
  recognise a particular output it returns empty and the runner falls through
  to the filter or generic path.
- **filter** — a built-in TOML filter in `internal/filters/builtin`.
- **generic** — the generic condenser family list in `internal/filters/policy.go`.
- **passthrough** — not covered: the command's output is never changed.

## Command families

<!-- BEGIN GENERATED: coverage table -->
| Family | Command | Support | Name | Fixture | Raw bytes | Returned bytes | Change |
| --- | --- | --- | --- | --- | ---: | ---: | ---: |
| git | `git status` | analyzer | git-status | - | - | - | - |
| git | `git log` | analyzer | git-log | - | - | - | - |
| git | `git diff` | analyzer | git-diff | - | - | - | - |
| git | `git show HEAD` | analyzer | git-diff | - | - | - | - |
| git | `git blame src/a.go` | passthrough | - | - | - | - | - |
| js/ts | `npm install` | analyzer | npm-install | - | - | - | - |
| js/ts | `tsc` | analyzer | tsc | - | - | - | - |
| js/ts | `eslint src` | analyzer | eslint | - | - | - | - |
| js/ts | `jest` | analyzer | jest | - | - | - | - |
| js/ts | `vitest` | generic | - | - | - | - | - |
| js/ts | `playwright test` | filter | playwright-test | - | - | - | - |
| js/ts | `next build` | filter | next-build | - | - | - | - |
| python | `pytest` | analyzer | pytest | pytest-collection.out | 1145 | 1019 | -11.0% |
| python | `python -m unittest -v tests` | analyzer | unittest | - | - | - | - |
| python | `mypy src` | analyzer | mypy | mypy.out | 401 | 400 | -0.2% |
| python | `ruff check` | analyzer | ruff | - | - | - | - |
| python | `pip install -r requirements.txt` | analyzer | pip-install | - | - | - | - |
| python | `poetry install` | analyzer | pip-install | - | - | - | - |
| go | `go build ./...` | analyzer | go-build | - | - | - | - |
| go | `go test -v ./...` | analyzer | go-test | - | - | - | - |
| go | `go vet ./...` | analyzer | go-vet | - | - | - | - |
| go | `go mod tidy` | generic | - | - | - | - | - |
| go | `golangci-lint run` | analyzer | golangci-lint | - | - | - | - |
| rust | `cargo build` | analyzer | cargo-build | - | - | - | - |
| rust | `cargo test` | analyzer | cargo-test | - | - | - | - |
| rust | `cargo clippy` | analyzer | cargo-build | - | - | - | - |
| php | `phpunit` | analyzer | phpunit | - | - | - | - |
| php | `composer install` | passthrough | - | - | - | - | - |
| ruby | `rspec` | analyzer | rspec | - | - | - | - |
| ruby | `rubocop` | analyzer | rubocop | - | - | - | - |
| ruby | `bundle install` | passthrough | - | - | - | - | - |
| java/kotlin/android | `mvn test` | analyzer | maven | maven-build.out | 907 | 396 | -56.3% |
| java/kotlin/android | `gradle test` | analyzer | gradle | - | - | - | - |
| dotnet | `dotnet build` | analyzer | dotnet-build | - | - | - | - |
| dotnet | `dotnet test` | analyzer | dotnet-test | - | - | - | - |
| c/c++ | `gcc -Wall -c x.c` | analyzer | cc | - | - | - | - |
| c/c++ | `clang -Wall -c x.c` | analyzer | cc | - | - | - | - |
| c/c++ | `cmake --build build` | analyzer | cmake | - | - | - | - |
| c/c++ | `make` | analyzer | make | - | - | - | - |
| c/c++ | `ninja` | analyzer | ninja | - | - | - | - |
| dart/flutter | `dart analyze` | passthrough | - | - | - | - | - |
| dart/flutter | `flutter test` | passthrough | - | - | - | - | - |
| swift | `swift build` | analyzer | swift | - | - | - | - |
| infra | `docker build .` | analyzer | docker-build | - | - | - | - |
| infra | `docker ps` | analyzer | docker-ps | - | - | - | - |
| infra | `docker compose ps` | analyzer | compose-ps | - | - | - | - |
| infra | `kubectl get pods` | filter | kubectl-get | - | - | - | - |
| infra | `kubectl logs shop` | analyzer | kubectl-logs | - | - | - | - |
| infra | `terraform plan` | filter | terraform-plan | - | - | - | - |
| infra | `terraform validate` | analyzer | terraform-validate | terraform-validate.out | 375 | 163 | -56.5% |
| infra | `ansible-playbook site.yml` | analyzer | ansible | - | - | - | - |
| shell/filesystem | `ls -la` | generic | - | - | - | - | - |
| shell/filesystem | `tree` | analyzer | tree | - | - | - | - |
| shell/filesystem | `find . -name x` | analyzer | find | - | - | - | - |
| shell/filesystem | `grep -rn x .` | analyzer | grep | - | - | - | - |
| shell/filesystem | `rg x` | analyzer | grep | - | - | - | - |
| shell/filesystem | `du -sh .` | filter | du | - | - | - | - |
| formats | `jq . data.json` | filter | jq | - | - | - | - |
| formats | `tail -n 20 access.log` | passthrough | - | access-log.out | 766 | - | - |
| formats | `cat file.txt` | passthrough | - | - | - | - | - |

Support counts: 44 analyzer, 6 filter, 3 generic, 7 passthrough.
<!-- END GENERATED: coverage table -->

## Known gaps (priority order from the plan)

1. Maven — analyzer `maven`; fixture `benchmarks/coverage/maven-build.out`
   (907 -> 382 bytes). The guard verifies the maven view exactly
   (`guard.SameMaven`), so the reduction is no longer replaced by raw output.
2. mypy — analyzer `mypy`; fixture `benchmarks/coverage/mypy.out`
   (401 -> 400 bytes): it keeps every finding and barely shrinks this sample.
3. pytest collection errors — analyzer `pytest`; fixture
   `benchmarks/coverage/pytest-collection.out` (1145 -> 1019 bytes).
4. Application and access logs — no built-in analyzer or filter: `tail` over
   an access log stays passthrough (fixture `benchmarks/coverage/access-log.out`).
   Docker and kubectl logs have analyzers; the `log` MCP op and
   `tokensaver filter --diagnostics` are the opt-in reductions.
5. Filesystem listings — analyzers `tree`, `find`, `grep`; `ls -la` is on the
   generic family list; `du` is a filter.
6. Shell output — the generic condenser and `run`; no analyzer.
7. Terraform — filter `terraform-plan`; analyzer `terraform-validate` reads
   the injected `-json` report (fixture
   `benchmarks/coverage/terraform-validate.out`, 375 -> 163 bytes) and a plain
   success line passes through.
8. Other high-volume unsupported workflows, the passthrough rows of the table:
   `git blame`, `composer install`, `bundle install`, `dart analyze`,
   `flutter test`, `cat` and a non-verbose `python -m unittest`.

## Language intelligence

Source queries (`symbols`, `refs`, `locate`, `select`, `json`, `brief`) work
from two layers:

| Layer | Languages | What it does |
| --- | --- | --- |
| Go AST | `.go` | Exact declarations and references via `go/parser`. |
| Tree-sitter grammars | bash, blade, c, c_sharp, cpp, dart, java, javascript, kotlin, lua, php, python, ruby, rust, swift, tsx, typescript, vue | Declaration and reference extraction where the grammar recognises the construct; unmatched constructs stay literal text. |
| Literal text | every recognised source path, including `.razor` and `.cshtml` | Line-level literal search with exact line numbers. |

Not supported: type inference, overload resolution, call-graph semantics,
conditional-compilation evaluation and macro expansion. A recognised filename
alone never claims semantic understanding; output labels say "where
recognized" or "possible helpers" when extraction is heuristic.
