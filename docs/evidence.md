# Evidence contract

TokenSaver keeps two promises separate: how far a path can be trusted to keep
the original, and how complete one response is. Both live in
`internal/evidence`.

## Classes

| Class | Meaning | Paths |
| --- | --- | --- |
| lossless | The original content can be reconstructed exactly | `read`, `generic`, `pack`, `recall` |
| evidence-preserving | Every required fact survives under a defined contract, checked by the guard before the view is shown | `analyze`, `filter` |
| targeted | Returns exactly the evidence the request named | `select` |
| heuristic | Selects by a relevance estimate and discloses the cut | `compact` (Compact and Focus) |
| incomplete | Evidence cannot fit or cannot be obtained, reported plainly | refusals, budget errors, recall failures |

Heuristic and incomplete output is never presented as exhaustive evidence.
A path that is not in the table is treated as incomplete.

## Status

`evidence.Status` carries `Class`, `Complete`, `Exact`, `Truncated`,
`Recoverable`, `OriginalBytes`, `ReturnedBytes`, `OmittedLines` and
`OmittedRecords`. It is derived from state the code already tracks, never
tracked a second time:

- `condense.Writer.Evidence(text)` — a lossless writer is complete unless it
  overflowed; a heuristic writer is complete only while it did not clip.
- `analyze.Result.Evidence(raw)` — a cut reducer is truncated, recoverable
  when it returned the full text or the unfolded findings.
- `run.Summary.Evidence` — built by `summarize` from the sizes, the path and
  whether the raw output is stored; `pack` is reversible and not a cut.

`Status.Warning()` returns a one-line disclosure when completeness affects the
answer and nothing when the response is complete. Callers that already print
their own disclosure (a recall hint, an omission marker) keep that text and do
not duplicate this sentence, so metadata stays out of model-visible output when
it adds no information.

## Conservative fallback

When the rule for a path cannot guarantee its evidence, the response falls
back to something more complete rather than the reduced view:

1. The guard replaces a reduction with the raw output when a distinct
   diagnostic would disappear (`guard.Hides`).
2. An analyzer that does not recognise the output returns an empty result and
   the lossless generic path prints the captured bytes.
3. A cut result with no way back (recall store disabled or failing) is printed
   whole.
4. Output past the lossless ceiling or the output budget is refused with a
   pointer to a narrower request (match, range, columns, pagination).
5. No path invents omitted content, implies an incomplete search found every
   match, or turns a failed command into an apparently successful one.
