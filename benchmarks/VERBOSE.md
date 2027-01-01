| Split | Encoding | N | Original | Returned | Aggregate | Median | ≥50% | ≥80% | ≥90% | ≥95% | ≥99% | Verified |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| development | o200k_base | 16 | 141813 | 2828 | 98.01% | 98.36% | 16 | 16 | 16 | 16 | 0 | 16 |
| development | cl100k_base | 16 | 141155 | 2697 | 98.09% | 98.43% | 16 | 16 | 16 | 16 | 0 | 16 |
| validation | o200k_base | 32 | 317627 | 6525 | 97.95% | 97.80% | 32 | 32 | 32 | 32 | 0 | 32 |
| validation | cl100k_base | 32 | 316843 | 6121 | 98.07% | 97.84% | 32 | 32 | 32 | 32 | 0 | 32 |

| Capture | Path | o200k reduction | cl100k reduction | Checks |
|---|---|---:|---:|---|
| compiler-00 | tsc | 98.51% | 98.48% | pass |
| compiler-01 | cc | 96.93% | 97.23% | pass |
| compiler-02 | cc | 97.01% | 97.31% | pass |
| compiler-03 | tsc | 98.63% | 98.60% | pass |
| compiler-04 | cc | 97.16% | 97.44% | pass |
| compiler-05 | cc | 96.88% | 97.33% | pass |
| compiler-06 | tsc | 98.74% | 98.71% | pass |
| compiler-07 | cc | 97.37% | 97.62% | pass |
| compiler-08 | cc | 97.43% | 97.68% | pass |
| compiler-09 | tsc | 98.82% | 98.80% | pass |
| compiler-10 | cc | 97.23% | 97.63% | pass |
| compiler-11 | cc | 97.60% | 97.83% | pass |
| tests-00 | go-test | 98.72% | 98.72% | pass |
| tests-01 | pytest | 97.21% | 97.24% | pass |
| tests-02 | unittest | 96.88% | 97.04% | pass |
| tests-03 | go-test | 98.81% | 98.81% | pass |
| tests-04 | pytest | 97.39% | 97.42% | pass |
| tests-05 | unittest | 97.08% | 97.23% | pass |
| tests-06 | go-test | 98.88% | 98.88% | pass |
| tests-07 | pytest | 97.55% | 97.58% | pass |
| tests-08 | unittest | 97.25% | 97.40% | pass |
| tests-09 | go-test | 98.95% | 98.95% | pass |
| tests-10 | pytest | 97.69% | 97.72% | pass |
| tests-11 | unittest | 97.41% | 97.55% | pass |
| logs-00 | docker-logs | 98.73% | 98.73% | pass |
| logs-01 | docker-logs | 97.68% | 97.68% | pass |
| logs-02 | docker-logs | 98.47% | 98.56% | pass |
| logs-03 | docker-logs | 98.78% | 98.78% | pass |
| logs-04 | docker-logs | 97.76% | 97.76% | pass |
| logs-05 | docker-logs | 98.53% | 98.61% | pass |
| logs-06 | docker-logs | 98.50% | 98.62% | pass |
| logs-07 | docker-logs | 97.84% | 97.84% | pass |
| logs-08 | docker-logs | 98.58% | 98.66% | pass |
| logs-09 | docker-logs | 98.86% | 98.86% | pass |
| logs-10 | docker-logs | 97.91% | 97.91% | pass |
| logs-11 | docker-logs | 98.58% | 98.70% | pass |
| diff-00 | git-diff | 98.32% | 98.39% | pass |
| diff-01 | git-diff | 96.36% | 96.62% | pass |
| diff-02 | git-diff | 98.40% | 98.47% | pass |
| diff-03 | git-diff | 97.83% | 97.97% | pass |
| diff-04 | git-diff | 98.47% | 98.54% | pass |
| diff-05 | git-diff | 96.68% | 96.91% | pass |
| diff-06 | git-diff | 98.53% | 98.60% | pass |
| diff-07 | git-diff | 98.02% | 98.15% | pass |
| diff-08 | git-diff | 98.60% | 98.66% | pass |
| diff-09 | git-diff | 96.93% | 97.14% | pass |
| diff-10 | git-diff | 98.13% | 98.25% | pass |
| diff-11 | git-diff | 97.04% | 97.24% | pass |
