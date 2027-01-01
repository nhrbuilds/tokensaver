---
name: Filter proposal
about: Propose a new built-in filter
labels: filter
---

**Command and typical invocation**

**What does its raw output look like?**
Generate a representative sample yourself with synthetic data. Redact
sensitive details. Please do not paste fixtures from other projects.

**What would the condensed output keep?**
Which lines must an agent still see, and why?

**Proposed TOML**
Write the rules and regular expressions from scratch. Include at least one `[[tests.NAME]]` fixture. See CONTRIBUTING.md for the
pipeline order and the TOML backslash rule.

**Reduction**
Run the filter over the sample and state the raw and returned byte counts.
