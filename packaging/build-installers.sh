#!/usr/bin/env sh
# Builds every Kube Shell installer into dist/installers/:
#   Windows  KubeShell-Setup-<v>-windows-{amd64,arm64}.exe   (NSIS: makensis)
#   Linux    kube-shell_<v>_{amd64,arm64}.deb, kube-shell-<v>.{x86_64,aarch64}.rpm   (nfpm)
#            kube-shell-<v>-linux-{amd64,arm64}.tar.gz
#   macOS    KubeShell-<v>-macos-universal.zip   ("Kube Shell.app", Intel + Apple Silicon)
#            KubeShell-<v>-macos-universal.pkg   (only when run on macOS: packaging/macos/build-pkg.sh)
# Needs: go, makensis, nfpm (go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest),
#        lipo (go install github.com/konoui/lipo@latest, or Xcode's), zip.
set -eu
cd "$(dirname "$0")/.."
VERSION="${VERSION:-0.1.0}"
export VERSION
PATH="$PATH:$(go env GOPATH)/bin"
OUT=dist/installers
rm -rf "$OUT" dist/macos && mkdir -p "$OUT" dist/macos

echo "== binaries"
[ -n "${SKIP_BUILD:-}" ] || ./scripts/build.sh

echo "== windows"
for arch in amd64 arm64; do
  ( cd packaging/windows && makensis -V2 -DVERSION="$VERSION" -DARCH=$arch \
      -DBIN="../../dist/kube-windows-$arch.exe" -DOUT="../../$OUT/KubeShell-Setup-$VERSION-windows-$arch.exe" kube.nsi )
done

echo "== linux"
for arch in amd64 arm64; do
  cfg=$(mktemp --suffix=.yaml 2>/dev/null || mktemp)
  sed -e "s/\${KUBE_ARCH}/$arch/g" -e "s/\${KUBE_VERSION}/$VERSION/g" packaging/linux/nfpm.yaml > "$cfg"
  for fmt in deb rpm; do
    nfpm package -f "$cfg" -p $fmt -t "$OUT/" >/dev/null
  done
  rm -f "$cfg"
  t=$(mktemp -d); d="$t/kube-shell-$VERSION"
  mkdir -p "$d"
  cp "dist/kube-linux-$arch" "$d/kube"
  cp packaging/linux/kube-shell.desktop packaging/assets/kube-shell-256.png README.md LICENSE "$d/"
  cat > "$d/install.sh" <<'SH'
#!/bin/sh
# Installs Kube Shell for the current user: ~/.local/bin/kube and an application-menu entry.
set -eu
here="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$HOME/.local/bin" "$HOME/.local/share/applications" "$HOME/.local/share/icons/hicolor/256x256/apps"
install -m 0755 "$here/kube" "$HOME/.local/bin/kube"
install -m 0644 "$here/kube-shell-256.png" "$HOME/.local/share/icons/hicolor/256x256/apps/kube-shell.png"
sed "s|^Exec=kube|Exec=$HOME/.local/bin/kube|" "$here/kube-shell.desktop" > "$HOME/.local/share/applications/kube-shell.desktop"
case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) echo 'export PATH="$HOME/.local/bin:$PATH"' >> "$HOME/.profile" ;; esac
"$HOME/.local/bin/kube" init >/dev/null 2>&1 || true
echo "Kube Shell installed. Open it from your application menu, or run: kube"
SH
  chmod +x "$d/install.sh"
  tar -C "$t" -czf "$OUT/kube-shell-$VERSION-linux-$arch.tar.gz" "kube-shell-$VERSION"
  rm -rf "$t"
done

echo "== macos"
APP="dist/macos/Kube Shell.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
lipo -create dist/kube-darwin-amd64 dist/kube-darwin-arm64 -output "$APP/Contents/Resources/kube"
chmod 0755 "$APP/Contents/Resources/kube"
cp packaging/macos/kube-shell "$APP/Contents/MacOS/kube-shell"
cp packaging/assets/kube-shell.icns "$APP/Contents/Resources/kube-shell.icns"
sed "s/__VERSION__/$VERSION/g" packaging/macos/Info.plist > "$APP/Contents/Info.plist"
( cd dist/macos && zip -qry "../../$OUT/KubeShell-$VERSION-macos-universal.zip" "Kube Shell.app" )
if [ "$(uname -s)" = Darwin ]; then
  packaging/macos/build-pkg.sh
else
  echo "   (.pkg is built on macOS: packaging/macos/build-pkg.sh — skipped on $(uname -s))"
fi

( cd "$OUT" && sha256sum * > SHA256SUMS 2>/dev/null || shasum -a 256 * > SHA256SUMS )
echo "== done"
ls -lh "$OUT"
