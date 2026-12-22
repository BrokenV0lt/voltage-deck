# Code signing policy

Free code signing provided by [SignPath.io](https://signpath.io), certificate by [SignPath Foundation](https://signpath.org).

## What gets signed
Only these files, built by this repository's release workflow (`.github/workflows/release.yml`) from the tagged source:
- `Voltage Deck.exe`: the app, with the Voltage firmware built from `firmware/` embedded in it.
- `Voltage-Deck-Setup-X.Y.Z.exe`: the setup wizard.

Every signing request is approved by hand. Nothing built outside the workflow is signed.

## Team
| Role | Who |
|---|---|
| Author / committer | [BrokenV0lt](https://github.com/BrokenV0lt) |
| Reviewer | [BrokenV0lt](https://github.com/BrokenV0lt). Changes from anyone else are reviewed before they're merged. |
| Approver (signing) | [BrokenV0lt](https://github.com/BrokenV0lt) |

Multi-factor authentication is required on both GitHub and SignPath.

## Privacy
See [PRIVACY.md](PRIVACY.md). The app has no tracking or analytics. It sends nothing about you anywhere unless you turn on a feature that needs it.
