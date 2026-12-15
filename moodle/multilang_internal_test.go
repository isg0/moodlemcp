// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"strings"
	"testing"
)

// The multi-language markup of a text is read per language and the
// user's language is kept; without it the fallback of the markup, else
// the first language.
func TestPickLanguage(t *testing.T) {
	t.Parallel()
	span := `<span lang="de" class="multilang">Tutor/in</span><span lang="en" class="multilang">Tutor</span>`
	for _, c := range []struct{ in, lang, want string }{
		{span, "en", "Tutor"},
		{span, "de", "Tutor/in"},
		{span, "de_du", "Tutor/in"},
		{span, "fr", "Tutor/in"},
		{span, "", "Tutor/in"},
		{`Role: ` + span + `!`, "en", "Role: Tutor!"},
		{`{mlang de}Übung{mlang}{mlang other}Exercise{mlang}`, "fr", "Exercise"},
		{`{mlang de}Übung{mlang}{mlang en}Exercise{mlang}`, "en_us", "Exercise"},
		{`<lang lang="en">Sheet</lang><lang lang="de">Blatt</lang>`, "de", "Blatt"},
		// HTML inside a language stays; a span without the class is no markup.
		{`<p><span lang="de" class="multilang"><b>Raum</b></span><span lang="en" class="multilang"><b>Room</b></span></p>`, "en", `<p><b>Room</b></p>`},
		{`<span lang="en">plain</span>`, "de", `<span lang="en">plain</span>`},
		{`no markup`, "en", `no markup`},
	} {
		if got := pickLanguage(c.in, c.lang); got != c.want {
			t.Errorf("%q in %q: %q, want %q", c.in, c.lang, got, c.want)
		}
	}
}

// An answer's strings lose the markup wherever they are; one without
// markup stays byte for byte.
func TestLangRaw(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`[{"id":12345678901234,"fullname":"<span lang=\"de\" class=\"multilang\">Algorithmen<\/span><span lang=\"en\" class=\"multilang\">Algorithms<\/span>","x":[1.50,"{mlang en}A{mlang}{mlang de}B{mlang}"]}]`)
	var v []map[string]any
	if err := json.Unmarshal(langRaw(raw, "en"), &v); err != nil {
		t.Fatal(err)
	}
	if v[0]["fullname"] != "Algorithms" || v[0]["x"].([]any)[1] != "A" || v[0]["id"] != float64(12345678901234) {
		t.Errorf("%v", v)
	}
	if got := string(langRaw(raw, "en")); !json.Valid([]byte(got)) || !strings.Contains(got, `12345678901234`) || !strings.Contains(got, `1.50`) {
		t.Errorf("numbers changed: %s", got)
	}
	plain := json.RawMessage(`{"a":"b",  "c":1.0}`)
	if got := langRaw(plain, "en"); string(got) != string(plain) {
		t.Errorf("plain answer changed: %s", got)
	}
}

// Mixed markup is read in the order it stands, a block inside another
// one is left out, and an answer that does not decode stays as it is.
func TestPickLanguageMixed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, lang, want string }{
		{`{mlang en}A{mlang}<span lang="de" class="multilang">B</span>`, "en", "A"},
		{`{mlang en}A{mlang}<span lang="de" class="multilang">B</span>`, "de", "B"},
		{`<span lang="en" class="multilang">x {mlang de}y{mlang}</span>`, "en", "x {mlang de}y{mlang}"},
	} {
		if got := pickLanguage(c.in, c.lang); got != c.want {
			t.Errorf("%q in %q: %q, want %q", c.in, c.lang, got, c.want)
		}
	}
	bad := json.RawMessage(`{"a":"{mlang en}A{mlang}"`)
	if got := langRaw(bad, "en"); string(got) != string(bad) {
		t.Errorf("broken answer changed: %s", got)
	}
}
