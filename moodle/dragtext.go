// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"regexp"
	"strconv"
	"strings"
)

// Drag-and-drop questions (qtype_ddwtos, ddimageortext, ddmarker) keep
// what the user placed in hidden inputs, which a script of the page draws:
// a place holds the number of a choice in its group.
var (
	reClass  = regexp.MustCompile(`(?i)\bclass="([^"]*)"`)
	rePicAlt = regexp.MustCompile(`(?i)\balt="([^"]*)"`)
	reHome   = regexp.MustCompile(`(?i)<(?:span|div|img)\b[^>]*\bclass="[^"]*\bdraghome\b[^"]*"[^>]*>`)
	reGap    = regexp.MustCompile(`(?is)<span\b[^>]*\bclass="place(\d+) drop\b[^"]*"[^>]*>.*?</span>\s*</span>`)
	rePlace  = regexp.MustCompile(`\bplace(\d+)\b`)
	reNth    = regexp.MustCompile(`\bchoice(\d+)\b`)
	reSet    = regexp.MustCompile(`\bgroup(\d+)\b`)
	reMarker = regexp.MustCompile(`\bchoices\b`)
)

// placedText puts what the user dragged into a question's HTML: into the
// gaps of a text, else as a list at the end. Of markers on a picture it
// only says that they are not readable here.
func placedText(s string) string {
	type place struct{ number, set, choice string }
	var places []place
	markers := false
	for _, tag := range reInput.FindAllString(s, -1) {
		class := group(reClass, tag)
		switch {
		case !strings.EqualFold(group(reType, tag), "hidden"):
		case strings.Contains(class, "placeinput"):
			places = append(places, place{group(rePlace, class), group(reSet, class), group(reValue, tag)})
		case reMarker.MatchString(class) && reNth.MatchString(class):
			markers = true
		}
	}
	if markers {
		return s + "<p>[the places of the markers on the picture are not readable here; the website shows them]</p>"
	}
	if len(places) == 0 {
		return s
	}
	homes := map[[2]string]string{}
	at := reHome.FindAllStringIndex(s, -1)
	for i, h := range at {
		tag, end := s[h[0]:h[1]], len(s)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		text := group(rePicAlt, tag)
		if !strings.HasPrefix(strings.ToLower(tag), "<img") {
			text, _, _ = strings.Cut(s[h[1]:end], "</div>")
			text = strings.TrimSpace(text)
		}
		class := group(reClass, tag)
		homes[[2]string{group(reSet, class), group(reNth, class)}] = text
	}
	answers := map[string]string{}
	for _, p := range places {
		switch text, ok := homes[[2]string{p.set, p.choice}]; {
		case p.choice == "" || p.choice == "0":
			answers[p.number] = answerText("")
		case !ok || HTMLText(text) == "":
			answers[p.number] = answerText("choice " + p.choice)
		default:
			answers[p.number] = answerText(text)
		}
	}
	if reGap.MatchString(s) {
		return reGap.ReplaceAllStringFunc(s, func(m string) string {
			if a, ok := answers[group(reGap, m)]; ok {
				return a
			}
			return m
		})
	}
	var list strings.Builder
	for _, p := range places {
		n, _ := strconv.Atoi(p.number)
		list.WriteString("<p>Place " + strconv.Itoa(n) + ":" + answers[p.number] + "</p>")
	}
	return s + list.String()
}
