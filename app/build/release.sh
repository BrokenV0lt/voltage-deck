#!/bin/sh
# Tests, then builds build/Voltage Deck.exe and the setup wizard. Usage: sh build/release.sh 2.5.3
# Needs fw/voltage-deck-rp2040.uf2 and -rp2350.uf2 (built from ../firmware; not in git).
set -e
[ "$(go env GOVERSION)" = go1.24.7 ] || { echo "use Go 1.24.7: changing build tools can set off antivirus programs" >&2; exit 1; }
cd "$(dirname "$0")/.."; v="$1"
grep -q "AppVersion = \"$v\"" config.go || { echo "config.go has another version" >&2; exit 1; }
go test -count=1 .
sed -i "s/version=\"[0-9.]*\" processorArchitecture=\"amd64\"/version=\"$v.0\" processorArchitecture=\"amd64\"/" build/mkres.py
python3 build/mkres.py rsrc_windows_amd64.syso build/app.ico
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w -buildid=" -o "build/Voltage Deck.exe" .
sh build/sign.sh "build/Voltage Deck.exe"
(cd ../installer && makensis -V2 -DVERSION="$v" -DAPPEXE="../app/build/Voltage Deck.exe" setup.nsi)
mv "../installer/Voltage-Deck-Setup-$v.exe" build/; sh build/sign.sh "build/Voltage-Deck-Setup-$v.exe"
sha256sum build/*.exe
