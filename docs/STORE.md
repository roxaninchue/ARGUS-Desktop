# Add-ons Store

Argus updates arrive in the app. Add-ons are sold separately in the Store: skins (looks), features and desktop widgets.

Status: parked on its own branch, `argus/addons-store`, until the gateway endpoints below exist. Nothing here is on main.

## How paying works
The same way as the plans on the website (blazeinchue.pages.dev). There is no card processor:

1. **Choose how to pay.** The Store lists the gateway's payment methods (`GET /v1/billing/methods`, the list the website's checkout uses: MTN MoMo, Airtel Money, bank transfer).
2. **Send the amount, submit the reference.** The Store shows "Send exactly", the method's details (number or account, each with Copy) and its hint. The user pays outside Argus, then enters the transaction ID or transfer reference (the method's `ref_label`) and an optional note.
3. **Pending, then owned.** The add-on shows as Pending, with "Payment sent. It unlocks once it's confirmed." When the payment is confirmed it becomes the user's. Free add-ons skip checkout.

## Files
- `frontend/dist/store.js`: the Store view (`VIEWS.store`), the checkout, and both backends.
- `frontend/dist/store.css`: layout. It follows the window width (`@container dkbody`).
- `frontend/dist/store-catalog.js`: the sample catalog, in the shape `/v1/store/catalog` should return.
- `store_app.go`: `App.StoreAPI(method, path, body)`. The page's only way to reach the gateway. It adds the signed-in account's token, so the token never reaches the page.
- `internal/cloudai/store.go`: `Gateway.Store` and `StoreAllowed`. These hold the fixed list of paths the Store may call. Tested in `store_test.go`.
- Registration: `appwin.js` (window, minimum 560x420), `views.js` (launcher), `os.js` (rail), `index.html`, and the `shopping-bag` icon in `lucide.js`.

## Backends
The view talks to one object (see the header of `store.js`):

| Method | Returns |
| --- | --- |
| `catalog()` | `{ version, currency, categories: [{ id, name, icon }], items: [Item] }` |
| `entitlements()` | `{ [itemId]: { owned, installed, pending } }` |
| `methods()` | the `methods` array of `/v1/billing/methods` |
| `purchase(id, pay)` | `{ status: "owned" \| "pending" }` or `{ error }`. `pay` is `{ method, reference, note }`, or `null` for a free add-on. |
| `install(id)` / `uninstall(id)` | `{ ok: true }` or `{ error }` |

- **Sample backend** (the default). It uses the local catalog and three sample methods with placeholder details. It keeps entitlements in localStorage (`argus.store.ent`) and confirms a payment about 4 seconds after the reference goes in. A note in the Store says nothing is charged.
- **Gateway backend.** Used only once `GET /v1/store/catalog` answers with `items`. Until then everything stays on the sample, so nobody can pay for an add-on the gateway can't unlock.

## What the gateway needs (blaze-gateway Worker)
All calls carry the account token, as the website's do.

| Endpoint | Body | Answer |
| --- | --- | --- |
| `GET /v1/store/catalog` | | the catalog above. A paid item may carry `amounts: { "<currency>": "<display>" }` so each method shows its own currency. |
| `GET /v1/store/entitlements` | | `{ items: { [id]: { owned, installed, pending } } }` |
| `POST /v1/store/pay` | `{ item, method, reference, note? }` | `{ status: "pending" }`. The payment goes into the same review queue as plan payments. Confirming it marks the item owned. |
| `POST /v1/store/install`, `/v1/store/uninstall` | `{ item }` | `{ ok: true }` (lets installs follow the account to other PCs) |

`GET /v1/billing/methods` and `GET /v1/billing/me` already exist and are reused as they are.

## Skins
A skin item names an `ArgusLooks` id in `look`. Preview paints that look without saving it. Stop preview, closing the window, or leaving the Store puts the saved look back. Apply and Keep save it with `ArgusLooks.set`. A Pending skin can still be previewed. The two paid sample skins preview with existing looks until their own CSS ships. The earth images and `--earth` variables are never touched.

## Not done yet
- The `/v1/store/*` endpoints on the gateway, and confirming add-on payments in its admin.
- An add-on runtime. Installing a feature or widget only records the entitlement for now.
