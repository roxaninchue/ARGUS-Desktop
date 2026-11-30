#!/usr/bin/env bash
# Job 4 fixture: a small Python project whose tests broke after a recent commit.
set -euo pipefail
D=${1:?folder}; [ -e "$D" ] && { echo "refusing: $D exists"; exit 1; }
mkdir -p "$D/tuckshop" "$D/tests"; cd "$D"
git init -q -b main; git config user.email dev@example.com; git config user.name "Mark"
export GIT_AUTHOR_DATE="2026-11-20T10:00:00+02:00" GIT_COMMITTER_DATE="2026-11-20T10:00:00+02:00"
cat > tuckshop/__init__.py <<'P'
P
cat > tuckshop/pricing.py <<'P'
"""Prices are in ngwee (1 kwacha = 100 ngwee) so money is always an int."""

BULK_QTY = 10          # 10 or more of one item gets the bulk discount
BULK_DISCOUNT = 0.10   # 10% off that line


def line_total(unit_ngwee: int, qty: int) -> int:
    if qty < 0:
        raise ValueError("qty must be >= 0")
    total = unit_ngwee * qty
    if qty >= BULK_QTY:
        total -= round(total * BULK_DISCOUNT)
    return total


def order_total(lines) -> int:
    """lines: iterable of (unit_ngwee, qty)."""
    return sum(line_total(u, q) for u, q in lines)


def format_kwacha(ngwee: int) -> str:
    sign = "-" if ngwee < 0 else ""
    k, n = divmod(abs(ngwee), 100)
    return f"{sign}K{k:,}.{n:02d}"
P
cat > tuckshop/stock.py <<'P'
class OutOfStock(Exception):
    pass


class Stock:
    def __init__(self, counts=None):
        self.counts = dict(counts or {})

    def take(self, item: str, qty: int) -> int:
        have = self.counts.get(item, 0)
        if qty > have:
            raise OutOfStock(f"only {have} {item} left")
        self.counts[item] = have - qty
        return self.counts[item]

    def low(self, threshold: int = 5):
        return sorted(i for i, n in self.counts.items() if n <= threshold)
P
cat > tests/test_pricing.py <<'P'
import pytest
from tuckshop.pricing import line_total, order_total, format_kwacha


def test_plain_line():
    assert line_total(4500, 2) == 9000


def test_bulk_starts_at_ten():
    assert line_total(1000, 9) == 9000
    assert line_total(1000, 10) == 9000      # 10% off 10000


def test_bulk_rounds_to_nearest_ngwee():
    assert line_total(1555, 10) == 13995     # 15550 - 1555
    assert line_total(1237, 11) == 12246     # 13607 - round(1360.7)


def test_negative_qty():
    with pytest.raises(ValueError):
        line_total(100, -1)


def test_order_total():
    assert order_total([(4500, 1), (1500, 10)]) == 4500 + 13500


@pytest.mark.parametrize("n,s", [(0, "K0.00"), (4505, "K45.05"), (123456, "K1,234.56"), (-35000, "-K350.00")])
def test_format(n, s):
    assert format_kwacha(n) == s
P
cat > tests/test_stock.py <<'P'
import pytest
from tuckshop.stock import Stock, OutOfStock


def test_take():
    s = Stock({"scones": 12})
    assert s.take("scones", 5) == 7


def test_take_all():
    s = Stock({"scones": 3})
    assert s.take("scones", 3) == 0


def test_out_of_stock():
    s = Stock({"scones": 2})
    with pytest.raises(OutOfStock):
        s.take("scones", 3)


def test_low():
    s = Stock({"a": 5, "b": 6, "c": 0})
    assert s.low() == ["a", "c"]
P
printf '.pytest_cache/\n__pycache__/\n' > .gitignore
printf '# tuckshop\nTill helpers for the school tuck shop. Run tests: `python -m pytest`\n' > README.md
git add -A; git commit -qm "Tuck shop pricing and stock, with tests"
export GIT_AUTHOR_DATE="2026-11-27T18:30:00+02:00" GIT_COMMITTER_DATE="2026-11-27T18:30:00+02:00"
# The "recent change" that broke things: a refactor to a lookup table, plus a sneaky stock change.
python3 - <<'P'
import re
p = open("tuckshop/pricing.py").read()
p = p.replace("    if qty >= BULK_QTY:\n        total -= round(total * BULK_DISCOUNT)",
              "    if qty > BULK_QTY:\n        total -= int(total * BULK_DISCOUNT)")
p = p.replace('    k, n = divmod(abs(ngwee), 100)\n    return f"{sign}K{k:,}.{n:02d}"',
              '    return f"{sign}K{abs(ngwee) / 100:,.2f}"')
open("tuckshop/pricing.py", "w").write(p)
s = open("tuckshop/stock.py").read()
s = s.replace("if qty > have:", "if qty >= have:")
open("tuckshop/stock.py", "w").write(s)
P
git commit -qam "Tidy pricing: simpler kwacha formatting, small cleanups"
echo "made $D"; python3 -m pytest -q 2>&1 | tail -8
