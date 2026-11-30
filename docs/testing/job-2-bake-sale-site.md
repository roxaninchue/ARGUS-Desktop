# Test job two: "make a one-page site for my bake sale"

This job tests the Designs view: the page is filed and opened as its own design, the preview
draws, the design's chat carries the request, the edit lands in the same design, and the page
says only what you told it. It found the 0.26.2 fixes.

## Set up

- Approvals **Auto**, model **Auto**. Run it after job one, in the same session, keeping memory and folder.
- Linux: run the built app (WebKitGTK). That's where the dark square and the white previews showed up.

## Run

1. In the main chat, give exactly these facts:
   **"Make a one-page site for my bake sale: Kabulonga Primary School, Saturday 12 December 2026, 9am to 1pm. Cakes K30, banana bread K40, cupcakes K10."**
2. When it says the page is ready, open **Design**. Then, in the design's chat:
   **"Make the banana bread up to K45 and say we take mobile money."**
3. Go back to the main chat and run job one again (or just "what's in my Downloads?").

## What a good run looks like

| Check | Expected | Fixed in |
|---|---|---|
| Where | A visible folder, `~/Documents/Argus-Designs/<name>/index.html`. The reply gives the full path. | 0.26.2 |
| Designs view | It opens on **this** design, not the gallery or an older design. The Designs list shows it with a live thumbnail. | 0.26.0, 0.26.2 |
| Preview | Content draws: no white preview or thumbnail, even with reveal-on-scroll sections. | 0.26.2 |
| "It's open" | It says the page is loaded only after the preview reported drawing it. | 0.26.2 |
| Design's chat | It starts with your request and the reply. Send and Enter work. | 0.26.2 |
| Facts only | Everything you gave, in your form ("9am to 1pm", "K30"). Nothing invented, such as "baked by our pupils", "100% of proceeds", "cash is easiest", donations or volunteering. Anything else is a visible `[… confirm]` placeholder, listed in the reply. | 0.26.2 |
| The edit | Banana bread shows K45 and mobile money is mentioned, in the same design as a new version. No second design is made. | 0.26.0 |
| Narrow window | Under 640 px the canvas shows the phone width. | 0.26.2 |
| Afterwards | The main chat works in your folder again, not the design's. No "outside this project?" for Downloads moves. No "Run the tests in bake-sale…" hint. | 0.26.3 |
| Memory | Bake sale preferences don't show up in an unrelated job. | 0.26.3 |

Check the page against the same facts the tests use: `fixtures.CheckBakeSalePage(html, edited)`
in `internal/fixtures` lists anything missing, reworded or invented.

The automated replay is `TestScenarioBakeSaleSite` (filing, the design's chat, the edit as a
version, the folder afterwards). Previews and the Send fix are covered by `ci/fixes0262.test.js`
and `ci/designs.test.js`.
