#!/bin/sh
# Sign a Windows exe so SmartScreen and antivirus see who made it. Does nothing (and says so) until you set
# up a certificate. Usage: build/sign.sh "file.exe"
#
# Option A, a certificate file (.pfx) from a certificate seller:
#   export VD_SIGN_PFX=/path/to/cert.pfx VD_SIGN_PASS='…'
# Option B, Microsoft Artifact Signing (formerly Trusted Signing) through jsign (https://ebourg.github.io/jsign/):
#   export VD_TS_ENDPOINT=eus.codesigning.azure.net VD_TS_ACCOUNT=<account> VD_TS_PROFILE=<certificate profile>
#   export VD_TS_TOKEN=$(az account get-access-token --resource https://codesigning.azure.net --query accessToken -o tsv)
set -e
f="$1"
[ -f "$f" ] || { echo "sign.sh: no file $f" >&2; exit 1; }
ts=http://timestamp.digicert.com
if [ -n "$VD_SIGN_PFX" ]; then
  osslsigncode sign -pkcs12 "$VD_SIGN_PFX" -pass "$VD_SIGN_PASS" -n "Voltage Deck" -i https://brokenv0lt.github.io/voltage-deck/ \
    -h sha256 -t "$ts" -in "$f" -out "$f.signed" && mv "$f.signed" "$f"
  osslsigncode verify "$f" >/dev/null && echo "signed: $f"
elif [ -n "$VD_TS_ENDPOINT" ]; then
  jsign --storetype TRUSTEDSIGNING --keystore "$VD_TS_ENDPOINT" --storepass "$VD_TS_TOKEN" \
    --alias "$VD_TS_ACCOUNT/$VD_TS_PROFILE" --tsaurl http://timestamp.acs.microsoft.com --tsmode RFC3161 "$f"
  echo "signed: $f"
else
  echo "sign.sh: no certificate set up, so $f is NOT signed (see the comments in build/sign.sh)"
fi
