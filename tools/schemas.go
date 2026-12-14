// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

// Output schemas of the task-shaped tools (JSON Schema 2020-12, the MCP
// default). The tests validate every answer against its schema.

func oObj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func oArr(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

var (
	oStr      = map[string]any{"type": "string"}
	oInt      = map[string]any{"type": "integer"}
	oNum      = map[string]any{"type": "number"}
	oBool     = map[string]any{"type": "boolean"}
	oTime     = map[string]any{"type": "string", "format": "date-time"}
	oNullNum  = map[string]any{"type": []string{"number", "null"}}
	oStored   = map[string]any{"type": "boolean", "const": false}
	oStrList  = oArr(oStr)
	oTermView = oObj(map[string]any{"name": oStr, "from": oTime, "to": oTime, "truncated": oBool, "omitted": oInt,
		"excluded": oInt, "excludedNames": oStrList, "note": oStr}, "name")
	oMinute = map[string]any{"type": "string"}
	oWindow = oObj(map[string]any{"from": oMinute, "to": oMinute}, "from", "to")
)

var oDueItem = oObj(map[string]any{
	"kind": map[string]any{"type": "string", "enum": []string{"assignment", "quiz", "other"}},
	"id":   oInt, "cmid": oInt, "courseId": oInt, "course": oStr, "name": oStr, "due": oMinute,
	"status": map[string]any{"type": "string", "enum": []string{"not_submitted", "draft", "submitted", "graded", "reopened", "closed",
		"teaching", "unknown", "not_attempted", "in_progress", "attempted", "open"}},
	"needsAction": oBool, "overdue": oBool, "points": oNum, "grade": oStr,
	"participants": oInt, "submitted": oInt, "needsGrading": oInt,
	"opens": oMinute, "cutoff": oMinute, "extension": oMinute, "handInStep": oBool, "attempts": oInt, "attemptsAllowed": oInt,
	"action": oStr, "url": oStr,
}, "kind", "courseId", "name", "status", "needsAction")

var dueSchema = oObj(map[string]any{
	"term": oTermView, "window": oWindow,
	"counts": oObj(map[string]any{"total": oInt, "needsAction": oInt, "notSubmitted": oInt, "drafts": oInt, "submitted": oInt,
		"overdue": oInt, "assignments": oInt, "quizzes": oInt, "other": oInt, "teaching": oInt},
		"total", "needsAction", "notSubmitted", "drafts", "submitted", "overdue", "assignments", "quizzes", "other", "teaching"),
	"items": oArr(oDueItem), "courseNames": map[string]any{"type": "object", "additionalProperties": oStr}, "truncated": oBool, "omitted": oInt, "errors": oStrList, "incomplete": oBool, "stored": oStored,
}, "term", "window", "counts", "items", "stored")

var overviewSchema = oObj(map[string]any{
	"term": oTermView, "window": oWindow,
	"counts": oObj(map[string]any{"courses": oInt, "due": oInt, "needsAction": oInt, "overdue": oInt, "teaching": oInt},
		"courses", "due", "needsAction", "overdue", "teaching"),
	"courses": oArr(oObj(map[string]any{"id": oInt, "shortName": oStr, "fullName": oStr, "due": oInt, "needsAction": oInt,
		"grade": oStr, "progress": oNum, "start": oTime, "end": oTime}, "id", "shortName", "fullName", "due", "needsAction")),
	"next": oArr(oDueItem), "truncated": oBool, "errors": oStrList, "incomplete": oBool, "stored": oStored,
}, "term", "window", "counts", "courses", "next", "stored")

var gradeSumSchema = oObj(map[string]any{
	"term": oTermView,
	"courses": oArr(oObj(map[string]any{
		"courseId": oInt, "course": oStr, "graded": oInt, "items": oInt, "points": oNum, "maxGraded": oNum, "percent": oNum,
		"maxAll": oNum, "total": oStr, "rank": oInt, "users": oInt, "hidden": oInt, "leftOut": oStrList, "error": oStr,
		"lines": oArr(oObj(map[string]any{"name": oStr, "type": oStr, "module": oStr, "cmid": oInt, "grade": oStr, "points": oNum,
			"min": oNum, "max": oNum, "range": oStr, "percentage": oStr, "letter": oStr, "weight": oNum, "average": oStr,
			"rank": oInt, "users": oInt, "feedback": oStr, "gradedAt": oTime,
			"role": map[string]any{"type": "string", "enum": []string{"bonus", "exam"}}}, "name")),
	}, "courseId", "course", "graded", "items", "points", "maxGraded", "maxAll")),
	"errors": oStrList, "incomplete": oBool, "stored": oStored,
}, "term", "courses", "stored")

var oState = map[string]any{"type": "string", "enum": []string{"reached", "reachable", "missed", "unknown", "no_rule"}}

var oTotals = map[string]any{
	"achieved": oNum, "bonus": oNum, "lost": oNum, "open": oNum, "total": oNum, "required": oNullNum, "needed": oNullNum, "state": oState,
}

var oTotalsReq = []string{"achieved", "bonus", "lost", "open", "total", "required", "needed", "state"}

func withName(props map[string]any) map[string]any {
	out := map[string]any{"name": oStr}
	for k, v := range props {
		out[k] = v
	}
	return out
}

var admissionSchema = oObj(map[string]any{
	"term": oTermView,
	"courses": oArr(oObj(map[string]any{
		"courseId": oInt, "course": oStr,
		"ruleSource": map[string]any{"type": "string", "enum": []string{"input", "host", "none"}},
		"rule":       ruleSchema, "state": oState, "summary": oStr,
		"combined": oObj(oTotals, oTotalsReq...),
		"perSheet": oObj(map[string]any{"passed": oInt, "failed": oInt, "open": oInt, "unknown": oInt, "allowedFails": oInt, "state": oState},
			"passed", "failed", "open", "allowedFails", "state"),
		"groups": oArr(oObj(withName(oTotals), append([]string{"name"}, oTotalsReq...)...)),
		"sheets": oArr(oObj(map[string]any{"title": oStr, "due": oMinute, "achieved": oNullNum, "max": oNullNum,
			"result":   map[string]any{"type": "string", "enum": []string{"pass", "fail", "open", "bonus", "hidden", "unknown"}},
			"expected": oBool}, "achieved", "max", "result")),
		"excluded": oStrList, "estimated": oBool, "incomplete": oBool, "note": oStr, "error": oStr,
	}, "courseId", "course", "ruleSource", "state", "combined", "sheets")),
	"errors": oStrList, "incomplete": oBool, "stored": oStored,
}, "term", "courses", "stored")

var whatsNewSchema = oObj(map[string]any{
	"since": oTime, "term": oTermView,
	"counts": map[string]any{"type": "object", "additionalProperties": oInt},
	"activities": oArr(oObj(map[string]any{
		"courseId": oInt, "course": oStr, "cmid": oInt, "name": oStr, "type": oStr, "changes": oStrList, "at": oTime,
		"discussions": oArr(oObj(map[string]any{"subject": oStr, "author": oStr, "replies": oInt, "modified": oTime}, "subject", "replies")),
	}, "courseId", "course", "cmid", "name", "type", "changes")),
	"errors": oStrList, "incomplete": oBool, "stored": oStored,
}, "since", "term", "counts", "activities", "stored")

var gradingQSchema = oObj(map[string]any{
	"term": oTermView, "teaching": oBool,
	"counts": oObj(map[string]any{"courses": oInt, "assignments": oInt, "needsGrading": oInt}, "courses", "assignments", "needsGrading"),
	"courses": oArr(oObj(map[string]any{
		"courseId": oInt, "course": oStr, "needsGrading": oInt,
		"assignments": oArr(oObj(map[string]any{"id": oInt, "cmid": oInt, "name": oStr, "due": oTime, "gradingDue": oTime,
			"participants": oInt, "submitted": oInt, "drafts": oInt, "notSubmitted": oInt, "needsGrading": oInt, "error": oStr},
			"id", "cmid", "name", "participants", "submitted", "drafts", "notSubmitted", "needsGrading")),
	}, "courseId", "course", "needsGrading", "assignments")),
	"truncated": oBool, "omitted": oInt, "note": oStr, "stored": oStored,
}, "term", "teaching", "counts", "courses", "stored")

var submissionsSchema = oObj(map[string]any{
	"courseId": oInt, "assignmentId": oInt, "assignment": oStr, "due": oTime,
	"only": map[string]any{"type": "string", "enum": submissionFilters},
	"counts": oObj(map[string]any{"participants": oInt, "submitted": oInt, "drafts": oInt, "notSubmitted": oInt, "needsGrading": oInt,
		"extensions": oInt}, "participants", "submitted", "drafts", "notSubmitted", "needsGrading", "extensions"),
	"people": oArr(oObj(map[string]any{"name": oStr,
		"status":       map[string]any{"type": "string", "enum": []string{"not_submitted", "draft", "submitted", "reopened"}},
		"needsGrading": oBool, "extension": oBool, "group": oStr}, "name", "status")),
	"truncated": oBool, "stored": oStored,
}, "courseId", "assignmentId", "assignment", "only", "counts", "people", "stored")
