// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"fmt"
	"strings"

	"github.com/isg0/moodlemcp/tools"
)

// The pattern prompts are recipes, not fixed summaries: the model reads a
// course's sheets or exams, groups the tasks by the method they ask for
// (the task type), and teaches each method. They record the types in the
// local course graph (moodle_graph_write: a file in the data folder, not
// Moodle), so the counts carry across sessions and the Obsidian export
// shows them.

// Terms of exercise_patterns: the current term, or every term (earlier
// semesters of the same course); any other value is a semester's name.
const (
	termCurrent = "current"
	termAll     = "all"
)

// errArgExamDate is exam_patterns's error for a bad date.
const errArgExamDate = "examDate must be a date (YYYY-MM-DD)"

// examPatternWords are exam_patterns's one search: old and mock exams,
// exam questions and the rules with numbers (at most 12 words, the
// search's limit).
const examPatternWords = `Altklausur, Probeklausur, Klausur, exam, "past exam", "mock exam", Prüfung, Hilfsmittel, Bearbeitungszeit, ` +
	`Punkte, Selbsttest, Klausurvorbereitung`

// ruleNoSolution keeps graded work the student's own.
const ruleNoSolution = "Graded work: for an open graded sheet (an assignment not yet due or not yet graded), a graded quiz or a " +
	"take-home exam, teach the method with its card and a different example from the lecture material; never a finished " +
	"solution of its tasks and no text to hand in, even when asked."

// sidecar is the step that reads a sheet's or exam's text, and what to
// do where the text cannot be trusted: a figure or a formula is looked at
// once and its description saved in the graph, then reused.
func sidecar() string {
	return fmt.Sprintf("Read each one's tasks: where the user downloaded it with %s, the Markdown sidecar \"<file>.md\" next to "+
		"the file comes first (the client reads it in the data folder, whose absolute path the download answer gives as "+
		"dataFolder); otherwise %s with mode outline, then the tasks' "+
		"sections or pages. In the sidecar, \"<!-- page N -->\" lines give the page to cite. Quote task text exactly. A "+
		"\"⟨bar?⟩\" in the text is a drawn bar that could not be placed, and extraction can still miss bars, fraction lines "+
		"and math symbols. For a page marked as mostly a figure, or a \"⟨bar?⟩\" spot, first check the saved figures: the "+
		"sidecar quotes them after the page's marker (\"Figure (...), described by the assistant\") and %s answers carry "+
		"them as figures. Where none is saved, or it is stale, look at the page once with %s as \"original\" and pages, "+
		"describe it (what it shows, the formula in LaTeX, a table, a graph as an edge list) and save it with %s op "+
		"\"figure\" (from: the file's node id from %s ask \"search\"; page; kind; text), so it is not looked at again. "+
		"Quote a formula only after checking it against the page or a saved figure that is not stale, and mark the line "+
		"where the text may differ from the page.", tools.ToolDownload, toolReadFile,
		toolReadFile, toolReadFile, tools.ToolGraphWrite, tools.ToolGraphQuery)
}

// recordTypes is the step that writes the task types into the graph;
// unit is what one task is (whole tasks on sheets, subtasks in exams:
// the level points are given at), doc the document field.
func recordTypes(unit, doc string) string {
	return fmt.Sprintf("Record the types in the course graph (a file in the user's data folder, not Moodle): %s with each "+
		"courseId first, then %s ask \"search\" or \"node\" for the node ids of the sheets, and ask \"task_types\" first "+
		"for the types already recorded, to reuse their names (one language, the same name for the same method); then one "+
		"call of %s with op \"task\" per %s, each with from: the sheet's file, activity or heading id; label like \"Blatt 3, "+
		"Aufgabe 2\"; %s; points from the document's text with pointsSource \"document\", else from the assignment named "+
		"like the task (%s, maxGrade) with pointsSource \"assignment\", else no points and no pointsSource (unknown); "+
		"graded: false for a task that earns no grade, such as an in-class or optional one; type: its method; topics: the "+
		"type's topics. This creates the types and links. A task written again with another type moves to it; op \"remove\" takes back "+
		"a wrong task, type or topic. Say what was recorded.",
		tools.ToolGraphSync, tools.ToolGraphQuery, tools.ToolGraphWrite, unit, doc, tools.ToolAssignments)
}

