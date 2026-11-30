---
name: data-analysis
description: Analyse data from CSV, Excel/Google Sheets exports, JSON or SQLite - clean it, answer questions with numbers, find trends and outliers, make charts and a short written summary. Use for "analyse this spreadsheet", sales/expense/traffic numbers, survey results, logs or any table of data.
tags: [data, csv, excel, spreadsheet, python, pandas, charts]
version: 2
---

# Data analysis (CSV and spreadsheets)

Work in code, not in your head: every number you report comes from code you ran over every row.
For a CSV/TSV, start with `csv_report` (add `from`/`to` for a period such as last month): it reads every
row on this computer, drops rows copied cell for cell, reads mixed dates and money ("K 1,200", "Oct 5"),
merges spelling variants and totals by a column. Its notes are facts to pass on. Go to code for what it
doesn't do, and check your totals against it.
Tooling for your own code: `run_code` with `packages: ["pandas", "matplotlib"]` (a private venv, nothing
installed into the user's Python). No Python? DuckDB or SQLite work too.

## 1. Understand the question and the data

- Restate the question(s) and what decision they feed. Agree on definitions ("revenue" = after refunds? which time zone? which currency?).
- Inspect before analysing:
  ```python
  import pandas as pd
  df = pd.read_csv("data.csv")            # read_excel("f.xlsx", sheet_name=None) for all sheets
  print(df.shape); print(df.dtypes); print(df.head(10)); print(df.isna().sum()); print(df.describe(include="all").T)
  ```
- Check: units, date formats and time zones, rows copied cell for cell (`df.duplicated().sum()`), IDs, encoding (`encoding="utf-8-sig"` / `latin-1`), thousands separators (`thousands=","`), decimal commas.

## 2. Clean (and log every step)

- Parse dates (`pd.to_datetime(..., errors="coerce")`), numbers (`pd.to_numeric`), trim strings, normalise categories (case, spelling).
- Decide what to do with missing values, outliers and copied rows - and say so; never silently drop or double-count rows. Rows copied cell for cell are usually an export glitch: leave them out and tell the user how many and what they'd add. Rows that only match once cleaned (written differently) are usually separate entries. Keep a count: rows in, rows dropped and why, rows out.
- Never modify the original file; write `clean.csv` or work in memory.

## 3. Analyse

- Start simple: totals, counts, means/medians, by group (`groupby().agg()`), over time (`resample("M")`), shares (%), period-over-period change.
- Use medians for skewed data (prices, durations); show distributions, not just averages.
- Compare like with like (same period length, same currency, per-user rates).
- Correlation ≠ causation; small samples (n < 30) and big claims need a caveat.
- Pivot tables: `pd.pivot_table(df, index=…, columns=…, values=…, aggfunc="sum", margins=True)`.

## 4. Charts

- One message per chart; title states it ("Sales doubled after the June campaign").
- Line for time, bar for categories (sorted), histogram for distributions, scatter for relationships. No pies with > 4 slices, no 3D.
- Label axes with units, start bars at zero, highlight the point in one accent colour, grey the rest.
  ```python
  import matplotlib; matplotlib.use("Agg"); import matplotlib.pyplot as plt
  ax = monthly.plot(kind="line", figsize=(9,4.5), color="#1f4bd8"); ax.set_title("…"); ax.set_ylabel("ZMW")
  plt.tight_layout(); plt.savefig("chart.png", dpi=150)
  ```
- Look at the PNG before sharing (read the file), then show it in the chat: `open_view` with `path` = the image gives the line to put in your reply.
- Size: say the size the file really is (read it back), not the one you planned.

## 5. Report

- **Answer first**: the 2-4 numbers that answer the question, in a sentence each.
- A small table of the key figures; the chart(s); caveats (data quality, assumptions).
- Put in the user's folder only what they asked for (the chart, a summary file) and name each file. Your working scripts stay in a temp folder; offer to save one next to the data if they want to rerun it. Offer an Excel export (`df.to_excel("summary.xlsx", index=False)`) if useful.

## Checklist

- [ ] Row counts reconcile (in → cleaned → analysed), and copied rows are reported, not silently counted.
- [ ] Totals cross-checked a second way (e.g. sum of groups = overall total).
- [ ] Units and currency on every number; dates in the user's time zone.
- [ ] Every number in the answer came from code that ran this session.
