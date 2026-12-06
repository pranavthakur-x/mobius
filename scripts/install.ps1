$ErrorActionPreference = "Stop"

$Repo = "pranavthakur-x/mobius"
$InstallDir = if ($env:MOBIUS_INSTALL_DIR) { $env:MOBIUS_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Mobius\bin" }
$Version = if ($env:MOBIUS_VERSION) { $env:MOBIUS_VERSION } else { "latest" }

if ($Version -eq "latest") {
  $Release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "mobius-installer" }
  $Tag = $Release.tag_name
  if (-not $Tag) {
    throw "Could not resolve latest release tag from GitHub."
  }
} else {
  $Tag = if ($Version.StartsWith("v")) { $Version } else { "v$Version" }
}

$Ver = $Tag.TrimStart("v")
$Archive = "mobius_${Ver}_windows_amd64.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("mobius-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
  Write-Host "==> Downloading Mobius $Tag (windows/amd64)..."
  $ArchivePath = Join-Path $TmpDir $Archive
  $ChecksumsPath = Join-Path $TmpDir "checksums.txt"
  Invoke-WebRequest -Uri "$BaseUrl/$Archive" -OutFile $ArchivePath -UseBasicParsing
  Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $ChecksumsPath -UseBasicParsing

  $ExpectedHash = $null
  foreach ($line in Get-Content $ChecksumsPath) {
    if ($line -match "^([0-9a-fA-F]{64})\s+$([regex]::Escape($Archive))$") {
      $ExpectedHash = $Matches[1].ToLowerInvariant()
      break
    }
  }
  if (-not $ExpectedHash) {
    throw "Checksum entry for $Archive not found in checksums.txt."
  }

  $ActualHash = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($ActualHash -ne $ExpectedHash) {
    throw "SHA-256 verification failed for $Archive."
  }

  Expand-Archive -Path $ArchivePath -DestinationPath $TmpDir -Force
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Copy-Item -Path (Join-Path $TmpDir "mobius_${Ver}_windows_amd64\mobius.exe") -Destination (Join-Path $InstallDir "mobius.exe") -Force

  $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
  if (-not ($UserPath -split ";" | Where-Object { $_ -eq $InstallDir })) {
    $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    Write-Host "==> Added $InstallDir to your user PATH (restart your terminal to pick it up)."
  }

  Write-Host "==> Installed mobius $Tag to $(Join-Path $InstallDir 'mobius.exe')"
  Write-Host "Run 'mobius' for the terminal UI, or 'mobius ui --open' for the Workbench UI."
} finally {
  Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
