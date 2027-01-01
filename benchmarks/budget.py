"""Shared paid-budget enforcement and incomplete-study helpers.

The budget is client-side: it reserves room before a request and checks the
reported cost after it. It cannot interrupt a request already in flight and
cannot guarantee an absolute provider-side spending cap; only a spending limit
configured on the provider key is a hard cap.

Paid execution requires explicit opt-in. A request whose cost or token
metering is missing, invalid, negative, non-finite or outside the expected
range stops the run immediately, with every attempted request recorded and
the completed rows preserved by the caller.
"""

import math

TOKEN_COUNTS = ("input_including_cache", "output", "reasoning")
DEFAULT_RESERVE = 0.01
DEFAULT_CEILING = 0.05
RATE_LIMITS = ("provider.free-limit", "rate_limit", "RateLimitError")
INVALID_COSTS = ("missing_cost", "invalid_cost", "negative_cost", "non_finite_cost")


class BudgetStop(SystemExit):
    """Stop a paid run while keeping its reason and attempt log available."""

    def __init__(self, message, reason, spent, attempts):
        super().__init__(message)
        self.reason = reason
        self.spent = spent
        self.attempts = attempts


def total(row):
    return row["input_including_cache"] + row["output"] + row["reasoning"]


def job_groups(rows):
    """Group rows by (task, repeat) with each row keyed by mode."""
    jobs = {}
    for row in rows:
        jobs.setdefault((row["task"], row["repeat"]), {})[row["mode"]] = row
    return jobs


def complete_jobs(jobs):
    return [job for job in jobs.values() if not any(r.get("failure") for r in job.values())]


def failed_sessions(rows):
    return sum(1 for row in rows if row.get("failure"))


def failure_reasons(rows):
    counts = {}
    for row in rows:
        reason = row.get("failure")
        if reason:
            key = str(reason)
            counts[key] = counts.get(key, 0) + 1
    return counts


def insufficient(jobs, complete, failed, **diagnostics):
    """Return an honest report when a comparison cannot be measured.

    Missing measurements are reported as null, never as 0% or 100% savings,
    and an incomplete study is never eligible for release qualification.
    """
    out = {
        "status": "insufficient_data",
        "jobs": jobs,
        "complete_jobs": complete,
        "failed_jobs": failed,
        "reduction": None,
        "accuracy_comparison": None,
        "eligible_for_release": False,
    }
    out.update(diagnostics)
    return out


