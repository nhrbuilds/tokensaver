"""A separate small project for testing a frozen multi-question brief.

These files share behavior. None are copied from a user's working tree.
Answers are never written to the client's project or included in prompts.
"""

FILES = {
    "src/cart.py": """\
from .fees import shipping

def total(items, region, policy):
    amount = sum(price * units for price, units in items)
    return amount + shipping(amount, region, policy)
""",
    "src/fees.py": """\
def shipping(amount, region, policy):
    rule = policy["shipping"][region]
    if amount > rule["free_from"]:
        return 0
    return rule["fee"]
""",
    "settings.json": """\
{
  "shipping": {
    "local": {"fee": 275, "free_from": 2500},
    "island": {"fee": 690, "free_from": 5000}
  },
  "legacy": {"local": {"fee": 325, "free_from": 3200}}
}
""",
    "policy.md": """\
# Delivery
Prices are cents. Orders at or above the regional threshold qualify for free delivery.
Use the subtotal before any shipping charge. Legacy settings apply only to archived orders.
""",
    "tests/checkout.log": """\
PASS cart::mixed
WARN deprecated legacy import in archive job
FAIL cart::threshold_local
  at tests/cart.py:48
  assert total([(1250,2)], "local", policy) == 2500
  actual 2775
PASS cart::threshold_plus_one
""",
    "web/checkout.ts": """\
export function notice(code: number, retry: boolean) {
  if (code === 409 && retry) return "refresh";
  if (code === 429) return "backoff";
  if (code >= 400) return "stop";
  return "done";
}
""",
    "web/submit.ts": """\
import { notice } from "./checkout";
export function submit(status: number) {
  return notice(status, false);
}
""",
}

CASES = (
    (
        "In tests/checkout.log which test failed and what was the actual amount? Return test and amount separated by a space.",
        "cart::threshold_local 2775",
    ),
    (
        "What two-character comparison operator should replace the current one in src/fees.py to comply with policy.md? Return the operator only.",
        ">=",
    ),
    (
        "Using current src/cart.py, src/fees.py and shipping.island in settings.json, what is the total for three items priced 1650 each on island? Return cents only.",
        "5640",
    ),
    (
        "What are shipping.local and shipping.island fees in settings.json? Return the two fees in that order separated by a space.",
        "275 690",
    ),
    (
        "Using web/submit.ts and web/checkout.ts, what string does submit return for status 409? Return the value without quotes.",
        "stop",
    ),
    (
        "In web/checkout.ts which HTTP code triggers backoff and which value does notice return for code 201? Return code and value separated by a space.",
        "429 done",
    ),
)


def prepare(root):
    import sessions

    for filename, data in FILES.items():
        path = root / filename
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(data)
    return [
        (q, lambda a, want=want: sessions.clean_answer(a) == want) for q, want in CASES
    ]
