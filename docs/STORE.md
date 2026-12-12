# Add-ons Store

Argus updates arrive in the app. Add-ons are sold separately in the Store: skins (looks), features and desktop widgets.

## Files
- `frontend/dist/store.js`: the Store view (`VIEWS.store`), a window of its own in Desktop mode, with a rail entry.
- `frontend/dist/store.css`: its layout; it follows the window width (`@container dkbody`).
- `frontend/dist/store-catalog.js`: the sample catalog, in the shape the backend will return.

## Backend interface
The view talks to one object. `ArgusStore.use(backend)` swaps the sample one for a real one:

| Method | Returns |
| --- | --- |
| `catalog()` | `{ version, currency, categories: [{ id, name, icon }], items: [Item] }` |
| `entitlements()` | `{ [itemId]: { owned, installed } }` for the signed-in account |
| `purchase(id)` | `{ ok: true }` once paid, or `{ error }`. A real backend opens checkout in the browser and resolves when the payment is confirmed. |
| `install(id)` / `uninstall(id)` | `{ ok: true }` or `{ error }` |

`sample: true` shows the "purchases are simulated" note and skips real checkout. The sample backend keeps entitlements in localStorage (`argus.store.ent`).

## Skins
A skin item names an `ArgusLooks` id in `look`. Preview paints that look without saving it; Stop preview, closing the window, or leaving the Store puts the saved look back. Apply and Keep save it with `ArgusLooks.set`. The two paid sample skins preview with existing looks until their own CSS ships.

## Not done yet
- Real catalog and payments (provider and where the catalog lives are open questions).
- Installing a feature or widget only records the entitlement; there is no add-on runtime yet.
