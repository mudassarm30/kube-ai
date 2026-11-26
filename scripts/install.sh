#!/usr/bin/env sh
# Installs kube on Linux or macOS. Downloads the binary for this OS/arch from
# $KUBE_RELEASE_URL, verifies it against SHA256SUMS, puts it in ~/.kube-ai/bin,
# adds that folder to PATH, and runs `kube init` in the background.
# kube starts with no Kubernetes knowledge; it learns each tool on first use.
set -eu
: "${KUBE_RELEASE_URL:?set KUBE_RELEASE_URL to the release download folder}"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) echo "unsupported CPU $(uname -m)"; exit 1 ;; esac
asset="kube-${os}-${arch}"
home="${KUBE_AI_HOME:-$HOME/.kube-ai}"
mkdir -p "$home/bin"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
curl -fsSL "$KUBE_RELEASE_URL/$asset" -o "$tmp/kube"
curl -fsSL "$KUBE_RELEASE_URL/SHA256SUMS" -o "$tmp/SHA256SUMS"
want=$(grep " $asset\$" "$tmp/SHA256SUMS" | cut -d' ' -f1)
if command -v sha256sum >/dev/null; then got=$(sha256sum "$tmp/kube" | cut -d' ' -f1); else got=$(shasum -a 256 "$tmp/kube" | cut -d' ' -f1); fi
[ -n "$want" ] && [ "$want" = "$got" ] || { echo "checksum mismatch for $asset"; exit 1; }
install -m 0755 "$tmp/kube" "$home/bin/kube"
line="export PATH=\"$home/bin:\$PATH\""
for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
  [ -f "$rc" ] && ! grep -qF "$home/bin" "$rc" && printf '\n%s\n' "$line" >> "$rc"
done
( "$home/bin/kube" init >/dev/null 2>&1 & )
echo "kube installed to $home/bin/kube. Open a new terminal, then run: kube"
