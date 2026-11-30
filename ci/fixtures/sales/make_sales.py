#!/usr/bin/env python3
"""Job 3 fixture: a messy tuck-shop sales export. Same bytes every run (seeded)."""
import csv, random, sys, os, json
from decimal import Decimal
out = sys.argv[1] if len(sys.argv) > 1 else "sales.csv"
rnd = random.Random(2603)
items = {"Banana bread": 45, "Chikanda": 15, "Samosa (beef)": 12, "Fritters (6)": 10,
         "Maheu 500ml": 18, "Scones": 8, "Birthday cake (whole)": 350}
variants = {"Banana bread": ["Banana bread", "banana bread ", "Banana Bread"],
            "Samosa (beef)": ["Samosa (beef)", "Samosa beef"]}
pay = ["Cash", "Airtel Money", "MTN MoMo"]
def fdate(d, m, style):
    return {0: f"2026-{m:02d}-{d:02d}", 1: f"{d:02d}/{m:02d}/2026",
            2: f"{['','Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'][m]} {d}"}[style]
def fprice(p, style):
    return {0: f"K{p}", 1: f"{p:.2f}", 2: f"K {p:,}"}[style]
rows, truth = [], []
for m, days in ((9, range(24, 31)), (10, range(1, 32)), (11, range(1, 4))):
    for d in days:
        for _ in range(rnd.randint(3, 6)):
            it = rnd.choice(list(items) + ["Banana bread", "Samosa (beef)", "Chikanda"])
            if it == "Birthday cake (whole)" and rnd.random() < .7: it = "Scones"
            q = rnd.randint(1, 4) if items[it] < 300 else 1
            name = rnd.choice(variants.get(it, [it]))
            p = items[it]
            rows.append([fdate(d, m, rnd.randint(0, 2)), name, q, fprice(p, rnd.randint(0, 2)),
                         fprice(p*q, rnd.randint(0, 2)), rnd.choice(pay), ""])
            truth.append((m, it, q, p*q))
# 3 exact duplicate rows (export glitch), all October
for i in rnd.sample([i for i, t in enumerate(truth) if t[0] == 10], 3):
    rows.insert(i + 1, list(rows[i]))
    rows[i + 1][6] = ""; truth.insert(i + 1, None)  # None = duplicate, must not count
# one refund in October
rows.append(["2026-10-29", "Birthday cake (whole)", -1, "K350", "-K350", "Airtel Money", "refund - cake dropped"])
truth.append((10, "Birthday cake (whole)", -1, -350))
# a blank line and a totals line the till app adds
rows.append(["", "", "", "", "", "", ""])
with open(out, "w", newline="") as f:
    w = csv.writer(f); w.writerow(["Date", "Item", "Qty", "Unit price", "Total", "Paid with", "Note"])
    w.writerows(rows)
    w.writerow(["TOTAL", "", "", "", "see report", "", ""])
oct_ = {}
for t in truth:
    if t and t[0] == 10:
        r = oct_.setdefault(t[1], [0, 0]); r[0] += t[2]; r[1] += t[3]
gt = {"october_by_item": dict(sorted(oct_.items(), key=lambda kv: -kv[1][1])),
      "october_revenue_net": sum(v[1] for v in oct_.values()),
      "data_rows": len(rows) - 1, "duplicates": 3, "refund": -350}
json.dump(gt, open(os.path.splitext(out)[0] + ".truth.json", "w"), indent=1)
print(json.dumps(gt, indent=1))
