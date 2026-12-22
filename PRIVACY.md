# Privacy

Voltage Deck has no accounts, analytics, tracking or advertising. Your keys, profiles and settings stay on your PC in `%APPDATA%\Voltage Deck`.

## The app connects to

| Where | When | What's sent |
|---|---|---|
| `brokenv0lt.github.io` (GitHub Pages) | When it checks for updates. You can turn this off in Settings → System → Updates. | A normal web request for `latest.json` and, if you choose to update, the new app file. Nothing about you or your PC is included. GitHub may log the request like any web server. |
| OBS on your own PC (`localhost`) | Only if you turn on direct OBS control. | OBS WebSocket commands. Your OBS password is stored encrypted with Windows (DPAPI) and never leaves your PC. |
| `id.twitch.tv` and `api.twitch.tv` | Only if you set up Twitch actions and sign in. | The requests for the actions you press (clip, marker, ad, chat message). Your Twitch sign-in is stored encrypted with Windows (DPAPI). |
| Websites and programs you put on keys | When you press those keys. | Whatever those websites and programs do. They aren't part of Voltage Deck. |

## Things the app keeps only on your PC
- A crash log (`crash.txt`) and automatic backups of your profiles, both in the settings folder.
- **Copy diagnostics** puts a summary on your clipboard, and only you decide where it goes. It contains no passwords, sign-ins or file paths.
- A shared `.voltagedeck` profile contains only what you choose to share. It never includes your OBS password, your Twitch sign-in or your personal folder paths.

## Changes the app makes to Windows
All of these are for your Windows account only, with no administrator access needed:
- It installs into `%LOCALAPPDATA%\Programs\Voltage Deck`.
- It adds Start menu and desktop shortcuts and an Apps entry, and opens `.voltagedeck` files.
- It starts with Windows only if you turn that on.

Uninstall from Windows Settings → Apps to remove all of it. The uninstaller asks whether to keep your profiles.
