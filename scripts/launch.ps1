# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Windows counterpart of launch.sh for MCP clients that start PowerShell
# (the plugin itself runs launch.sh through sh, which Git for Windows
# provides). Not tested on a Windows machine yet. Same order:
# MOODLEMCP_BIN, a checked prebuilt in dist\ of the wanted version, a
# checked release (MOODLEMCP_VERSION, else the plugin's own version;
# re-checked before every start; signed SHA256SUMS, whose trusted comment
# names the release, when the plugin holds scripts\minisign.pub and
# minisign can read it (2.0 or later for an SLH-DSA key), else a note and
# SHA256SUMS alone; from
# GitHub Releases, https only, also across redirects; a fork in
# MOODLEMCP_GITHUB_REPO, MOODLEMCP_GITHUB_TOKEN only to the GitHub API for
# such a fork and never across a redirect; MOODLEMCP_VERSION=source skips
# it), else a build
# from source with Go 1.27.4 or later. Writes nothing to stdout, never
# prints a token; only the server gets the token variables, never a
# helper it runs (minisign, go).
$ErrorActionPreference = 'Stop'
function Say($m) { [Console]::Error.WriteLine("moodlemcp launcher: $m") }

# Invoke-Bare runs a helper (a version check, minisign, go) without the
# token variables: only the server this script hands over to gets them.
$tokenVars = 'MOODLE_TOKEN', 'MOODLEMCP_HTTP_TOKEN', 'MOODLEMCP_GITHUB_TOKEN'
function Invoke-Bare([scriptblock]$Block) {
	$saved = @{}
	foreach ($n in $tokenVars) {
		$saved[$n] = [Environment]::GetEnvironmentVariable($n)
		[Environment]::SetEnvironmentVariable($n, $null)
	}
	try { & $Block } finally {
		foreach ($n in $tokenVars) { [Environment]::SetEnvironmentVariable($n, $saved[$n]) }
	}
}

if ($env:MOODLEMCP_BIN) { & $env:MOODLEMCP_BIN @args; exit $LASTEXITCODE }

$root = if ($env:CLAUDE_PLUGIN_ROOT) { $env:CLAUDE_PLUGIN_ROOT } else { Split-Path -Parent $PSScriptRoot }
$arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq 'Arm64') { 'arm64' } else { 'amd64' }
$name = "moodlemcp-windows-$arch.exe"

# Puts a finished file in place in one step. On Linux and macOS,
# Move-Item -Force removes the target before it moves, so a start running
# the binary at that moment finds nothing; File.Move with overwrite is one
# rename there. Windows PowerShell 5.1 has no such overload, and on
# Windows Move-Item replaces the file in one call.
function Move-InPlace([string]$from, [string]$to) {
	if ($IsLinux -or $IsMacOS) { [IO.File]::Move($from, $to, $true) } else { Move-Item -Force $from $to }
}

function Test-Sum($file, $sums) {
	$line = Get-Content $sums | Where-Object { ($_ -split '\s+')[1] -replace '^\*', '' -eq $name } | Select-Object -First 1
	if (-not $line) { return $false }
	return (Get-FileHash -Algorithm SHA256 $file).Hash.ToLower() -eq ($line -split '\s+')[0].ToLower()
}

# The version this start wants: MOODLEMCP_VERSION, else the plugin's own.
$version = $env:MOODLEMCP_VERSION
$manifest = Join-Path $root '.claude-plugin\plugin.json'
if (-not $version -and (Test-Path $manifest)) {
	try { $version = (Get-Content -Raw $manifest | ConvertFrom-Json).version } catch { $version = $null }
}
# Digits and dots, an optional -suffix; never a path.
if ($version -and $version -ne 'source' -and $version -cnotmatch '^[0-9]+(\.[0-9]+)*(-[0-9A-Za-z.-]+)?$') {
	Say 'MOODLEMCP_VERSION (or the plugin version) must be a release such as 1.2.3, or "source"'; exit 1
}

# A prebuilt binary in dist\, only when it is the wanted version (a tag
# build says vX.Y.Z): a leftover build never stands in for the release.
$dist = Join-Path $root "dist\$name"
if (Test-Path $dist) {
	if (-not ((Test-Path "$root\dist\SHA256SUMS") -and (Test-Sum $dist "$root\dist\SHA256SUMS"))) {
		Say "dist\$name does not match dist\SHA256SUMS; refusing to run it"; exit 1
	}
	if (-not $version -or $version -eq 'source') {
		Say "dist\$name`: no release version is named (MOODLEMCP_VERSION=source, or no plugin version); not using it"
	} else {
		$ErrorActionPreference = 'Continue'
		$have = "$(Invoke-Bare { & $dist version 2> $null })".Trim()
		$ErrorActionPreference = 'Stop'
		if ($have -ceq "moodlemcp $version" -or $have -ceq "moodlemcp v$version") { & $dist @args; exit $LASTEXITCODE }
		Say "dist\$name is not version $version (a leftover build?); not using it"
	}
}

