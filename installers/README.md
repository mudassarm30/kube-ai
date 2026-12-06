# Kube Shell installers (0.1.10)

| OS | File | Install |
|---|---|---|
| Ubuntu / Debian (x86-64) | `kube-shell_0.1.10_amd64.deb` | `sudo apt install ./kube-shell_0.1.10_amd64.deb` |
| Ubuntu / Debian (ARM64) | `kube-shell_0.1.10_arm64.deb` | `sudo apt install ./kube-shell_0.1.10_arm64.deb` |
| Fedora / RHEL / SUSE (x86-64) | `kube-shell-0.1.10-1.x86_64.rpm` | `sudo dnf install ./kube-shell-0.1.10-1.x86_64.rpm` |
| Fedora / RHEL / SUSE (ARM64) | `kube-shell-0.1.10-1.aarch64.rpm` | `sudo dnf install ./kube-shell-0.1.10-1.aarch64.rpm` |
| Any Linux, no root | `kube-shell-0.1.10-linux-{amd64,arm64}.tar.gz` | extract, then run `./install.sh` (installs to `~/.local/bin`) |
| Windows 10/11 (x64) | `KubeShell-Setup-0.1.10-windows-amd64.exe` | run it; no admin rights needed |
| Windows 11 (ARM) | `KubeShell-Setup-0.1.10-windows-arm64.exe` | run it; no admin rights needed |
| macOS 11+ (Intel + Apple Silicon) | `KubeShell-0.1.10-macos-universal.zip` | unzip and drag `Kube Shell.app` to Applications |

Checksums are in `SHA256SUMS` (`sha256sum -c SHA256SUMS`).

The installers are not code-signed. Windows SmartScreen may warn ("More info" → "Run anyway"), and macOS
Gatekeeper may block the app the first time: right-click `Kube Shell.app` → Open, or run
`xattr -dr com.apple.quarantine "/Applications/Kube Shell.app"`.

A macOS `.pkg` (which also links `kube` into `/usr/local/bin`) can only be built on a Mac:
`packaging/macos/build-pkg.sh`.

Rebuild everything with `VERSION=<v> packaging/build-installers.sh` (needs go, makensis, nfpm, lipo, zip).
