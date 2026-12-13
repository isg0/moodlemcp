# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Windows counterpart of launch.sh for MCP clients that start PowerShell
# (the plugin itself runs launch.sh through sh, which Git for Windows
# provides). Same order: MOODLEMCP_BIN, a checked prebuilt in dist\, a
# checked release download (MOODLEMCP_VERSION plus MOODLEMCP_GITLAB_TOKEN),
# else a build from source with Go. Writes nothing to stdout, never prints
# a token.
$ErrorActionPreference = 'Stop'
function Say($m) { [Console]::Error.WriteLine("moodlemcp launcher: $m") }

if ($env:MOODLEMCP_BIN) { & $env:MOODLEMCP_BIN @args; exit $LASTEXITCODE }

$root = if ($env:CLAUDE_PLUGIN_ROOT) { $env:CLAUDE_PLUGIN_ROOT } else { Split-Path -Parent $PSScriptRoot }
$arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq 'Arm64') { 'arm64' } else { 'amd64' }
$name = "moodlemcp-windows-$arch.exe"

function Test-Sum($file, $sums) {
	$line = Get-Content $sums | Where-Object { ($_ -split '\s+')[1] -replace '^\*', '' -eq $name } | Select-Object -First 1
	if (-not $line) { return $false }
	return (Get-FileHash -Algorithm SHA256 $file).Hash.ToLower() -eq ($line -split '\s+')[0].ToLower()
}

$dist = Join-Path $root "dist\$name"
if (Test-Path $dist) {
	if ((Test-Path "$root\dist\SHA256SUMS") -and (Test-Sum $dist "$root\dist\SHA256SUMS")) { & $dist @args; exit $LASTEXITCODE }
	Say "dist\$name does not match dist\SHA256SUMS; refusing to run it"; exit 1
}

$cache = if ($env:CLAUDE_PLUGIN_DATA) { Join-Path $env:CLAUDE_PLUGIN_DATA 'bin' } else { Join-Path $env:LOCALAPPDATA 'moodlemcp\bin' }
New-Item -ItemType Directory -Force -Path $cache | Out-Null

$token = if ($env:MOODLEMCP_GITLAB_TOKEN) { $env:MOODLEMCP_GITLAB_TOKEN } else { $env:GITLAB_TOKEN }
if ($env:MOODLEMCP_VERSION) {
	$dir = Join-Path $cache "release-$($env:MOODLEMCP_VERSION)"
	$bin = Join-Path $dir $name
	if (Test-Path $bin) { & $bin @args; exit $LASTEXITCODE }
	if ($token) {
		$gitlab = if ($env:MOODLEMCP_GITLAB_URL) { $env:MOODLEMCP_GITLAB_URL } else { 'https://gitlab.com' }
		$project = if ($env:MOODLEMCP_GITLAB_PROJECT) { $env:MOODLEMCP_GITLAB_PROJECT } else { 'isg0%2Fmoodlemcp' }
		$base = "$gitlab/api/v4/projects/$project/packages/generic/moodlemcp/$($env:MOODLEMCP_VERSION)"
		$tmp = Join-Path $cache "download-$($env:MOODLEMCP_VERSION).partial"
		New-Item -ItemType Directory -Force -Path $tmp | Out-Null
		try {
			$h = @{ 'PRIVATE-TOKEN' = $token }
			Invoke-WebRequest -UseBasicParsing -Headers $h -Uri "$base/SHA256SUMS" -OutFile "$tmp\SHA256SUMS"
			Invoke-WebRequest -UseBasicParsing -Headers $h -Uri "$base/$name" -OutFile "$tmp\$name"
			if (Test-Sum "$tmp\$name" "$tmp\SHA256SUMS") { Move-Item $tmp $dir; & $bin @args; exit $LASTEXITCODE }
			Say "the download of $name does not match its SHA256SUMS; not using it"
		} catch { Say "could not download $name from GitLab; building from source instead" }
	} else { Say 'MOODLEMCP_VERSION is set but no GitLab token; building from source instead' }
}

if (-not (Test-Path "$root\go.mod")) { Say "no prebuilt binary and no source in $root"; exit 1 }
$files = Get-ChildItem -Path $root -Recurse -File -Include *.go, go.mod, go.sum |
	Where-Object { $_.FullName -notmatch '\\(dist|\.git)\\' } | Sort-Object FullName
$sums = ($files | ForEach-Object { (Get-FileHash -Algorithm SHA256 $_.FullName).Hash + ' ' + $_.FullName.Substring($root.Length) }) -join "`n"
$key = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash([Text.Encoding]::UTF8.GetBytes($sums))).Replace('-', '').Substring(0, 16).ToLower()
$bin = Join-Path $cache "src-$key\$name"
if (-not (Test-Path $bin)) {
	if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Say 'no prebuilt binary and no Go toolchain to build one: install Go (https://go.dev/dl/) or set MOODLEMCP_BIN'; exit 1 }
	Say "building moodlemcp from source (once per version) into $cache"
	New-Item -ItemType Directory -Force -Path (Split-Path $bin) | Out-Null
	$env:CGO_ENABLED = '0'
	Push-Location $root
	try { & go build -trimpath -ldflags "-s -w -X main.version=src-$key" -o $bin ./cmd/moodlemcp 2>&1 | ForEach-Object { [Console]::Error.WriteLine($_) } }
	finally { Pop-Location }
	if (-not (Test-Path $bin)) { Say 'the build failed'; exit 1 }
}
& $bin @args
exit $LASTEXITCODE
