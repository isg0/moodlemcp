// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import "testing"

// The text beside an operator may be the first of the page: a delimiter
// alone on its line joins it, and its size sets how large a limit may be.
func TestOperatorAfterTheFirstTextOfThePage(t *testing.T) {
	t.Parallel()
	const h = ruleH
	mid := 60 - (hangMax+homeMin)/2*h
	p := runsOf(glyphRun("x", 107, 112, mid, h), textRun{text: "(", x0: 100, x1: 105, y: 60, h: h, hang: true})
	if !p.joinStranded() || p.runs[1].line != p.runs[0].line {
		t.Errorf("the delimiter stayed alone: lines %q", p.lines)
	}
	p = runsOf(glyphRun("x", 125, 135, mid, 1.2*h), glyphRun("x", 105, 115, 62, 0.95*h), textRun{text: "∑", x0: 100, x1: 120, y: 60, h: h, hang: true})
	if l, ok := p.lookOp(2); !ok || l.upper == nil {
		t.Errorf("no limit found beside larger text: %+v", l)
	}
}