func exercisePatterns(a map[string]string) string {
	scope := "this term only: the course found"
	switch t := strings.ToLower(a["term"]); {
	case t == termAll:
		scope = fmt.Sprintf("this course and the same course of earlier semesters: %s with term \"all\" (same name or "+
			"short name, other terms); keep every courseId", tools.ToolMyCourses)
	case t != "" && t != termCurrent:
		scope = fmt.Sprintf("the semester %q: %s with that semester; keep the courseId", a["term"], tools.ToolMyCourses)
	}
	return fmt.Sprintf("Find the task patterns of the exercise sheets of the course %q and teach each method.\n", a["course"]) + steps(
		findCourse(a["course"])+" Courses: "+scope+".",
		fmt.Sprintf("Collect the exercise sheets and published solutions: %s with each courseId (files, pages) and %s "+
			"(each sheet's due date, submission and grading status).", tools.ToolResources, tools.ToolAssignments),
		sidecar(),
		fmt.Sprintf("Split each sheet into tasks (number, subtasks, points) and group the tasks by type: the method, not "+
			"the wording (\"Induktionsbeweis\", \"Grenzwert mit Quotientenkriterium\", \"SQL-Anfrage in relationale Algebra "+
			"übersetzen\"). Link each type to the lecture topics and the slides or script pages that teach it (%s with the "+
			"method's words and includeFiles; %s with section or pages). Count the frequency (tasks, sheets, semester) and "+
			"points per type.", toolSearch, toolReadFile),
		recordTypes("task (whole tasks on sheets, which give points per task)", `doc: "sheet", or "practice" for in-class material`)+
			fmt.Sprintf(" Then %s ask \"task_types\" with the courseIds gives the counts.", tools.ToolGraphQuery),
		"One method card per type: when it appears (sheets, semester, points), the steps, typical traps (from published "+
			"solutions and tutors' or teachers' notes and forum answers), and one worked example taken from the lecture "+
			"material (a slide or script example, with its place), never from an open graded sheet.",
		"A practice plan: frequent and point-heavy types first; mark each type drill (routine: repeat until fast, with "+
			"older tasks of the type to practice) or understanding (proofs, modeling: explain why each step works); each "+
			"practice task with its source.",
	) + "\n" + ruleNoSolution
}

func examPatterns(a map[string]string) string {
	plan := "a study plan up to the exam date (from the rules found; if none was found, ask the user for it)"
	if a["examDate"] != "" {
		plan = "a study plan from today up to the exam on " + a["examDate"]
	}
	return fmt.Sprintf("Find the task patterns of the exam of the course %q and prepare for them.\n", a["course"]) + steps(
		findCourse(a["course"])+fmt.Sprintf(" Old exams often sit in earlier semesters' courses: %s with term \"all\" "+
			"for the same course (same name or short name); keep every courseId.", tools.ToolMyCourses),
		fmt.Sprintf("One search per courseId for old exams, exam questions and rules: %s with the words %s, sort relevance "+
			"and includeFiles.", toolSearch, examPatternWords),
		sidecar(),
		fmt.Sprintf("Exam rules: form, duration, allowed aids, points and their split; from the course pages (%s with "+
			"detail full), the announcements (%s with forum \"announcements\") and teachers' or tutors' forum posts (%s). "+
			"The exam_rules prompt does this step in depth. A newer source overrides an older one: show both with their dates.",
			tools.ToolCourseContents, tools.ToolForums, tools.ToolForumPosts),
		fmt.Sprintf("Exam-prep quizzes: %s (Probeklausur, Selbsttest, mock exam); their questions count as exam tasks.", tools.ToolQuizzes),
		"Group the exam tasks by type (the method, not the wording) and weight each type by exam frequency and points. "+
			recordTypes("task (subtasks where the exam gives points per subtask)", `doc: "exam" for an old exam, "mock" for a mock exam`)+
			fmt.Sprintf(" Compare with the exercise sheets: %s ask \"task_types\" with the courseIds gives sheet and exam "+
				"figures apart per type and course (tasks, documents, points, and the share of each document's points, from "+
				"recorded points only) and each course's gaps; combined averages the shares of the courses with both sheets "+
				"and exams with points. When old exams and sheets are in different courses, compare each course's own "+
				"shares (shares compare documents of different scales). Sheet types come from the exercise_patterns prompt, "+
				"or record them now the same way.",
				tools.ToolGraphQuery),
		"Name the gaps: the answer's gaps (types exams weigh at least twice as much as the sheets: asked in exams, barely "+
			"practiced), and sheet types the exams never asked.",
		"Build a mock exam with time and points in the course's exam form (duration, task count, points): one task per "+
			"frequent type, new numbers and wording, the method hint per task; solutions only when the user asks.",
		"Answer: the exam rules with sources, the types weighted (exam frequency, points, sheet practice), the gaps, the "+
			"mock exam, and "+plan+", gaps and point-heavy types first.",
	) + "\n" + ruleNoSolution
}
