# Releasing Voltage Deck

1. Bump `AppVersion` in `config.go` and add the release notes at the top of `history.json`. A test checks that they match.
2. Run `build/release.sh X.Y.Z`. It runs vet and the tests, then builds two files:
   - `build/Voltage Deck.exe`, the app. The app updates itself from this file.
   - `build/Voltage-Deck-Setup-X.Y.Z.exe`, the setup wizard for first installs.
   Both are signed if a certificate is set up. See `build/sign.sh`.
3. Publish on the update page (`brokenv0lt.github.io/voltage-deck/`):
   - Copy the app to `Voltage-Deck-X.Y.Z.exe` and the setup to `Voltage-Deck-Setup-X.Y.Z.exe`.
   - Put the new entry (version, date, url, sha256, notes, setup) at the top of `releases.json` and in `latest.json`.
   - Commit and push.
   The app checks the sha256 before it installs an update, so sign first and hash afterwards. `release.sh` already does it in that order.

## Firmware
- Source is in `voltage-firmware/` (Pico SDK 2.x + TinyUSB).
- Build:
  - Pico: `cmake -S . -B build-pico -DPICO_BOARD=pico`, then `make -C build-pico`.
  - Pico 2: use `-DPICO_BOARD=pico2`.
- Copy both UF2 files into the app's `fw/` folder (they're built into the app) and bump `VoltageFirmwareVersion`.
- **Your own USB ID:** build with `-DVD_VID=0x.... -DVD_PID=0x....`. The default `1209:0001` is a test ID, so don't use it for decks you sell.
