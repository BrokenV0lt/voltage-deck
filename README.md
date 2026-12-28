# Voltage Deck

The Windows app and the firmware for the **Voltage Deck**, a 12-key stream deck built on a Raspberry Pi Pico (RP2040) or Pico 2 (RP2350).

- **Download:** https://brokenv0lt.github.io/voltage-deck/ (the setup wizard, the app on its own, and every earlier version)
- **License:** MIT, covering both the app and the firmware. See [LICENSE](LICENSE). The deck's circuit board and case designs are not part of this repository.
- **Code signing policy:** [CODE_SIGNING.md](CODE_SIGNING.md). Free code signing provided by [SignPath.io](https://signpath.io), certificate by [SignPath Foundation](https://signpath.org).
- **Privacy:** [PRIVACY.md](PRIVACY.md)

## What the app does
- Runs an action for each key: hotkeys, typed text, media keys, programs, websites, sounds, OBS scenes/mute/recording/streaming/sources, Twitch clips/markers/ads/chat, page and profile switching, and multi-step actions with waits.
- Supports hold and double-tap on each key, pages and profiles, per-game profiles, live OBS key lights, and a sound board on any audio output.
- Keys can act like a real keyboard (held as long as you press) or as a MIDI controller for music software such as FL Studio.
- Shares a profile as one `.voltagedeck` file.
- Installs, updates and talks to the deck's firmware.

## Layout
| Folder | What |
|---|---|
| `app/` | The Windows app: Go 1.24, plain Win32, no outside modules. Run tests with `cd app && go test ./...`. |
| `firmware/` | The Voltage firmware: C, Pico SDK 2.3 and TinyUSB. It's built for both chips and embedded in the app. |
| `installer/` | The setup wizard (NSIS). |
| `.github/workflows/release.yml` | The release build. Every published binary comes from this workflow, so it can be traced to the source. |

## Building
Pushing a tag `vX.Y.Z` runs the release workflow, which:
1. Builds the firmware for the Pico and the Pico 2.
2. Builds and tests the app (the app embeds the firmware).
3. Builds the setup wizard.
4. Sends both executables to SignPath to be signed.
5. Attaches the signed files to the GitHub release.

To build on your own machine, follow the same steps as the workflow.

## Third-party
- The settings gear icon comes from Microsoft's Fluent UI System Icons (MIT).
- The firmware uses the Raspberry Pi Pico SDK (BSD-3-Clause) and TinyUSB (MIT).