$cache = if ($env:CLAUDE_PLUGIN_DATA) { Join-Path $env:CLAUDE_PLUGIN_DATA 'bin' } elseif ($env:PLUGIN_DATA) { Join-Path $env:PLUGIN_DATA 'bin' } else { Join-Path $env:LOCALAPPDATA 'moodlemcp\bin' }
New-Item -ItemType Directory -Force -Path $cache | Out-Null
$goHint = 'install Go 1.27.4 or later (https://go.dev/dl/), set MOODLEMCP_VERSION to a released version, or set MOODLEMCP_BIN'

function Get-Sum($file) { (Get-FileHash -Algorithm SHA256 $file).Hash.ToLower() }

# A released binary: MOODLEMCP_VERSION, else the plugin's own version.
if ($version -and $version -ne 'source') {
	$dir = Join-Path $cache "release-$version"
	$bin = Join-Path $dir $name
	# A cached release runs only while it still has the digest it was
	# checked against when it was downloaded.
	if ((Test-Path $bin) -and (Test-Path "$bin.sha256")) {
		if ((Get-Sum $bin) -eq (Get-Content -Raw "$bin.sha256").Trim()) { & $bin @args; exit $LASTEXITCODE }
		Say "the cached $name $version no longer matches its digest; downloading it again"
	}
	$web = if ($env:MOODLEMCP_GITHUB_URL) { $env:MOODLEMCP_GITHUB_URL } else { 'https://github.com' }
	$api = if ($env:MOODLEMCP_GITHUB_API_URL) { $env:MOODLEMCP_GITHUB_API_URL } else { 'https://api.github.com' }
	if (-not $web.StartsWith('https://', [StringComparison]::OrdinalIgnoreCase)) { Say 'MOODLEMCP_GITHUB_URL must start with https://'; exit 1 }
	if (-not $api.StartsWith('https://', [StringComparison]::OrdinalIgnoreCase)) { Say 'MOODLEMCP_GITHUB_API_URL must start with https://'; exit 1 }
	$defaultRepo = 'isg0/moodlemcp'
	$repo = if ($env:MOODLEMCP_GITHUB_REPO) { $env:MOODLEMCP_GITHUB_REPO } else { $defaultRepo }
	# owner/name of letters, digits, - _ and ., neither part . or ..: never
	# a longer path.
	$parts = $repo -split '/'
	if ($repo -cnotmatch '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$' -or $parts[0].StartsWith('.') -or $parts[1] -eq '.' -or $parts[1] -eq '..') {
		Say 'MOODLEMCP_GITHUB_REPO must be owner/name'; exit 1
	}
	$token = $null
	if ($env:MOODLEMCP_GITHUB_TOKEN) {
		if ($repo -eq $defaultRepo) { Say 'MOODLEMCP_GITHUB_TOKEN is only sent for a fork in MOODLEMCP_GITHUB_REPO; downloading without it' }
		else { $token = $env:MOODLEMCP_GITHUB_TOKEN }
	}
	$sigKey = Join-Path $root 'scripts\minisign.pub'
	# $signed: the signature of SHA256SUMS is checked. That needs minisign,
	# 2.0 or later for an SLH-DSA key (its base64 starts with U0w, the
	# bytes "SL"); without it the release is checked against its
	# SHA256SUMS only, as without a key, so a plugin installs without it.
	$signed = $false
	if (Test-Path $sigKey) {
		$need = if ("$((Get-Content $sigKey -TotalCount 2)[1])".StartsWith('U0w')) { 2 } else { 0 }
		$ver = $null
		if (Get-Command minisign -ErrorAction SilentlyContinue) {
			# Windows PowerShell 5.1 turns a native tool's stderr into
			# errors, which 'Stop' would throw.
			$ErrorActionPreference = 'Continue'
			$out = Invoke-Bare { & minisign -v 2> $null }
			$ErrorActionPreference = 'Stop'
			$m = [regex]::Match("$out", '^minisign (\d+(\.\d+)*)')
			if ($m.Success) { $ver = $m.Groups[1].Value }
		}
		if (-not $ver) {
			$why = if ($need -eq 2) { ' (the key is SLH-DSA, a post-quantum signature, which needs minisign 2.0 or later)' } else { '' }
			Say "minisign is not installed, so the signature of release $version is not checked$why; checked against its SHA256SUMS only"
		} elseif ([int]$ver.Split('.')[0] -lt $need) {
			Say "minisign $ver is too old for the plugin's signing key: releases are signed with SLH-DSA, a post-quantum signature that minisign supports from 2.0 on; release $version is checked against its SHA256SUMS only"
		} else { $signed = $true }
	}
	New-Item -ItemType Directory -Force -Path $dir | Out-Null
	# Windows PowerShell 5.1 may not offer TLS 1.2 by default.
	[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
	Add-Type -AssemblyName System.Net.Http
	# Get-Url follows redirects by hand: https only, at most 5. With
	# -WithToken the first request goes to the GitHub API with the token;
	# a redirect (GitHub's signed download address) is followed without it.
	function Get-Url($url, $out, $accept, [switch]$WithToken) {
		$handler = New-Object System.Net.Http.HttpClientHandler
		$handler.AllowAutoRedirect = $false
		$client = New-Object System.Net.Http.HttpClient($handler)
		$client.Timeout = [TimeSpan]::FromMinutes(5)
		$send = $WithToken -and $token
		try {
			$uri = [Uri]$url
			for ($hop = 0; $hop -le 5; $hop++) {
				$req = New-Object System.Net.Http.HttpRequestMessage([System.Net.Http.HttpMethod]::Get, $uri)
				if ($send) {
					[void]$req.Headers.TryAddWithoutValidation('Authorization', "Bearer $token")
					[void]$req.Headers.TryAddWithoutValidation('Accept', $accept)
					[void]$req.Headers.TryAddWithoutValidation('X-GitHub-Api-Version', '2022-11-28')
				}
				$resp = $client.SendAsync($req).GetAwaiter().GetResult()
				try {
					$code = [int]$resp.StatusCode
					if ($code -ge 300 -and $code -lt 400) {
						$send = $false
						$next = $resp.Headers.Location
						if (-not $next) { throw 'a redirect without a location' }
						if (-not $next.IsAbsoluteUri) { $next = New-Object Uri($uri, $next) }
						if ($next.Scheme -ne 'https') { throw 'a redirect away from https' }
						$uri = $next
						continue
					}
					if ($code -ne 200) { throw "HTTP $code" }
					$fs = [IO.File]::Create($out)
					# The task's result would go to stdout, which is the MCP stream.
					try { $null = $resp.Content.CopyToAsync($fs).GetAwaiter().GetResult() } finally { $fs.Dispose() }
					return
				} finally { $resp.Dispose() }
			}
			throw 'too many redirects'
		} finally { $client.Dispose() }
	}
	# A private fork's files are its release's assets, by id.
	$assets = $null
	function Get-File($file, $out) {
		if ($token) {
			$id = ($assets | Where-Object { $_.name -ceq $file } | Select-Object -First 1).id
			if (-not ("$id" -match '^[0-9]+$')) { throw "no asset $file" }
			Get-Url "$api/repos/$repo/releases/assets/$id" $out 'application/octet-stream' -WithToken
		} else {
			Get-Url "$web/$repo/releases/download/v$version/$file" $out
		}
	}
	# Every run downloads into its own new directory; only checked
	# files are moved out of it, and it is removed on every way out.
	$tmp = Join-Path $dir ('download.' + [Guid]::NewGuid().ToString('N'))
	New-Item -ItemType Directory -Path $tmp | Out-Null
	$sums = Join-Path $tmp 'SHA256SUMS'
	$part = Join-Path $tmp $name
	$run = $false
	try {
		$ok = $false
		try {
			if ($token) {
				Get-Url "$api/repos/$repo/releases/tags/v$version" (Join-Path $tmp 'release.json') 'application/vnd.github+json' -WithToken
				$assets = (Get-Content -Raw (Join-Path $tmp 'release.json') | ConvertFrom-Json).assets
			}
			Get-File 'SHA256SUMS' $sums
			Get-File $name $part
			if ($signed) { Get-File 'SHA256SUMS.minisig' "$sums.minisig" }
			$ok = $true
		} catch { Say "could not download $name $version from GitHub; building from source instead (Go 1.27.4 or later; MOODLEMCP_VERSION names another release)" }
		if ($ok) {
			if ($signed) {
				# The trusted comment is signed too: it must name this
				# release, so an older signed SHA256SUMS cannot stand in
				# for a newer one (scripts/sign.sh writes exactly this).
				# Windows PowerShell 5.1 turns a native tool's stderr into
				# errors, which 'Stop' would throw.
				$ErrorActionPreference = 'Continue'
				$checked = Invoke-Bare { & minisign -V -p $sigKey -m $sums -x "$sums.minisig" 2> $null }
				$code = $LASTEXITCODE
				$ErrorActionPreference = 'Stop'
				if ($code -ne 0) { Say "the SHA256SUMS of release $version has no valid signature from the plugin's key; refusing it"; exit 1 }
				$trusted = $checked | ForEach-Object { "$_".TrimEnd("`r") } | Where-Object { $_.StartsWith('Trusted comment: ') } | Select-Object -First 1
				if (-not $trusted -or $trusted.Substring('Trusted comment: '.Length) -cne "moodlemcp $version SHA256SUMS") {
					Say "the signed SHA256SUMS is not the one of release $version; refusing it"; exit 1
				}
			} elseif (-not (Test-Path $sigKey)) {
				Say "the plugin has no signing key: release $version is checked against its SHA256SUMS only"
			}
			if (Test-Sum $part $sums) {
				# The digest first, then the binary: an interrupted update
				# leaves a mismatch, which the next start downloads again.
				Set-Content -NoNewline -Path "$tmp\$name.sha256" -Value (Get-Sum $part)
				Move-Item -Force "$tmp\$name.sha256" "$bin.sha256"
				# pwsh on Linux or macOS (where the tests run this script)
				# runs only a file with the execute bit; Windows needs none.
				if ($IsLinux -or $IsMacOS) { [IO.File]::SetUnixFileMode($part, [IO.UnixFileMode]'UserRead, UserWrite, UserExecute') }
				Move-InPlace $part $bin
				$run = $true
			} else {
				Say "the download of $name $version does not match its SHA256SUMS; not using it"
			}
		}
	} finally { Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $tmp }
	if ($run) { & $bin @args; exit $LASTEXITCODE }
}

if (-not (Test-Path "$root\go.mod")) { Say "no prebuilt binary and no source in $root"; exit 1 }
$files = Get-ChildItem -Path $root -Recurse -File -Include *.go, go.mod, go.sum, *.typ, *.tex |
	Where-Object { $_.FullName -notmatch '\\(dist|\.git)\\' } | Sort-Object FullName
$sums = ($files | ForEach-Object { (Get-FileHash -Algorithm SHA256 $_.FullName).Hash + ' ' + $_.FullName.Substring($root.Length) }) -join "`n"
$key = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash([Text.Encoding]::UTF8.GetBytes($sums))).Replace('-', '').Substring(0, 16).ToLower()
$bin = Join-Path $cache "src-$key\$name"
if (-not (Test-Path $bin)) {
	if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Say "no prebuilt binary and no Go toolchain to build one: $goHint"; exit 1 }
	Say "building moodlemcp from source (once per version) into $cache"
	New-Item -ItemType Directory -Force -Path (Split-Path $bin) | Out-Null
	$env:CGO_ENABLED = '0'
	# Each start builds under a name of its own, then renames it into
	# place: two starts at once never write or move the other's file.
	$part = "$bin.$PID.tmp"
	# Windows PowerShell 5.1 turns a native tool's stderr into errors,
	# which 'Stop' would throw (as for minisign above).
	$ErrorActionPreference = 'Continue'
	Push-Location $root
	try {
		Invoke-Bare { & go build -trimpath -ldflags "-s -w -X main.version=src-$key" -o $part ./cmd/moodlemcp 2>&1 | ForEach-Object { [Console]::Error.WriteLine("$_") } }
		$code = $LASTEXITCODE
	} finally { Pop-Location; $ErrorActionPreference = 'Stop' }
	if ($code -ne 0 -or -not (Test-Path $part)) {
		Remove-Item -Force -ErrorAction SilentlyContinue $part
		Say "the build failed (it needs Go 1.27.4 or later; or $goHint)"; exit 1
	}
	try { Move-InPlace $part $bin } catch {
		# Another start put the same build in place first and may be
		# running it (Windows keeps a running binary in place).
		Remove-Item -Force -ErrorAction SilentlyContinue $part
		if (-not (Test-Path $bin)) { Say "the build failed (it needs Go 1.27.4 or later; or $goHint)"; exit 1 }
	}
}
& $bin @args
exit $LASTEXITCODE
