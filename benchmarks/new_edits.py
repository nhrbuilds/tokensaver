"""Held-out proposal fixtures for the offline and paired edits.trial harness."""

from edits import Case, Edit

CASES = (
    Case(
        "reservation",
        "claude",
        True,
        "Fix warehouse holds. Stock counts and requests are nonnegative integers. "
        "available must subtract existing holds and never return less than zero, "
        "even after a stock correction. Split a request into held and backordered "
        "units, filling what is available. reserve must return a fresh stock record "
        "with only the newly held units added to reserved. Leave onHand and all "
        "other fields alone. Keep the existing interfaces and never mutate the input.",
        (
            Edit(
                "stock.js",
                """exports.available = function(stock) {
  return stock.onHand;
};
""",
                "  return stock.onHand;",
                "  return Math.max(0, stock.onHand - stock.reserved);",
            ),
            Edit(
                "allocation.js",
                """const { available } = require("./stock");

exports.allocate = function(stock, requested) {
  const held = Math.min(requested, available(stock));
  return { held, backordered: requested };
};
""",
                "  return { held, backordered: requested };",
                "  return { held, backordered: requested - held };",
            ),
            Edit(
                "warehouse.js",
                """const { allocate } = require("./allocation");

exports.reserve = function(stock, requested) {
  const plan = allocate(stock, requested);
  stock.onHand -= plan.held;
  return stock;
};
""",
                "  stock.onHand -= plan.held;\n  return stock;",
                "  return { ...stock, reserved: stock.reserved + plan.held };",
            ),
        ),
        """const assert = require('node:assert/strict');
const { available } = require('./stock');
const { allocate } = require('./allocation');
const { reserve } = require('./warehouse');
for (const onHand of [0, 4, 19]) {
  for (const reserved of [0, 2, 4, 7]) {
    const input = Object.freeze({sku:'RED-4', onHand, reserved, bin:0});
    const free = onHand > reserved ? onHand - reserved : 0;
    assert.equal(available(input), free);
    for (const qty of [0, 1, 4, 12, 20]) {
      const pending = Math.max(qty - free, 0);
      assert.deepEqual(allocate(input, qty), {held:qty-pending, backordered:pending});
      const next = reserve(input, qty);
      assert.notEqual(next, input);
      assert.deepEqual(next, {sku:'RED-4', onHand, reserved:reserved+qty-pending, bin:0});
      assert.equal(available(next), Math.max(free-qty, 0));
    }
  }
}
const stock = {sku:'X', onHand:8, reserved:1};
assert.deepEqual(reserve(reserve(stock, 4), 6), {sku:'X', onHand:8, reserved:8});
assert.deepEqual(stock, {sku:'X', onHand:8, reserved:1});
""",
    ),
    Case(
        "room_nights",
        "claude",
        False,
        "Use hotel nights consistently across availability, the occupancy report "
        "and invoicing. Arrival is inclusive and departure is exclusive. A room can "
        "be booked again on checkout day. Count occupied rooms on each night and "
        "charge the nightly rate once per occupied night. Inputs are valid date "
        "pairs with departure later than arrival. Keep the fixed cleaning fee once "
        "per stay, and retain the existing public signatures.",
        (
            Edit(
                "availability.py",
                """def can_book(stays, arrival, departure):
    for start, end in stays:
        if start <= departure and end >= arrival:
            return False
    return True
""",
                "        if start <= departure and end >= arrival:",
                "        if start < departure and end > arrival:",
            ),
            Edit(
                "occupancy.py",
                """def occupied(stays, night):
    return sum(start <= night <= end for start, end in stays)
""",
                "    return sum(start <= night <= end for start, end in stays)",
                "    return sum(start <= night < end for start, end in stays)",
            ),
            Edit(
                "invoice.py",
                """CLEANING_CENTS = 2500


def room_total(arrival, departure, nightly_cents):
    nights = (departure - arrival).days + 1
    return nightly_cents * nights + CLEANING_CENTS
""",
                "    nights = (departure - arrival).days + 1",
                "    nights = (departure - arrival).days",
            ),
        ),
        """from datetime import date, timedelta
from availability import can_book
from occupancy import occupied
from invoice import room_total

def nights(a, b):
    return {a + timedelta(days=i) for i in range((b-a).days)}

for base in [date(2024,2,27), date(2025,12,30)]:
    def day(i):
        return base + timedelta(days=i)
    stays = [(day(0),day(2)), (day(2),day(6)), (day(3),day(4))]
    booked = [nights(*s) for s in stays]
    for i in range(-3, 9):
        expected = sum(day(i) in slot for slot in booked)
        assert occupied(stays,day(i)) == expected
        assert occupied([],day(i)) == 0
        for length in (1, 2, 5, 12):
            a,b = day(i),day(i+length)
            assert can_book([],a,b) is True
            for group in [stays, stays[:1], stays[1:2]]:
                assert can_book(group,a,b) is all(nights(a,b).isdisjoint(nights(*s)) for s in group)
            for rate in (0, 1, 13275):
                assert room_total(a,b,rate) == 2500 + sum(rate for _ in nights(a,b))
""",
    ),
    Case(
        "catalog_links",
        "claude",
        True,
        "Fix catalog links for raw UTF-8 SKUs, search terms and section names. "
        "Use RFC 3986 percent encoding independently for the SKU path segment, "
        "each query value and the fragment, including spaces as %20 and literal "
        "percent signs as %25. Keep the existing routes, parameter names and order. "
        "A null brand omits the brand parameter. Keep an explicitly empty brand or "
        "the string 0. Section links must reuse the same product path without "
        "encoding it twice. Keep the public signatures.",
        (
            Edit(
                "Product.php",
                """<?php
function productPath(string $sku): string {
    return '/products/' . $sku;
}
""",
                "    return '/products/' . $sku;",
                "    return '/products/' . rawurlencode($sku);",
            ),
            Edit(
                "Search.php",
                """<?php
function searchLink(string $query, ?string $brand = null): string {
    $url = '/search?q=' . urlencode($query);
    if ($brand) {
        $url .= '&brand=' . urlencode($brand);
    }
    return $url;
}
""",
                """    $url = '/search?q=' . urlencode($query);
    if ($brand) {
        $url .= '&brand=' . urlencode($brand);
    }""",
                """    $url = '/search?q=' . rawurlencode($query);
    if ($brand !== null) {
        $url .= '&brand=' . rawurlencode($brand);
    }""",
            ),
            Edit(
                "Details.php",
                """<?php
require_once __DIR__ . '/Product.php';

function sectionLink(string $sku, string $section): string {
    return productPath($sku) . '#' . $section;
}
""",
                "    return productPath($sku) . '#' . $section;",
                "    return productPath($sku) . '#' . rawurlencode($section);",
            ),
        ),
        """<?php
require_once 'Product.php';
require_once 'Search.php';
require_once 'Details.php';
$cases = [
    ['A-1._~', 'A-1._~'],
    ['a/b c', 'a%2Fb%20c'],
    ['#?&=+', '%23%3F%26%3D%2B'],
    ['%2F', '%252F'],
    ['café', 'caf%C3%A9'],
    ['0', '0'],
    ['', ''],
];
foreach ($cases as [$value, $encoded]) {
    $path = '/products/' . $encoded;
    if (productPath($value) !== $path) exit(10);
    if (searchLink($value) !== '/search?q=' . $encoded) exit(11);
    if (searchLink($value, null) !== '/search?q=' . $encoded) exit(12);
    foreach ($cases as [$other, $suffix]) {
        if (sectionLink($value, $other) !== $path . '#' . $suffix) exit(13);
        if (searchLink($value, $other) !== '/search?q=' . $encoded . '&brand=' . $suffix) exit(14);
    }
}
""",
    ),
)
