#!/bin/bash
set -euo pipefail

[[ $# -eq 1 && "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "usage: bin/release.sh <version>   notarized DMG on GitHub Releases"; exit 64; }

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
REPO="anq-no-one/reclaim"
TEAM_ID="R3XFQ7K885"
OP_ITEM="${RECLAIM_OP_ASC_KEY_ITEM:-op://Home/colouring - App Store Connect API}"
VERSION="$1"
TAG="v$1"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
cd "$ROOT"

[[ -z "$(git status --porcelain)" ]] || { echo "!! commit your changes first: the release is tagged on HEAD"; exit 1; }
git fetch --tags --quiet
COMMIT="$(git rev-parse HEAD)"
[[ -n "$(git branch -r --contains "$COMMIT")" ]] || { echo "!! push $COMMIT first: the release is tagged on GitHub"; exit 1; }
! git rev-parse -q --verify "refs/tags/$TAG" >/dev/null || { echo "!! tag $TAG exists"; exit 1; }
IDENTITY="$(security find-identity -v -p codesigning | grep -o "Developer ID Application: [^\"]*($TEAM_ID)" | head -1)" \
  || { echo "!! no Developer ID Application certificate for $TEAM_ID in the keychain"; exit 1; }

echo "-- App Store Connect key from 1Password"
KEY_ID="$(op read "$OP_ITEM/APP_STORE_KEY_ID")"
ISSUER_ID="$(op read "$OP_ITEM/APP_STORE_ISSUER_ID")"
KEY_PATH="$WORK/AuthKey_$KEY_ID.p8"
content="$(op read "$OP_ITEM/APP_STORE_KEY_CONTENT")"
if [[ "$content" == *BEGIN* ]]; then printf '%s\n' "$content" >"$KEY_PATH"; else printf '%s' "$content" | base64 -d >"$KEY_PATH"; fi
chmod 600 "$KEY_PATH"

echo "-- test and build $VERSION"
go test ./...
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$WORK/reclaim-$arch" .
done
mkdir "$WORK/dmg"
lipo -create -output "$WORK/dmg/reclaim" "$WORK/reclaim-arm64" "$WORK/reclaim-amd64"
cp LICENSE "$WORK/dmg/LICENSE"

echo "-- sign"
codesign --sign "$IDENTITY" --options runtime --timestamp --identifier com.andrii.reclaim "$WORK/dmg/reclaim"
codesign --verify --strict "$WORK/dmg/reclaim"

echo "-- disk image"
DMG="$WORK/reclaim-$VERSION.dmg"
hdiutil create -volname reclaim -srcfolder "$WORK/dmg" -fs APFS -format UDZO -quiet "$DMG"
codesign --sign "$IDENTITY" --timestamp "$DMG"

echo "-- notarize"
xcrun notarytool submit "$DMG" --key "$KEY_PATH" --key-id "$KEY_ID" --issuer "$ISSUER_ID" --wait --timeout 1h
xcrun stapler staple "$DMG"
spctl --assess --type open --context context:primary-signature --verbose "$DMG"
cp "$DMG" "$WORK/reclaim.dmg"

echo "-- GitHub release $TAG"
gh release create "$TAG" --repo "$REPO" --target "$COMMIT" --title "reclaim $VERSION" --generate-notes \
  "$DMG" "$WORK/reclaim.dmg"
git fetch --tags --quiet
echo "-- released: https://github.com/$REPO/releases/tag/$TAG"
