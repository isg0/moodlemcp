// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (web/scripts/check-go-release-age.ts).
/**
 * Fails when a Go module in the given go.mod directories was published less
 * than MIN_AGE_DAYS ago (supply-chain hardening, the release-age policy taken from the host app). Bun enforces the
 * same rule for npm through `minimumReleaseAge` in bunfig.toml.
 *
 * Usage: bun scripts/check-go-release-age.ts . devtools devtools/golangci
 *
 * With GO_LIST_DIR set it reads the module lists from files instead of
 * running go (CI: a job on the pinned Go image writes them, so the Bun job
 * needs no Go): one file per directory, named by modulesFile(), holding the
 * output of `go list -m -f FORMAT all` with the FORMAT below.
 */
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const MIN_AGE_DAYS = 14;

/**
 * Exact versions the user accepted before they are 14 days old, each with a
 * reason and an expiry (the day the rule would allow it anyway). An entry
 * stops counting after it expires; delete it then.
 */
const EXCEPTIONS: { module: string; until: string; reason: string }[] = [
	{
		module: 'golang.org/x/net@v0.64.0',
		until: '2026-12-22',
		reason:
			'fixes GO-2026-7051 and GO-2026-7052 (dev tooling in devtools/); the user chose to upgrade early'
	},
	{
		module: 'golang.org/x/crypto@v0.60.0',
		until: '2026-12-18',
		reason: 'required by golang.org/x/net v0.64.0 (same early upgrade)'
	}
];

function excepted(id: string): boolean {
	const today = new Date().toISOString().slice(0, 10);
	return EXCEPTIONS.some((e) => e.module === id && today <= e.until);
}

interface GoModule {
	path: string;
	version: string;
	main: boolean;
	/** Publish time as reported by the module proxy, empty for local modules. */
	time: string;
}

/** The go list format; .gitlab-ci.yml (deps:modules) uses the same one. */
const FORMAT =
	'{{.Path}}|{{.Version}}|{{.Main}}|{{if .Time}}{{.Time.Format "2006-01-02T15:04:05Z07:00"}}{{end}}';

/** The module list file of a directory under GO_LIST_DIR: "." is "_.txt". */
function modulesFile(dir: string): string {
	return `${dir.replace(/[/.]/g, '_')}.txt`;
}

function goList(dir: string): string {
	const from = process.env.GO_LIST_DIR;
	if (from) {
		return readFileSync(join(from, modulesFile(dir)), 'utf8');
	}
	const proc = spawnSync('go', ['list', '-m', '-f', FORMAT, 'all'], { cwd: dir, encoding: 'utf8' });
	if (proc.status !== 0) {
		throw new Error(`go list failed in ${dir}: ${proc.stderr}`);
	}
	return proc.stdout;
}

function listModules(dir: string): GoModule[] {
	return goList(dir)
		.split('\n')
		.filter((line) => line !== '')
		.map((line) => {
			const [path = '', version = '', main = '', time = ''] = line.split('|');
			return { path, version, main: main === 'true', time };
		});
}

const dirs = process.argv.slice(2);
if (dirs.length === 0) {
	console.error('usage: check-go-release-age.ts <dir-with-go.mod>...');
	process.exit(2);
}

const cutoff = Date.now() - MIN_AGE_DAYS * 24 * 60 * 60 * 1000;
const tooNew: string[] = [];
for (const dir of dirs) {
	for (const mod of listModules(dir)) {
		if (mod.main || mod.time === '') continue;
		if (Date.parse(mod.time) > cutoff && !excepted(`${mod.path}@${mod.version}`)) {
			tooNew.push(`${mod.path}@${mod.version} published ${mod.time.slice(0, 10)} (${dir})`);
		}
	}
}

if (tooNew.length > 0) {
	console.error(`Go modules younger than ${String(MIN_AGE_DAYS)} days:\n  ${tooNew.join('\n  ')}`);
	process.exit(1);
}
console.log(`All Go modules are at least ${String(MIN_AGE_DAYS)} days old.`);
