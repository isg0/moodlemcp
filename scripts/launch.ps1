# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Windows counterpart of launch.sh for MCP clients that start PowerShell
# (the plugin itself runs launch.sh through sh, which Git for Windows
# provides). Same order: MOODLEMCP_BIN, a checked prebuilt in dist\, a
# checked release (MOODLEMCP_VERSION, else the plugin's own version;
# re-checked before every start; signed SHA256SUMS when the plugin holds
# scripts\minisign.pub; MOODLEMCP_GITLAB_TOKEN only for another GitLab in
# MOODLEMCP_GITLAB_URL; MOODLEMCP_VERSION=source skips it), else a build
# from source with Go 1.27.4 or later. Writes nothing to stdout, never
# prints a token.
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
$goHint = 'install Go 1.27.4 or later (https://go.dev/dl/), set MOODLEMCP_VERSION to a released version, or set MOODLEMCP_BIN'

function Get-Sum($file) { (Get-FileHash -Algorithm SHA256 $file).Hash.ToLower() }

# A released binary: MOODLEMCP_VERSION, else the plugin's own version.
$version = $env:MOODLEMCP_VERSION
$manifest = Join-Path $root '.claude-plugin\plugin.json'
if (-not $version -and (Test-Path $manifest)) {
	try { $version = (Get-Content -Raw $manifest | ConvertFrom-Json).version } catch { $version = $null }
}
if ($version -and $version -ne 'source') {
	# Digits and dots, an optional -suffix; never a path.
	if ($version -cnotmatch '^[0-9]+(\.[0-9]+)*(-[0-9A-Za-z.-]+)?$') {
		Say 'MOODLEMCP_VERSION (or the plugin version) must be a release such as 1.2.3, or "source"'; exit 1
	}
	$dir = Join-Path $cache "release-$version"
	$bin = Join-Path $dir $name
	# A cached release runs only while it still has the digest it was
	# checked against when it was downloaded.
	if ((Test-Path $bin) -and (Test-Path "$bin.sha256")) {
		if ((Get-Sum $bin) -eq (Get-Content -Raw "$bin.sha256").Trim()) { & $bin @args; exit $LASTEXITCODE }
		Say "the cached $name $version no longer matches its digest; downloading it again"
	}
	$defaultGitlab = 'https://gitlab.com'
	$gitlab = if ($env:MOODLEMCP_GITLAB_URL) { $env:MOODLEMCP_GITLAB_URL } else { $defaultGitlab }
	$project = if ($env:MOODLEMCP_GITLAB_PROJECT) { $env:MOODLEMCP_GITLAB_PROJECT } else { 'isg0%2Fmoodlemcp' }
	$token = $null
	if ($env:MOODLEMCP_GITLAB_TOKEN) {
		if ($gitlab -eq $defaultGitlab) { Say 'MOODLEMCP_GITLAB_TOKEN is only sent to the GitLab in MOODLEMCP_GITLAB_URL; downloading without it' }
		else { $token = $env:MOODLEMCP_GITLAB_TOKEN }
	}
	$sigKey = Join-Path $root 'scripts\minisign.pub'
	$hasKey = Test-Path $sigKey
	if ($hasKey -and -not (Get-Command minisign -ErrorAction SilentlyContinue)) {
		Say "the plugin has a signing key but minisign is missing, so release $version cannot be checked; building from source instead"
	} else {
		New-Item -ItemType Directory -Force -Path $dir | Out-Null
		$base = "$gitlab/api/v4/projects/$project/packages/generic/moodlemcp/$version"
		$sums = Join-Path $dir 'SHA256SUMS.partial'
		# A token never follows a redirect.
		function Get-File($file, $out) {
			if ($token) {
				$r = Invoke-WebRequest -UseBasicParsing -Headers @{ 'PRIVATE-TOKEN' = $token } -MaximumRedirection 0 -Uri "$base/$file" -OutFile $out -PassThru
				if ($r.StatusCode -ne 200) { throw 'not 200' }
			} else {
				Invoke-WebRequest -UseBasicParsing -Uri "$base/$file" -OutFile $out
			}
		}
		$ok = $false
		try {
			Get-File 'SHA256SUMS' $sums
			Get-File $name "$bin.partial"
			if ($hasKey) { Get-File 'SHA256SUMS.minisig' "$sums.minisig" }
			$ok = $true
		} catch { Say "could not download $name $version from GitLab; building from source instead (Go 1.27.4 or later; MOODLEMCP_VERSION names another release)" }
		if ($ok) {
			if ($hasKey) {
				& minisign -V -q -p $sigKey -m $sums -x "$sums.minisig" *> $null
				if ($LASTEXITCODE -ne 0) { Say "the SHA256SUMS of release $version has no valid signature from the plugin's key; refusing it"; exit 1 }
			} else {
				Say "the plugin has no signing key: release $version is checked against its SHA256SUMS only"
			}
			if (Test-Sum "$bin.partial" $sums) {
				# The digest first, then the binary: an interrupted update
				# leaves a mismatch, which the next start downloads again.
				Set-Content -NoNewline -Path "$bin.sha256" -Value (Get-Sum "$bin.partial")
				Move-Item -Force "$bin.partial" $bin
				& $bin @args; exit $LASTEXITCODE
			}
			Say "the download of $name $version does not match its SHA256SUMS; not using it"
		}
	}
}

if (-not (Test-Path "$root\go.mod")) { Say "no prebuilt binary and no source in $root"; exit 1 }
$files = Get-ChildItem -Path $root -Recurse -File -Include *.go, go.mod, go.sum |
	Where-Object { $_.FullName -notmatch '\\(dist|\.git)\\' } | Sort-Object FullName
$sums = ($files | ForEach-Object { (Get-FileHash -Algorithm SHA256 $_.FullName).Hash + ' ' + $_.FullName.Substring($root.Length) }) -join "`n"
$key = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash([Text.Encoding]::UTF8.GetBytes($sums))).Replace('-', '').Substring(0, 16).ToLower()
$bin = Join-Path $cache "src-$key\$name"
if (-not (Test-Path $bin)) {
	if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Say "no prebuilt binary and no Go toolchain to build one: $goHint"; exit 1 }
	Say "building moodlemcp from source (once per version) into $cache"
	New-Item -ItemType Directory -Force -Path (Split-Path $bin) | Out-Null
	$env:CGO_ENABLED = '0'
	Push-Location $root
	try { & go build -trimpath -ldflags "-s -w -X main.version=src-$key" -o $bin ./cmd/moodlemcp 2>&1 | ForEach-Object { [Console]::Error.WriteLine($_) } }
	finally { Pop-Location }
	if (-not (Test-Path $bin)) { Say "the build failed (it needs Go 1.27.4 or later; or $goHint)"; exit 1 }
}
& $bin @args
exit $LASTEXITCODE
