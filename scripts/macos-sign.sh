#!/bin/sh
# Signs one darwin binary with a Developer ID Application certificate
# (hardened runtime, Apple's secure timestamp) and has Apple notarize it,
# on Linux, with rcodesign (apple-codesign). Called by scripts/dist.sh
# before the binary is archived, so SHA256SUMS covers the signed file.
#
#   MACOS_SIGN_P12_FILE      the Developer ID Application certificate and key (.p12)
#   MACOS_SIGN_P12_PASSWORD  its password
#   MACOS_NOTARY_KEY_FILE    App Store Connect API key, as the JSON file that
#                            `rcodesign encode-app-store-connect-api-key` writes
#   MACOS_SIGN_IDENTIFIER    identifier in the signature (optional)
#
# A bare Mach-O file cannot carry a stapled ticket (only .app, .dmg and
# .pkg can). Gatekeeper therefore looks the ticket up online the first time
# a downloaded copy starts; offline, the first start is still blocked.
# Usage: scripts/macos-sign.sh <darwin binary>
set -eu
bin=${1:?usage: scripts/macos-sign.sh <darwin binary>}
: "${MACOS_SIGN_P12_FILE:?}" "${MACOS_SIGN_P12_PASSWORD:?}" "${MACOS_NOTARY_KEY_FILE:?}"
id=${MACOS_SIGN_IDENTIFIER:-io.github.route66traffic66-star.unagikuma}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf '%s' "$MACOS_SIGN_P12_PASSWORD" >"$work/pw"

rcodesign sign \
	--p12-file "$MACOS_SIGN_P12_FILE" --p12-password-file "$work/pw" \
	--binary-identifier "$id" \
	--code-signature-flags runtime --for-notarization \
	"$bin"

# Apple takes a zip (or dmg/pkg), not a bare binary.
cp "$bin" "$work/unagikuma"
(cd "$work" && zip -q unagikuma.zip unagikuma)
rcodesign notary-submit --api-key-file "$MACOS_NOTARY_KEY_FILE" --wait "$work/unagikuma.zip"
rcodesign verify "$bin"
