# Models and API keys
Choosing models, adding providers, and where keys live.

## Choosing a model
The model picker in the composer (or /model) lists Auto and every provider you have a key for. Auto picks from your providers in order and moves on when one fails or is cooling down. Picking a fixed model uses it first. A daily spend cap (Settings) limits paid models; past it, Auto uses free providers only.

## Adding a provider
Settings or /accounts (API keys): pick the provider and paste its key. A key for the wrong provider is refused with the reason. Local models through Ollama need no key.

## Where keys are stored
A provider's key can be in any of these, checked in this order:
- an environment variable (for example GROQ_API_KEY), which Settings can't remove;
- the system keychain;
- ~/.argus/keys.json (when there is no keychain).
A provider stays in the model picker while any of these holds a key. argus_status (ask Argus "where is my key stored?") lists every place each key is, without showing the key.

## Key sync
Signed in to the Argus account, keys for the main providers can follow you to your other devices. They're encrypted on this computer first.
