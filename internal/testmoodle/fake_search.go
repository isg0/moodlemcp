// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

// Search data. moodle_search reads functions the fake
// already answers (contents, *_by_courses, assignments, forums,
// discussions); SeedSearch adds course material that mentions the exam
// in the places a teacher puts it: a section summary, a label, a page,
// an announcement and a file name, with the file times Moodle 4.5 and
// 5.3 declare (contents[].timecreated and timemodified,
// contentsinfo.lastmodified). Opt-in, so the other tests keep their data.

// Ids of the search seed.
const (
	SearchSectionID = 4
	SearchLabelCMID = 521
	SearchPageCMID  = 522
	SearchFileCMID  = 523
	// SearchDiscussion is the announcement about the exam.
	SearchDiscussion = 113
	// SearchFileName is the script's file name.
	SearchFileName = "Skript_Klausurvorbereitung.pdf"
)

// SeedSearch adds the search seed to CourseAlgo.
func (f *Fake) SeedSearch() {
	f.Lock(func() {
		fileURL := "https://moodle.invalid/webservice/pluginfile.php/9/mod_resource/content/2/" + SearchFileName + "?forcedownload=1"
		f.Contents[CourseAlgo] = append(f.Contents[CourseAlgo], map[string]any{
			"id": SearchSectionID, "name": "Woche 3: Prüfungsvorbereitung", "section": 2, "visible": 1, "uservisible": true,
			"summary": "<p>Die <b>Klausur</b> findet am 3. Februar statt. Zulassung: 50 % der Übungspunkte.</p>", "summaryformat": 1,
			"modules": []map[string]any{
				{"id": SearchLabelCMID, "name": "Anmeldung zur Prüfung bis 15. Januar", "instance": 81, "modname": "label",
					"description": "<p>Anmeldung zur <i>Prüfung</i> bis 15. Januar im Prüfungsamt.</p>", "contextid": 81},
				{"id": SearchPageCMID, "name": "Hinweise", "instance": 82, "modname": "page", "url": "https://moodle.invalid/mod/page/view.php?id=522",
					"contextid": 82},
				{"id": SearchFileCMID, "name": "Skript", "instance": 83, "modname": "resource", "url": "https://moodle.invalid/mod/resource/view.php?id=523",
					"contextid": 83, "contents": []map[string]any{{"type": "file", "filename": SearchFileName, "filepath": "/", "filesize": 2048,
						"fileurl": fileURL, "mimetype": "application/pdf", "timecreated": LastWeek - day, "timemodified": Now - day, "sortorder": 1,
						"userid": 7, "author": "Dr. Tutor", "license": "allrightsreserved"}},
					"contentsinfo": map[string]any{"filescount": 1, "filessize": 2048, "lastmodified": Now - day, "mimetypes": []string{"application/pdf"},
						"repositorytype": ""}},
			}})
		f.ByCourses["mod_page_get_pages_by_courses"] = append(f.ByCourses["mod_page_get_pages_by_courses"], map[string]any{
			"id": 82, "coursemodule": SearchPageCMID, "course": CourseAlgo, "name": "Hinweise", "intro": "",
			"content": "<p>Erlaubte Hilfsmittel in der Klausur: ein handbeschriebenes Blatt.</p>", "revision": 1, "timemodified": Now - 2*day})
		// Sheet 1's last change (mod_assign_get_assignments timemodified,
		// PARAM_INT on both lines).
		for _, a := range f.Assignments[CourseAlgo] {
			if a["cmid"] == 504 {
				a["timemodified"] = LastWeek + day
			}
		}
		f.Discussions[31] = append(f.Discussions[31], map[string]any{"id": 1113, "discussion": SearchDiscussion, "name": "Klausurtermin",
			"subject": "Klausurtermin", "message": "<p>Die Klausur ist am 3. Februar um 10 Uhr.</p>", "userfullname": "Dr. Tutor",
			"created": Now - 3*day, "timemodified": Now - 3*day, "numreplies": 0})
	})
}
