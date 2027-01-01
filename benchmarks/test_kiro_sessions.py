import json
import unittest

import kiro_sessions as k


class KiroEvents(unittest.TestCase):
    def setUp(self):
        self.meta = {
            "sessionId": "s",
            "meteringUsage": [{"unit": "credit", "value": 0.42}],
            "contextUsagePercentage": 2.4,
            "turnDurationMs": 567,
        }
        self.end = {
            "sessionId": "s",
            "status": "success",
            "stopReason": "end_turn",
            "finalTextTruncated": False,
            "finalText": "13",
        }
        self.options = [
            {"id": "mode", "currentValue": k.NAME},
            {"id": "model", "currentValue": k.MODELS[0]},
        ]

        def update(**kwargs):
            return {"type": "sessionUpdate", "data": {"update": kwargs}}

        self.rows = [
            {"type": "runStarted", "data": {"engine": "v3"}},
            update(configOptions=[{"id": "model", "currentValue": "auto"}]),
            update(configOptions=self.options),
            update(sessionUpdate="tool_call", title="Tool Load"),
            update(
                sessionUpdate="tool_call", _meta={"kiro": {"serverName": "tokensaver"}}
            ),
            update(sessionUpdate="tool_call_update"),
            update(sessionUpdate="tool_call", title="Read"),
            {"type": "metadata", "data": self.meta},
            {"type": "runFinished", "data": self.end},
        ]

    def parse(self, rows):
        return k.events(map(json.dumps, rows), k.MODELS[0])

    def test_selected_model_and_tools(self):
        answer, result = self.parse(self.rows)
        self.assertEqual(answer, "13")
        self.assertEqual(result["credits"], 0.42)
        self.assertEqual(result["tools"], ["load", "tokensaver", "other"])

    def test_missing_or_ambiguous_completion(self):
        for rows in (
            self.rows[:-1],
            self.rows + self.rows[-1:],
            self.rows + self.rows[-2:-1],
            self.rows[1:],
        ):
            with self.assertRaises(ValueError):
                self.parse(rows)

    def test_rejects_misleading_events(self):
        for obj, key, value in [
            (self.meta, "sessionId", "other"),
            (self.end, "status", "error"),
            (self.end, "finalTextTruncated", True),
            (self.options[0], "currentValue", "other"),
            (self.options[1], "currentValue", "auto"),
            (self.options[1], "currentValue", k.MODELS[1]),
            (self.meta, "meteringUsage", []),
            (self.meta["meteringUsage"][0], "unit", "tokens"),
            (self.meta["meteringUsage"][0], "value", float("nan")),
            (self.meta["meteringUsage"][0], "value", True),
            (self.meta, "turnDurationMs", -1),
            (self.meta, "contextUsagePercentage", 101),
        ]:
            before = obj[key]
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                obj[key] = value
                self.parse(self.rows)
            obj[key] = before


class KiroStudy(unittest.TestCase):
    def test_individual(self):
        results = k.report(k.recorded())
        kimi, grok = (results[m] for m in k.MODELS)
        self.assertEqual(kimi["mcp"]["mcp_calls"], 0)
        self.assertLess(kimi["mcp"]["credit_savings_percent"], 0)
        self.assertEqual(grok["mcp"]["mcp_calls"], 2)
        self.assertEqual(grok["brief"]["passed"], 0)
        self.assertEqual(grok["reader"]["passed"], 2)
        self.assertEqual(grok["reader"]["credit_savings_percent"], 65.10)

    def test_invalid_comparisons(self):
        for read, report in (
            (k.recorded, k.report),
            (k.recorded_groups, k.group_report),
        ):
            rows = read()
            for bad in (rows[:-1], rows + rows[:1]):
                with self.assertRaises(ValueError):
                    report(bad)
            for key, value in (
                ("credits", -1),
                ("fixture", "x"),
                ("tools", ["unknown"]),
                ("prompt_bytes", False),
            ):
                rows = read()
                rows[0][key] = value
                with self.assertRaises(ValueError):
                    report(rows)
        rows = k.recorded()
        next(r for r in rows if r["mode"] == "mcp")["tools"].append("tokensaver")
        with self.assertRaises(ValueError):
            k.report(rows)

    def test_group_grades(self):
        rows = k.recorded_groups()
        result = k.group_report(rows)
        for model in k.MODELS:
            self.assertEqual(result[model]["reader"]["passed"], len(k.GROUP))
            stats = result[model]
            if "credits" in stats["native"]:
                self.assertEqual(stats["regressions"], [])
            else:
                self.assertTrue(stats["native"]["timeouts_seconds"])
                self.assertIsNone(stats["regressions"])
                self.assertIsNone(stats["credit_savings_percent"])
        for field, value in (
            ("format_ok", False),
            ("passed", [True]),
            ("tasks", list(reversed(k.GROUP))),
        ):
            rows = k.recorded_groups()
            next(r for r in rows if r["mode"] == "reader")[field] = value
            with self.assertRaises(ValueError):
                k.group_report(rows)
        rows = k.recorded_groups()
        for r in rows:
            if r["mode"] == "native":
                r.update(
                    credits=0,
                    format_ok=True,
                    passed=[True] * len(k.GROUP),
                    tools=[],
                    context_percent=1,
                    turn_ms=10,
                )
            else:
                r["passed"][1] = False
        for stats in k.group_report(rows).values():
            self.assertIsNone(stats["credit_savings_percent"])
            self.assertEqual(stats["regressions"], [k.GROUP[1]])

    def test_unmetered_timeout(self):
        rows = k.recorded_groups()
        target = rows[0]
        for key in (
            "format_ok",
            "passed",
            "tools",
            "credits",
            "context_percent",
            "turn_ms",
        ):
            target.pop(key, None)
        target["timeouts_seconds"] = [180, 300]
        result = k.group_report(rows)[target["model"]]
        self.assertIsNone(result["credit_savings_percent"])
        self.assertIsNone(result["regressions"])
        self.assertNotIn("passed", result[target["mode"]])
        for value in ([], [True], [-1]):
            target["timeouts_seconds"] = value
            with self.assertRaises(ValueError):
                k.group_report(rows)
