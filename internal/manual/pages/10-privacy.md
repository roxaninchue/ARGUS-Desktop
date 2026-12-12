# Privacy and your data

## Where your data lives
Everything is under ~/.argus (or ARGUS_HOME): chats and app state (desktop/), memory, skills, notepads, designs, media, browser profile, logs. Keys are in the system keychain (or keys.json).

## What leaves this computer
- What you send to a model goes to that model's provider.
- Sync (optional, with the Argus account) sends memory and chats encrypted with a passphrase only you know; the service stores scrambled copies. Private chats never sync.
- Nothing else is uploaded.

## Updates
Argus installs an update only when its checksums and signature verify.
