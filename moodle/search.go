// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import "encoding/json"

// Search reads what the other tools read: the course
// contents, the *_by_courses activities, the assignments, the forums and
// their discussions. It needs one more thing from the contents: the times
// of an activity's files, which Module leaves out. Moodle 4.5 and 5.3
// declare them alike (course/externallib.php get_course_contents_returns
// at v4.5.17 and v5.3.2): each file of contents has timecreated and
// timemodified (PARAM_INT), and contentsinfo.lastmodified is the latest
// timemodified of the module's files (computed even with excludecontents).

// FileTimes are when a file of an activity was added and last changed.
type FileTimes struct {
	Created  int64
	Modified int64
}

// ModuleTimes are the times of an activity's files: the first added
// and the last changed (0 when it has no files or Moodle sent none).
type ModuleTimes struct {
	Added    int64
	Modified int64
	// Files are the times of each file by its fileurl.
	Files map[string]FileTimes
}

// ContentTimes reads the file times of a core_course_get_contents answer
// by course module id. It is best effort: a module whose times do not
// fit is left out (its hits then carry no date); the answer itself was
// checked by DecodeSections.
func ContentTimes(r Res) map[int64]ModuleTimes {
	out := map[int64]ModuleTimes{}
	if r.Err != nil {
		return out
	}
	var secs []struct {
		Modules []json.RawMessage `json:"modules"`
	}
	if json.Unmarshal(r.Raw, &secs) != nil {
		return out
	}
	for _, s := range secs {
		for _, raw := range s.Modules {
			var m struct {
				ID       int64 `json:"id"`
				Contents []struct {
					FileURL      string `json:"fileurl"`
					TimeCreated  int64  `json:"timecreated"`
					TimeModified int64  `json:"timemodified"`
				} `json:"contents"`
				Info *struct {
					LastModified int64 `json:"lastmodified"`
				} `json:"contentsinfo"`
			}
			if json.Unmarshal(raw, &m) != nil || m.ID <= 0 {
				continue
			}
			t := ModuleTimes{Files: map[string]FileTimes{}}
			if m.Info != nil {
				t.Modified = m.Info.LastModified
			}
			for _, f := range m.Contents {
				if f.TimeCreated > 0 && (t.Added == 0 || f.TimeCreated < t.Added) {
					t.Added = f.TimeCreated
				}
				t.Modified = max(t.Modified, f.TimeModified)
				if f.FileURL != "" {
					t.Files[f.FileURL] = FileTimes{Created: f.TimeCreated, Modified: f.TimeModified}
				}
			}
			out[m.ID] = t
		}
	}
	return out
}

// Intro is an activity's own description from a *_by_courses answer or
// mod_assign_get_assignments: its course module, its intro (HTML) and,
// for a page, its content; Modified is the activity's timemodified
// (0 where the answer has none).
type Intro struct {
	CMID     int64
	Course   int64
	Intro    string
	Content  string
	Modified int64
}

// Intros reads the intros of a *_by_courses answer (pages, resources,
// folders, links, quizzes) by course module id.
func Intros(r Res) (map[int64]Intro, error) {
	acts, err := Activities(r)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]Intro, len(acts))
	for _, a := range acts {
		if a.CourseModule > 0 {
			out[a.CourseModule] = Intro{CMID: a.CourseModule, Course: a.Course, Intro: a.Intro, Content: a.Content, Modified: a.TimeModified}
		}
	}
	return out, nil
}

// AssignmentTimes reads when each assignment of a
// mod_assign_get_assignments answer last changed, by course module id:
// its timemodified, which Moodle 4.5 and 5.3 declare alike (PARAM_INT,
// required, the assign record's timemodified;
// mod/assign/externallib.php get_assignments_assignment_structure at
// v4.5.17 and v5.3.2). Best effort like ContentTimes: the answer itself
// is checked by AssignmentsByCourse, and an entry that does not fit is
// left out (its hit then carries no date).
func AssignmentTimes(r Res) map[int64]int64 {
	out := map[int64]int64{}
	if r.Err != nil {
		return out
	}
	var ans struct {
		Courses []struct {
			Assignments []struct {
				CMID         int64 `json:"cmid"`
				TimeModified int64 `json:"timemodified"`
			} `json:"assignments"`
		} `json:"courses"`
	}
	if json.Unmarshal(r.Raw, &ans) != nil {
		return out
	}
	for _, co := range ans.Courses {
		for _, a := range co.Assignments {
			if a.CMID > 0 && a.TimeModified > 0 {
				out[a.CMID] = a.TimeModified
			}
		}
	}
	return out
}
