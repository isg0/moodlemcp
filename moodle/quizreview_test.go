// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// The user's answers sit in form controls, which plain text loses.
func TestQuestionText(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ html, want string }{
		"single choice without numbers": {`<div class="content"><div class="qtext">Stable?</div>` +
			`<div class="r0"><input type="radio" checked="checked"><div class="d-flex"><div>Yes.</div></div></div>` +
			`<div class="r1"><input type="radio"><div class="d-flex"><div>No.</div></div></div></div>`,
			"Stable?\n(x) Yes.\n( ) No."},
		"numbers and icons": {`<div><input type="checkbox" checked><div><span class="answernumber">a. </span><div><p>A &amp; B</p></div></div>` +
			` <span class="ms-1"><i class="icon fa fa-check" title="Richtig"></i></span></div><div><input type="checkbox"><div><span class="answernumber">b. </span><div>C</div></div></div>`,
			"[x] a. A & B [Richtig]\n[ ] b. C"},
		"typed answer in a gap": {`<p>The root of 2 is <input type="text" value="1.41&quot;">, about</p>`, `The root of 2 is [answer: 1.41"] , about`},
		"empty answers":         {`<input type="text" value=""><textarea rows="3"> </textarea><select><option value="">Choose...</option></select>`, "[no answer] [no answer] [no answer]"},
		"picked in a list": {`<table><tr><td>Heap</td><td><select><option value="0">Choose...</option><option selected="selected" value="1">O(n log n)</option></select></td></tr></table>`,
			"Heap [answer: O(n log n)]"},
		"essay":                           {`<textarea class="x">Line 1` + "\n" + `Line &lt;2&gt;</textarea>`, "[answer: Line 1\nLine <2>]"},
		"no controls that hold no answer": {`A<input type="hidden" value="sesskey"><input type="submit" value="Check"><input type="file">B`, "AB"},
		"scripts, also cut ones":          {`A<script>if (a < b) { x(); }</script>B<style>p{}</style>C<script>rest`, "ABC"},
		"without info box and history": {`<div class="info">Question 1</div><div class="content"><div>Text</div><div class="history clearfix">Steps</div></div>`,
			"Text"},
		"dragged into a text": {`<div class="qtext">A <span class="place1 drop active group1 readonly">&#160;<span class="accesshide">Blank 1</span></span> <i class="icon" title="Correct"></i>` +
			` is <span class="place2 drop active group2 readonly">&#160;<span class="accesshide">Blank 2</span></span> <span class="place3 drop active group1 readonly">&#160;<span class="accesshide">Blank 3</span></span>.</div>` +
			`<div class="answercontainer readonly"><div class="draggrouphomes1"><span class="draghome user-select-none choice1 group1">tree</span> <span class="draghome user-select-none choice2 group1"><b>heap</b> &amp; co</span> </div>` +
			`<div class="draggrouphomes2"><span class="draghome user-select-none choice1 group2 infinite">fast</span> </div></div>` +
			`<input type="hidden" id="q1_p1" class="placeinput place1 group1" name="q1_p1" value="2"><input type="hidden" class="placeinput place2 group2" value="1"><input type="hidden" class="placeinput place3 group1" value="0">`,
			"A [answer: heap & co] [Correct] is [answer: fast] [no answer] .\ntree heap & co\nfast"},
		"dragged onto a picture": {`<div class="qtext">Label it</div><div class="draghomes readonly"><div class="dragitemgroup1"><div class="group1 draghome user-select-none choice1">root</div>` +
			`<img src="x.png" alt="a leaf" class="group1 draghome user-select-none choice2"></div></div>` +
			`<input type="hidden" id="p1" name="p1" value="2" class="placeinput place1 group1"><input type="hidden" id="p2" name="p2" value="7" class="placeinput place2 group1">`,
			"Label it\nroot\n[image: a leaf]\nPlace 1: [answer: a leaf]\nPlace 2: [answer: choice 7]"},
		"markers on a picture": {`<div class="qtext">Mark it</div><input type="hidden" name="c1" value="10,20" class="choices choice1 noofdrags1">`,
			"Mark it\n[the places of the markers on the picture are not readable here; the website shows them]"},
		"marks inside the question": {"a\ue000b\ue001c\ue002d", "abcd"},
		"an icon without a title":   {`x <i class="icon fa"></i> <i>y</i>`, "x y"},
	} {
		if got := moodle.QuestionText(c.html); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}
