// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

// Names with HTML entities. Moodle formats the names it answers with
// format_string (core_external\util::format_string: course full and short
// names, section and module names, forum names, discussion names and
// subjects; 4.5 and 5.3), which writes "&" as "&amp;". SeedEntities adds
// such names to CourseAlgo. Opt-in, so the other tests keep their data.

// Ids and names of the entities seed.
const (
	EntitySectionID    = 7
	EntityModuleCMID   = 531
	EntityDiscussionID = 117
	// EntitySection, EntityModule, EntityDiscussion, EntityForum and
	// EntityCourse are the names as Moodle writes them.
	EntitySection    = "Fragen &amp; Antworten"
	EntityModule     = "Lösungen &amp; Hinweise"
	EntityDiscussion = "Tipps &amp; Tricks zur Klausur"
	EntityForum      = "News &amp; Termine"
	EntityCourse     = "Algorithms &amp; Data Structures"
)

// SeedEntities gives CourseAlgo a section, a module, a discussion of the
// announcements forum, the forum and the course itself names with
// "&amp;".
func (f *Fake) SeedEntities() {
	f.Lock(func() {
		f.Contents[CourseAlgo] = append(f.Contents[CourseAlgo], map[string]any{
			"id": EntitySectionID, "name": EntitySection, "section": 3, "visible": 1, "uservisible": true,
			"summary": "<p>Fragen zur Klausur</p>", "summaryformat": 1,
			"modules": []map[string]any{
				{"id": EntityModuleCMID, "name": EntityModule, "instance": 91, "modname": "label",
					"description": "<p>Siehe Forum.</p>", "contextid": 91},
			},
		})
		f.Discussions[31] = append(f.Discussions[31], map[string]any{
			"id": 1117, "discussion": EntityDiscussionID, "name": EntityDiscussion, "subject": EntityDiscussion,
			"message": "<p>Bringt einen Ausweis mit.</p>", "userfullname": "Dr. Tutor", "created": Now - 3600, "timemodified": Now - 3600,
			"numreplies": 0,
		})
		for _, fo := range f.Forums {
			if fo["id"] == 31 {
				fo["name"] = EntityForum
			}
		}
		for _, co := range f.Courses {
			if co["id"] == CourseAlgo {
				co["fullname"] = EntityCourse
			}
		}
	})
}