class Budget:
    """Client-side budget for one paid benchmark run.

    ``opt_in`` must be true. Costs are validated against the expected
    provider/model and ``ceiling``; any uncertainty stops the run instead of
    estimating a cost and continuing.
    """

    def __init__(
        self,
        limit,
        model,
        *,
        provider=None,
        reserve=DEFAULT_RESERVE,
        ceiling=DEFAULT_CEILING,
        opt_in=False,
        tolerated_failures=2,
        tolerated_timeouts=2,
    ):
        if not opt_in:
            raise ValueError("paid execution requires explicit opt-in")
        if not isinstance(model, str) or not model.strip():
            raise ValueError("expected model is required")
        for name, value in (
            ("budget", limit),
            ("reserve", reserve),
            ("ceiling", ceiling),
        ):
            if (
                isinstance(value, bool)
                or not isinstance(value, (int, float))
                or not math.isfinite(value)
            ):
                raise ValueError(f"{name} must be a finite number")
        if limit <= 0 or reserve <= 0 or ceiling <= 0:
            raise ValueError("budget, reserve and ceiling must be positive")
        inferred = model.partition("/")[0] if "/" in model else None
        if provider is not None and inferred is not None and provider != inferred:
            raise ValueError("provider does not match the expected model")
        self.limit = float(limit)
        self.model = model
        self.provider = provider if provider is not None else inferred
        self.reserve = float(reserve)
        self.ceiling = float(ceiling)
        self.tolerated_failures = tolerated_failures
        self.tolerated_timeouts = tolerated_timeouts
        self.spent = 0.0
        self.worst = float(reserve)
        self.failures = 0
        self.timeouts = 0
        self.attempts = []
        self.reason = None
        self.message = None
        self.stopped = False

    def start(self, job=None):
        """Reserve room for the next request and record its attempt."""
        if self.stopped:
            self.raise_if_stopped()
        if self.spent + 2 * self.worst > self.limit:
            self._stop(
                "budget_exhausted",
                f"stopped before exceeding ${self.limit}: spent ${self.spent:.4f}",
            )
            self.raise_if_stopped()
        return self._attempt(job)

    def finish(self, row, job=None):
        """Record one response, validate its metering and update the budget.

        This never starts another request. If the response is untrustworthy
        the controller is marked stopped; callers raise after emitting the row.
        """
        attempt = self._attempt(job)
        if self.stopped:
            return attempt
        if not isinstance(row, dict):
            self._apply(attempt, None, None, "invalid_response")
            self._stop("invalid_response", "stopped on invalid response", attempt)
            return attempt
        model = row.get("model")
        provider = row.get("provider")
        attempt["model"] = model
        attempt["provider"] = provider
        if (model not in (None, "") and model != self.model) or (
            self.provider is not None
            and provider not in (None, "")
            and provider != self.provider
        ):
            self._apply(attempt, row, None, "unexpected_model")
            self._stop(
                "unexpected_model",
                f"stopped on unexpected model selection {model!r}",
                attempt,
            )
            return attempt
        failure = row.get("failure")
        if not isinstance(failure, str):
            failure = None
        attempt["failure"] = failure
        has_cost = row.get("reported_cost") is not None
        if failure is not None:
            if failure in RATE_LIMITS:
                cost, reason, _message = self.check_cost(row)
                self._apply(attempt, row, cost, reason or "provider_rate_limit")
                self._stop(
                    "provider_rate_limit",
                    "stopped on provider rate limit (provider or client failure): "
                    + failure,
                    attempt,
                )
                return attempt
            if failure == "TimeoutExpired":
                if not has_cost:
                    self._apply(attempt, row, None, "missing_cost")
                    self._stop(
                        "timeout_unknown_cost",
                        "stopped after timeout with unknown cost",
                        attempt,
                    )
                    return attempt
                cost, reason, message = self.check_cost(row)
                self._apply(attempt, row, cost, reason)
                if reason is not None:
                    self._stop(reason, message, attempt)
                    return attempt
                self.timeouts += 1
                if self.timeouts >= self.tolerated_timeouts:
                    self._stop(
                        "too_many_timeouts",
                        f"stopped after {self.timeouts} timeouts",
                        attempt,
                    )
                return attempt
            if not has_cost:
                self._apply(attempt, row, None, "missing_cost")
                self._stop(
                    "missing_cost",
                    "stopped on provider or client failure: missing job cost",
                    attempt,
                )
                return attempt
            cost, reason, message = self.check_cost(row)
            self._apply(attempt, row, cost, reason)
            if reason is not None:
                self._stop(reason, message, attempt)
                return attempt
            self.failures += 1
            if self.failures >= self.tolerated_failures:
                self._stop(
                    "too_many_failures",
                    "stopped on provider or client failure",
                    attempt,
                )
            return attempt
        # A successful response needs trustworthy pricing and token metering.
        cost, reason, message = self.check_cost(row)
        if reason is not None:
            self._apply(attempt, row, cost, reason)
            self._stop(reason, message, attempt)
            return attempt
        token_reason, token_message = self.check_tokens(row)
        self._apply(attempt, row, cost, None)
        if token_reason is not None:
            self._stop(token_reason, token_message, attempt)
        return attempt

    def check_cost(self, row):
        cost = row.get("reported_cost")
        if cost is None:
            return None, "missing_cost", "stopped on missing job cost"
        if isinstance(cost, bool) or not isinstance(cost, (int, float)):
            return None, "invalid_cost", f"stopped on invalid job cost {cost!r}"
        if not math.isfinite(cost):
            return None, "non_finite_cost", f"stopped on non-finite job cost {cost!r}"
        if cost < 0:
            return None, "negative_cost", f"stopped on negative job cost {cost!r}"
        if not 0 < cost <= self.ceiling:
            return float(cost), "unexpected_cost", f"stopped on unexpected job cost ${cost}"
        return float(cost), None, None

    def check_tokens(self, row):
        for key in TOKEN_COUNTS:
            if key not in row or row[key] is None:
                return "missing_token_counts", f"stopped on missing token count {key}"
            value = row[key]
            if isinstance(value, bool) or not isinstance(value, int) or value < 0:
                return (
                    "unexpected_metering",
                    f"stopped on unexpected token count {key}={value!r}",
                )
        if row["input_including_cache"] <= 0:
            return "unexpected_metering", "stopped on zero input token count"
        return None, None

    def raise_if_stopped(self):
        if self.stopped:
            raise BudgetStop(self.message, self.reason, self.spent, self.attempts)

    def stop_summary(self):
        return {
            "spent": round(self.spent, 6),
            "stopped": self.reason,
            "attempts": len(self.attempts),
        }

    def _attempt(self, job):
        if self.attempts and self.attempts[-1].get("state") == "started":
            if job is not None and self.attempts[-1].get("job") is None:
                self.attempts[-1]["job"] = job
            return self.attempts[-1]
        attempt = {"index": len(self.attempts), "job": job, "state": "started"}
        self.attempts.append(attempt)
        return attempt

    def _apply(self, attempt, row, cost, reason):
        attempt["reported_cost"] = row.get("reported_cost") if isinstance(row, dict) else None
        if cost is not None and reason not in INVALID_COSTS:
            self.spent += cost
            if reason is None:
                self.worst = max(self.worst, cost)
            attempt["cost"] = cost
        else:
            # Unknown or unusable cost: charge the conservative reserve so a
            # report never looks cheaper than the dollars at risk.
            self.spent += self.worst
            attempt["cost"] = None
        attempt["spent"] = self.spent
        attempt["state"] = "recorded"

    def _stop(self, reason, message, attempt=None):
        self.reason = reason
        self.message = message
        self.stopped = True
        if attempt is not None:
            attempt["state"] = "stopped"
            attempt["stop_reason"] = reason
            attempt["spent"] = self.spent


def enforce(controller, jobs, produce, emit, stopped=None):
    """Execute planned jobs under a budget controller.

    ``produce(job)`` returns the saved row, or ``(saved_row, metered_row)``
    when the saved row omits fields the controller needs. ``emit(saved_row)``
    runs after every attempt so completed rows are preserved before a stop.
    """
    for job in jobs:
        try:
            controller.start(job)
        except BudgetStop:
            if stopped is not None:
                stopped(controller)
            raise
        result = produce(job)
        if isinstance(result, tuple) and len(result) == 2:
            row, metered = result
        else:
            row = metered = result
        controller.finish(metered, job)
        emit(row)
        if controller.stopped:
            if stopped is not None:
                stopped(controller)
            controller.raise_if_stopped()
    return controller
