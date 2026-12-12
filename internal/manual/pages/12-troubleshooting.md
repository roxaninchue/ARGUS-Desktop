# Troubleshooting

## A model fails or nothing answers
Run /doctor: it checks models, the shell and tools. Check the model picker has a provider with a working key, and the daily spend cap.

## A provider stays in the picker after Remove
A key is still somewhere else: an environment variable or the keychain. Ask Argus "where is my key stored?" (argus_status).

## Argus can't see a page or a tab
On macOS background tabs only show title and address. Bring the tab forward, or ask Argus to open it.

## The browser or an app won't close
Ask Argus to close it ("close the browser"), or use the window's X. Closing the only tab closes the browser.

## Something else
Run /doctor first; it names most problems and how to fix them.
