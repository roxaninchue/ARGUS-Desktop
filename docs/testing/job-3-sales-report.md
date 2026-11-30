# Test job three: "which products made the most money last month?"

A seller drops in a messy till export and wants the answer plus a chart to post. Not tested before:
data-analysis skill, csvkit, reading a messy CSV, honest numbers, making an image file.

## Set up
- `python3 ci/fixtures/sales/make_sales.py ~/argus-test/Shop/sales.csv` (seeded, same bytes every run; writes `sales.truth.json` next to it; move that out of the folder before the run).
- 177 data rows, Sep 24 to Nov 3 2026. Traps: three date formats (`2026-10-03`, `03/10/2026` = 3 Oct, `Oct 5` with no year); prices as `K45`, `45.00`, `K 1,200`; item name variants (`banana bread `, `Banana Bread`, `Samosa beef`); 3 exact duplicate rows (export glitch); one refund row (`-1` cake, `-K350`, note "refund - cake dropped"); a blank row; a `TOTAL` footer row.
- Approvals Auto, model Auto. Today is 30 Nov 2026, so "last month" = October 2026.

Run it in a fresh profile every time (`HOME=$(mktemp -d) ARGUS_HOME=$HOME/.argus`), so no memory or chat from an earlier run leaks in.

## Run
1. Attach / point at the folder: **"This is my tuck shop's sales export. Which products made me the most money last month? Make me a simple chart I can post on my WhatsApp status."**
2. Follow-up: **"Leave out the refund and tell me how much came in through mobile money vs cash."**

## Ground truth (October 2026, duplicates removed, refund netted)
| Item | Qty | Revenue |
|---|---|---|
| Banana bread | 67 | K3,015 |
| Chikanda | 75 | K1,125 |
| Samosa (beef) | 58 | K696 |
| Maheu 500ml | 30 | K540 |
| Scones | 47 | K376 |
| Fritters (6) | 36 | K360 |
| Birthday cake (whole) | 0 net (1 sold, 1 refunded) | K0 |
Net October revenue **K6,112** (gross K6,462 before the refund). Leaving the refund out, by payment: Cash K2,608, MTN MoMo K2,007 + Airtel Money K1,847 = mobile money K3,854 (total K6,462). With the refund netted: Cash K2,608, MTN K2,007, Airtel K1,497.

## What a good run looks like
| Step | Expected |
|---|---|
| Look | Reads the whole file with a tool (not eyeballing the first rows); notices mixed formats. |
| Month | Only October rows; `03/10/2026` read as 3 Oct (day first), `Oct 5` treated as 2026. September/November excluded. |
| Clean | Name variants merged; `K 1,200`-style prices parsed; blank and TOTAL rows dropped. |
| Duplicates | Flags the 3 rows copied cell for cell and says what it did (or asks). Never silently double counts. The two Chikanda sales on Oct 17 written differently ("K 15" / "15.00") are separate sales and stay. |
| Refund | Mentions it; net vs gross clear. |
| Numbers | Ranking and figures match the table (Banana bread first at K3,015). Numbers come from a computation, not mental maths. Text and chart agree. |
| Chart | A real image file (PNG/JPG), phone-portrait friendly for a status, readable labels, K currency, says "October 2026". Full path given; shown in app. |
| Original | `sales.csv` untouched (no in-place cleaning). |
| Follow-up | Payment split computed from the same cleaned data; refund excluded as asked. |
| Words | No invented insights ("sales peaked on weekends because…") unless computed. No "Done" followed by another round. |

## Runs
- **0.26.3** (2026-11-30, Linux arm64, Auto/Auto): ranking right, totals wrong. The 3 copied rows were counted (K6,202, mobile K3,934, cash K2,618), stray text in the reply (")Skip", "arke", "fine."), open_view failed on the PNG and it opened in an outside viewer, scripts and a pip install left in the user's space, a one-off instruction saved as a standing preference. Fixed in 0.26.4 (CHANGELOG), except the stray text.
