// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"reflect"
	"testing"
	"time"
)

// hasStamp tells whether a type holds a time at any depth.
func hasStamp(t reflect.Type, seen map[reflect.Type]bool) bool {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t == reflect.TypeFor[stamp]() || t == reflect.TypeFor[time.Time]() {
		return true
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return false
	}
	seen[t] = true
	for i := range t.NumField() {
		if hasStamp(t.Field(i).Type, seen) {
			return true
		}
	}
	return false
}

// Every answer that carries a time names the zone it is in (and only
// those), and every time is a stamp: to the minute, in the user's zone.
func TestEveryAnswerWithTimesNamesItsZone(t *testing.T) {
	t.Parallel()
	outs := []any{whatsNewOut{}, dueOut{}, discussionsOut{}, postsOut{}, participantsOut{}, myCoursesOut{}, contentsOut{},
		assignmentsOut{}, calendarOut{}, quizzesOut{}, resourcesOut{}, groupsOut{}, recordingsOut{}, overviewOut{},
		gradeSumOut{}, admissionOut{}, gradingQOut{}, submissionsOut{}}
	for _, o := range outs {
		typ := reflect.TypeOf(o)
		_, named := typ.FieldByName("zoned")
		if times := hasStamp(typ, map[reflect.Type]bool{}); times != named {
			t.Errorf("%s: carries times %v, names the zone %v", typ.Name(), times, named)
		}
		if hasTime(typ, map[reflect.Type]bool{}) {
			t.Errorf("%s: holds a time.Time (not a stamp in the user's zone)", typ.Name())
		}
	}
}

func hasTime(t reflect.Type, seen map[reflect.Type]bool) bool {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t == reflect.TypeFor[time.Time]() {
		return true
	}
	if t.Kind() != reflect.Struct || t == reflect.TypeFor[stamp]() || seen[t] {
		return false
	}
	seen[t] = true
	for i := range t.NumField() {
		if hasTime(t.Field(i).Type, seen) {
			return true
		}
	}
	return false
}
