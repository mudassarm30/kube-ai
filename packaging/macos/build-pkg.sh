#!/bin/sh
# Builds KubeShell-<version>-macos.pkg from a built "Kube Shell.app". Runs on macOS
# (pkgbuild/productbuild ship with Xcode command-line tools).
# Optional signing and notarization:
#   KUBE_INSTALLER_IDENTITY="Developer ID Installer: ..."  KUBE_APP_IDENTITY="Developer ID Application: ..."
#   KUBE_NOTARY_PROFILE=<notarytool keychain profile>
set -eu
cd "$(dirname "$0")/../.."
VERSION="${VERSION:?set VERSION}"
APP="dist/macos/Kube Shell.app"
OUT="dist/installers/KubeShell-${VERSION}-macos-universal.pkg"
[ -d "$APP" ] || { echo "build the app first: packaging/build-installers.sh"; exit 1; }
if [ -n "${KUBE_APP_IDENTITY:-}" ]; then
  codesign --force --options runtime --timestamp --sign "$KUBE_APP_IDENTITY" "$APP/Contents/Resources/kube"
  codesign --force --options runtime --timestamp --sign "$KUBE_APP_IDENTITY" "$APP"
fi
root=$(mktemp -d); scripts=$(mktemp -d)
mkdir -p "$root/Applications" && cp -R "$APP" "$root/Applications/"
cp packaging/macos/postinstall "$scripts/postinstall"
pkgbuild --root "$root" --identifier dev.kube.shell --version "$VERSION" --scripts "$scripts" --install-location / dist/macos/component.pkg
sign=""; [ -n "${KUBE_INSTALLER_IDENTITY:-}" ] && sign="--sign $KUBE_INSTALLER_IDENTITY"
# shellcheck disable=SC2086
productbuild --package dist/macos/component.pkg $sign "$OUT"
if [ -n "${KUBE_NOTARY_PROFILE:-}" ]; then
  xcrun notarytool submit "$OUT" --keychain-profile "$KUBE_NOTARY_PROFILE" --wait
  xcrun stapler staple "$OUT"
fi
rm -rf "$root" "$scripts" dist/macos/component.pkg
echo "built $OUT"
