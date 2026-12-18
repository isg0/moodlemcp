// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import "strings"

// metrics are the advances (per 1 of font size) of a font family's
// printable ASCII characters and the advances of its ligature glyphs.
type metrics struct {
	ascii [95]float64
	ligs  map[string]float64
}

// width is the advance of r, false when the table has none.
func (m *metrics) width(r rune) (float64, bool) {
	if m == nil || r < ' ' || r > '~' {
		return 0, false
	}
	return m.ascii[r-' '], true
}

// parseMetrics reads 95 advances per mille, separated by spaces.
func parseMetrics(s string, ligs map[string]float64) *metrics {
	m := &metrics{ligs: ligs}
	for i, f := range strings.Fields(s) {
		if i >= len(m.ascii) {
			break
		}
		n := 0
		for _, d := range f {
			n = n*10 + int(d-'0')
		}
		m.ascii[i] = float64(n) / 1000
	}
	return m
}

// The tables run from the space to "~". Calibri's ligature advances are
// those of the glyphs "ti" and "ft" in the title fonts of office exports.
var (
	calibriMetrics = parseMetrics(`226 267 401 498 507 715 682 221 303 303 498 498 250 306 252 386
		507 507 507 507 507 507 507 507 507 507 268 268 498 498 498 463 894
		579 544 533 615 488 459 631 623 252 319 520 420 855 646 662 517 673 543 459 487 642 567 890 519 487 468
		307 386 307 498 498 291
		479 525 423 525 498 305 471 525 229 239 455 229 799 525 527 525 525 349 391 335 525 452 715 433 453 395
		314 460 314 498`, map[string]float64{"ti": 0.557, "ft": 0.616})
	calibriBoldMetrics = parseMetrics(`226 326 438 498 507 729 705 233 312 312 498 498 258 306 267 430
		507 507 507 507 507 507 507 507 507 507 276 276 498 498 498 463 898
		606 561 529 630 488 459 637 631 267 331 547 423 874 659 676 532 686 563 473 495 653 591 906 551 520 478
		325 430 325 498 498 300
		494 537 418 537 503 316 474 537 246 255 480 246 813 537 538 537 537 355 399 347 537 473 745 459 474 397
		344 475 344 498`, nil)
	helveticaMetrics = parseMetrics(`278 278 355 556 556 889 667 191 333 333 389 584 278 333 278 278
		556 556 556 556 556 556 556 556 556 556 278 278 584 584 584 556 1015
		667 667 722 722 667 611 778 722 278 500 667 556 833 722 778 667 778 722 667 611 722 667 944 667 667 611
		278 278 278 469 556 333
		556 556 500 556 556 278 556 556 222 222 500 222 833 556 556 556 556 333 500 278 556 500 722 500 500 500
		334 260 334 584`, nil)
	helveticaBoldMetrics = parseMetrics(`278 333 474 556 556 889 722 238 333 333 389 584 278 333 278 278
		556 556 556 556 556 556 556 556 556 556 333 333 584 584 584 611 975
		722 722 722 722 667 611 778 722 278 556 722 611 833 722 778 667 778 722 667 611 722 667 944 667 667 611
		333 278 333 584 556 333
		556 611 556 611 556 333 611 611 278 278 556 278 889 611 611 611 611 389 556 333 611 556 778 556 556 500
		389 280 389 584`, nil)
)

// familyMetrics is the table of a font by its name (a subset prefix
// aside): Calibri, and Arial and the fonts that share Helvetica's
// widths; nil for others, and for narrow or condensed cuts.
func familyMetrics(name string) *metrics {
	if _, rest, ok := strings.Cut(name, "+"); ok && len(name)-len(rest) == 7 {
		name = rest
	}
	n := strings.ToLower(name)
	if strings.Contains(n, "narrow") || strings.Contains(n, "condensed") {
		return nil
	}
	bold := strings.Contains(n, "bold") || strings.Contains(n, "black")
	switch {
	case strings.Contains(n, "calibri"):
		if bold {
			return calibriBoldMetrics
		}
		return calibriMetrics
	case strings.Contains(n, "arial"), strings.Contains(n, "helvetica"),
		strings.Contains(n, "liberationsans"), strings.Contains(n, "arimo"):
		if bold {
			return helveticaBoldMetrics
		}
		return helveticaMetrics
	}
	return nil
}
