# Reading course files

`moodle_read_file` reads one file of a course as text, so an assistant can
work with lecture slides, scripts, exercise sheets and code templates
without sending whole files to the model. This page describes how each
file type is read, what is left out, and what the limits are. The reader
is the `doctext` package; it works in memory and writes nothing to disk.

## How a file is fetched

- The file must be one of the course's: give `courseId` and a file link
  from a moodlemcp answer (`fileurl` in `moodle_course_contents`, a link in
  a description). The link must point to the Moodle site itself (same
  scheme and host, below the site's path) and to one of Moodle's file
  scripts (`webservice/pluginfile.php`, `pluginfile.php`,
  `tokenpluginfile.php`). A link relative to the site works too. The file
  belongs to the course when its context is one of the course's
  activities, or when the course's contents link it.
- The file is fetched from `webservice/pluginfile.php`. The token travels
  in the POST body, never in the address. Moodle 4.5 and 5.3 read the token
  with `required_param`, which takes POST before GET. A token or key in the
  link itself is dropped. The service must allow file downloads, as
  `moodle_mobile_app` does.
- The limit is 10 MB per file. Moodle's errors are answered with fixed
  texts and never quote Moodle's message: file not found or hidden,
  downloads off, refused.
- Nothing is cached. Each call fetches the file again.

## The general rule: small whole, large in parts

- A file of up to about 2,000 tokens of text comes whole.
- A larger file first answers an **outline**: its sections with their
  range (pages, slides, sheets or lines), a token estimate (`cost`), a
  preview with `detail: "full"`, and pages flagged as image-heavy or with
  little text. Then read one `section`, a range of `pages` ("3-10", "3-"),
  or `find` words. Find ignores case and accents, so "prufung" finds
  "Prüfung", and returns the section and a snippet for each hit.
- One answer carries at most about 16,000 characters (about 4,000
  tokens). A longer part ends with `continue`; pass that value back to get
  the rest.
- An answer above about 8,000 tokens carries a `readingHint`: let a small,
  fast model skim or summarize, and read the original parts yourself where
  exactness matters (exercise text, method, notation, numbers, formulas,
  exam rules).
- **Noise is removed and named once in `removed`:** page or slide headers
  and footers that repeat on most pages (for example the lecturer, the
  university, "page n", the date), bare page numbers, the date, footer and
  number placeholders of slides, and license headers in code. A word
  hyphenated at the end of a line is joined again. Numbers, units,
  formulas and code are kept exactly as they are.
- `partial: true` with `notes` says what could not be read: fonts that
  can't be decoded, an unsupported compression, a damaged part, the limits.

## Per file type

| Type | How it is read |
| --- | --- |
| PDF | Text per page in the order of the content stream, so columns stay whole. `[page n]` markers. The outline comes from the bookmarks; slide decks with few bookmarks also get one entry per page. Without bookmarks, the outline comes from exercises and numbered headings, else the first line of each page. Pages that are image-heavy, have little text or have no text (scans) are listed. ToUnicode maps, standard encodings, Differences and TeX fonts (OT1, T1) are decoded, as are ligatures and umlauts. PDFs encrypted with an empty user password are read; a PDF that needs a password is not. The answer estimates the cost of the original PDF (about 2,500 to 4,600 tokens per page as text and images). |
| Slides (pptx, odp) | Per slide: the title, the text, the **speaker notes** (`Notes:`, often the explanation of the slide) and the alt texts of images. Slides keep the order of the presentation. Date, footer and slide number placeholders are left out. |
| Documents (docx, odt) | Heading styles make the outline (localized style names too, such as "Überschrift 1"). Paragraphs as lines, tables as compact Markdown rows, image alt texts, and footnotes at the end. |
| Spreadsheets (xlsx) | Each sheet is a unit. Its heading gives its size and range ("Punkte (120 rows × 6 columns, A1:F121)"), and each row is a line `R12: a \| b \| c`. The outline adds a sample of the first rows of each sheet. Read cells with `cells` ("B2:D40", "2!A:C", "5:9"). The default never returns a whole large sheet. The cells hold their values, not the formulas. |
| CSV, TSV | Lines, like a text file. |
| Text, Markdown, HTML | Markdown `#` and underlined headings (outside code blocks), HTML `h1`-`h6`, and numbered headings in plain text ("2.3 Graphs") make the outline. HTML loses its tags, scripts and styles. A text without headings is cut into blocks of 200 lines. |
| Exercise sheets (any text type) | "Aufgabe 3", "Exercise 2", "Task", "Problem" and similar headings, with their subtasks "a)", "(b)", "Teil c)", become their own outline entries. One exercise can then be read whole, subtasks included. |
| Code | Go, Python, Java, Kotlin, Scala, C#, C/C++, JavaScript/TypeScript, Rust, Haskell, R, MATLAB, shell, SQL, Ruby and PHP declarations (types, classes, functions) make the outline, with their line ranges. Line numbers stay those of the file. `markers` lists TODO, FIXME, "your code here" and exercise lines, which is useful for templates. A license header becomes one line. `testFile` marks test files. |
| LaTeX (.tex), BibTeX (.bib) | Kept as source, since models read LaTeX math best. `\part` to `\paragraph` and frame titles make the outline. In BibTeX, each entry is an outline entry. |
| Jupyter notebooks (.ipynb) | Markdown cells (with their headings) and code cells, fenced with the language. Outputs are dropped, except short text and errors. Output images are only named. |
| JSON, YAML | Top-level keys make the outline. Packed JSON is indented first. |
| SVG | Only the words: title, description, text and labels. The drawing data is left out. |
| Archives (zip, tar, tar.gz) | The answer lists the entries with their size and type. Give `entry` to read one entry through the same readers. Archives inside archives are not opened. |
| Images (png, jpeg, gif, webp) | The format, the size in pixels and an estimate of the tokens the image would cost (width × height / 750, after scaling down to at most 1,024 pixels on the long side). |
| Audio, video, other binaries | Not read. Recordings are listed by `moodle_recordings`. |

## Limits

All readers are bounded. The limits protect against damaged files and
compression bombs:

- archive entries (4,000), uncompressed bytes in all (96 MB), one entry or
  stream (32 MB), compression ratio of an entry (200:1 above 1 MB);
- PDF objects (300,000), pages, slides or sheets (3,000), operators per
  page, nesting of forms;
- lines kept (200,000), and the tool's time limit.

The PDF and archive readers are tested with fuzz tests (`FuzzPDF`,
`FuzzZip`). XML is read with Go's `encoding/xml`, which never loads
external entities.

## Not yet offered

- **The original file or the image itself** (`as: "original"` or
  `as: "image"`). The answer already states the estimate. Sending binary
  content needs support in the registry and the MCP server for embedded
  resources and image content. The scaling itself (`doctext.Downscale`, a
  box filter to at most 1,024 pixels) is in place.
- Formula text of spreadsheet cells, ODS spreadsheets, RTF, and the
  stripped SVG source.
- A short-lived in-memory cache of extracted text between calls. Whether
  it is needed is decided after the live test.
