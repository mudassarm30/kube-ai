# Installs kube on Windows. Downloads kube-windows-<arch>.exe from $env:KUBE_RELEASE_URL,
# verifies it against SHA256SUMS, puts it in %USERPROFILE%\.kube-ai\bin, adds that folder to
# the user PATH, and runs `kube init` in the background.
$ErrorActionPreference = 'Stop'
if (-not $env:KUBE_RELEASE_URL) { throw 'Set KUBE_RELEASE_URL to the release download folder' }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$asset = "kube-windows-$arch.exe"
$home_ = if ($env:KUBE_AI_HOME) { $env:KUBE_AI_HOME } else { Join-Path $env:USERPROFILE '.kube-ai' }
$bin = Join-Path $home_ 'bin'
New-Item -ItemType Directory -Force -Path $bin | Out-Null
$tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Invoke-WebRequest "$env:KUBE_RELEASE_URL/$asset" -OutFile "$tmp\kube.exe"
  Invoke-WebRequest "$env:KUBE_RELEASE_URL/SHA256SUMS" -OutFile "$tmp\SHA256SUMS"
  $want = (Get-Content "$tmp\SHA256SUMS" | Where-Object { $_ -match " $([regex]::Escape($asset))$" }) -split ' ' | Select-Object -First 1
  $got = (Get-FileHash "$tmp\kube.exe" -Algorithm SHA256).Hash.ToLower()
  if (-not $want -or $want -ne $got) { throw "checksum mismatch for $asset" }
  Copy-Item "$tmp\kube.exe" (Join-Path $bin 'kube.exe') -Force
} finally { Remove-Item -Recurse -Force $tmp }
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if ($userPath -notlike "*$bin*") { [Environment]::SetEnvironmentVariable('Path', "$bin;$userPath", 'User') }
Start-Process -WindowStyle Hidden -FilePath (Join-Path $bin 'kube.exe') -ArgumentList 'init'
Write-Host "kube installed to $bin\kube.exe. Open a new terminal, then run: kube"
