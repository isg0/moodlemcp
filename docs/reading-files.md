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
  activities, or when it is a section file (a section summary's file) of
  one of the course's own sections and the course's contents link it. A
  link into another course's context is refused like a file that is not
  linked at all.
- The file is fetched from `webservice/pluginfile.php`. The token travels
  in the POST body, never in the address. Moodle 4.5 and 5.3 read the token
  with `required_param`, which takes POST before GET. A token or key in the
  link itself is dropped. The service must allow file downloads, as
  `moodle_mobile_app` does.
- The limit is 10 MB per file. Moodle's errors are answered with fixed
  texts and never quote Moodle's message: file not found or hidden,
  downloads off, refused.
- Moodle sends a file with a `Content-Disposition` header and its errors
  without one, so a course's own JSON file that looks like an error answer
  is still read as a file.
- The text of a file read lately is kept in memory for a short while
  (see [The text cache](#the-text-cache)), so reading a long file in
  several calls fetches it once.
- The reads of one server share a memory budget (64 MB by default): a
  read reserves 10 MB, the largest file it may fetch, before it
  downloads, and keeps it until its answer is made. A read that finds the
  budget taken waits within its time limit, then answers "other file
  reads use this server's budget for files at the moment; try again in a
  minute" without downloading. A host that embeds the tools sets the
  budget with `tools.Options.FileReadBytes`. `moodle_search` with
  `includeFiles` takes from the same budget, besides its own (8 files,
  40 MB per call), but does not wait: when the budget is taken it skips
  the files and names the reason in `errors`.
- Scaling a picture down (`as: "image"`) may take up to 200 MB decoded,
  more than the whole budget, so one server scales one picture at a
  time. A second one waits within its time limit, then answers the same
  "other file reads use this server's budget" text.

## The general rule: small whole, large in parts

- A file of up to about 2,000 tokens of text comes whole.
- A larger file first answers an **outline**: its sections with their
  range (pages, slides, sheets or lines), a token estimate (`cost`), a
  preview with `detail: "full"`, and pages flagged as image-heavy or with
  little text. Then read one `section`, a range of `pages` ("3-10", "3-";
  in a text or code file the range counts lines), or `find` words
  (`mode: "find"` with `query`). Find ignores case and accents, so "prufung" finds
  "Prüfung"; an umlaut matches written out too ("Ueberlast" finds
  "Überlast", "Strasse" finds "Straße"), as in `moodle_search`. It looks
  for the phrase first (also across a line break), then for lines with
  all of its words, then for all of them within three lines, and returns
  the section and a snippet for each hit. When words are found nowhere
  together, a note suggests trying one word.
- An outline of one entry per page or slide gives consecutive pages with
  the same title one entry over their range, and clips titles to 60
  characters. An outline of more than 120 entries keeps its upper levels
  (`outlineCut`); when its first level alone has more, it lists the first
  120 and ends with `continue` (`"outline 121"`); pass it back for the
  next ones. `mode: "outline"` also takes `pages`, for the
  entries of that range only.
- One answer carries at most about 16,000 characters (about 4,000
  tokens). A longer part ends with `continue`; pass that value back to get
  the rest.
- The outline of a document of more than about 8,000 tokens carries a
  `readingHint`: let a small, fast model skim or summarize, and read the
  original parts yourself where exactness matters (exercise text, method,
  notation, numbers, formulas, exam rules). Reads of a section, pages or
  finds do not repeat it.
- **Noise is removed and named once in `removed`:** page or slide headers
  and footers that repeat on most pages (for example the lecturer, the
  university, "page n", the date), bare page numbers, the date, footer and
  number placeholders of slides, and license headers in code. In a PDF a
  header or footer is found in the top or bottom tenth of the page,
  wherever the content stream puts it, and a footer with and without its
  page number counts as one; it is named without the number. Text a page
  repeats from the page before (Beamer overlays, animation steps) is shown
  once, on the last of those pages, whose marker names the range
  (`[pages 5-9]`); reading one of the earlier pages reads that one. A word
  hyphenated at the end of a line is joined again. Numbers, units and code
  are kept as they are.
- **Formulas** keep their structure where the file has it: Office math in
  docx and pptx becomes linear LaTeX-like text (`\frac{1}{16}`,
  `∑_{i=1}^{16}`, `x_i`, `K^{N×N}`, `\sqrt{2}`). In a PDF, smaller text set
  a little higher or lower on the line becomes `^{…}` or `_{…}` (never
  after a symbol such as a lightning bolt on a diagram), scripts nest
  (`2^{n^{2}}`), limits set above or below a big operator attach to it
  (`∑_{i=1}^{n}`, `⋃_{n} A_{n}`), and drawn bars become fractions,
  overlines and roots (`√(3)i`). Matrices and binomials come out line by
  line, and `⟨bar?⟩` marks a drawn bar that could be read neither as a
  fraction bar nor as an overline, so check formulas in a PDF against the
  page itself.
- **Figures** are not text: a diagram, plot or a formula drawn as an
  image reads as little or nothing. A client that looked at a page
  (`as: "original"` with `pages`) can save its description with
  `moodle_graph_write` op `figure`; then answers covering that page carry
  it as `figures` (`source: "assistant"`, `stale: true` once the file
  changed), and the Markdown sidecar quotes it after the page's marker.
  moodlemcp itself calls no model and never renders the text.
- `partial: true` with `notes` says what could not be read: fonts that
  can't be decoded, an unsupported compression, a damaged part, the limits.

## Per file type

| Type | How it is read |
| --- | --- |
| PDF | Text per page in the order of the content stream, so columns stay whole. `[page n]` markers. The outline comes from the bookmarks; slide decks with few bookmarks also get one entry per page. Without bookmarks, a slide deck (pages wider than high) gets one entry per slide, titled by its largest text; other PDFs get their exercises or numbered headings, with an entry per page under headings that are sparse, else the first line of each page. Numbered lines count as headings only when they make a plausible outline: quantities ("50 ms", "16 Bit", "1 RTT"), table of contents lines ("4 Modules 47"), pages with many numbered lines and list items ("1.", "2.", "1." again) are left out. Numbered chapters and sections set in a larger or bold font, or named in the table of contents, make the outline on their own when their numbers rise, so steps, table rows, dates and equations beside them stay text; appendices ("Appendix A", "Anhang B", "A.1", "A.1.2", and after the chapters headings numbered by letters alone that run A, B, ...) get entries at their levels, and "Appendix A" set over its title is titled "A Glossary". A table of contents also places the chapters it lists on their printed pages, also when a chapter number lost its gap to the title ("10Configuring Simulations 221"). A page without a heading-like first line is named by its pages ("pp. 2–4"), a contents page "Contents". A cut outline keeps the parts of an entry of more than about 4,500 tokens. Pages that are image-heavy (images or vector drawings such as diagrams, with little text), have little text or have no text (scans) are listed. ToUnicode maps, standard encodings, Differences and TeX fonts (OT1, T1) are decoded, as are ligatures and umlauts; a font without a ToUnicode map or its own encoding reads its codes through the encoding and glyph names of its embedded font program (Type 1, CFF, TrueType), so LaTeX math keeps its symbols (≤, ∈, ℝ, Greek letters); a fraction or overline drawn as a short line reads "n/m" or "‾A", nested ones innermost first ("‾(‾M)", "(a/b)/c", "‾(a/b)"), a root's bar "√(x + 1)"; scripts nest ("2^{n^{2}}", "x_{i}^{2}", primes "f'"), and a big operator takes the small text centered over and under it as its limits ("∑_{i=1}^{n}", "lim_{n→∞}", rows "∑_{i<m \\ 0<j<n}"), an integral those beside it ("∫_{a}^{b}") (table rules, box edges, underlines and strikes do not count), and a bar over text that is neither leaves `⟨bar?⟩` there (the Markdown sidecar names the page): check that formula on the page; in a TeX math font a glyph name the published TeX tables read wins over the ToUnicode map, which pdfTeX writes from one list for every font ("⪸", "ϰ", "▵" for \succapprox, \varkappa, \vartriangle, not "≿", "κ", "△"), and any other glyph name wins where the map writes a code as its own ASCII character ("ℕ", not "N"); outside TeX's math fonts the ToUnicode map wins; Wingdings, Symbol and ZapfDingbats show their arrows, bullets and Greek letters, and a ligature glyph ("ti", "tt") that the file names as a single letter is read by its glyph name in the embedded font program ("t_i", "uniFB01"), else from its width, compared with the font's own letters or the published letter widths of Calibri and Arial, never as a ligature narrower than the glyph (a lower-case letter only when the font also has that letter at its own, different width; a glyph the program names as that letter stays it). PDFs encrypted with an empty user password are read; a PDF that needs a password is not. The answer estimates the cost of the original PDF (about 2,500 to 4,600 tokens per page as text and images). |
| Slides (pptx, odp) | Per slide: the title, the text, the **speaker notes** (`Notes:`, often the explanation of the slide) and the alt texts of images. Tables are compact Markdown tables (`\| a \| b \|`, the first row followed by `\| --- \| --- \|`). Slides keep the order of the presentation. Date, footer and slide number placeholders are left out. |
| Documents (docx, odt) | Heading styles make the outline (localized style names too, such as "Überschrift 1"). Paragraphs as lines, tables as compact Markdown rows, image alt texts, and footnotes at the end. |
| RTF | The text of the document; font, color, style and list tables, document information, pictures, headers and footers and field instructions are left out (a field's result stays). Numbered headings and exercises make the outline, as in plain text. |
| Spreadsheets (xlsx, ods) | Each sheet is a unit. Its heading gives its size and range ("Punkte (120 rows × 6 columns, A1:F121)"), and each row is a line `R12: a \| b \| c`. The outline adds a sample of the first rows of each sheet. Read cells with `cells` ("B2:D40", "2!A:C", "5:9"; without `2!` the first sheet). The default never returns a whole large sheet. The cells hold their computed values; with `as: "source"`, `cells` gives the formulas instead. A cut range ends with a `continue` value that names its sheet (`cells 2!A7:A50`, or `formulas 2!A7:A50` for formulas), so reading on stays on that sheet. A row has at most 16,384 columns (column XFD, as in Excel); a cell past a gap of more than 1,000 empty columns keeps its column. |
| CSV, TSV | Lines, like a text file. |
| Text, Markdown, HTML | Markdown `#` and underlined headings (outside code blocks), HTML `h1`-`h6`, and numbered headings in plain text ("2.3 Graphs") make the outline. HTML loses its tags, scripts and styles. A text without headings is cut into blocks of 200 lines. |
| Exercise sheets (any text type) | "Aufgabe 3", "Exercise 2", "Task", "Problem" and similar headings, with their subtasks "a)", "(b)", "Teil c)", become their own outline entries. One exercise can then be read whole, subtasks included. |
| Code | Go, Python, Java, Kotlin, Scala, C#, C/C++, JavaScript/TypeScript, Rust, Haskell, R, MATLAB, shell, SQL, Ruby and PHP declarations (types, classes, functions) make the outline, with their line ranges. Line numbers stay those of the file. `markers` lists TODO, FIXME, "your code here" and exercise lines, which is useful for templates. A license header becomes one line. `testFile` marks test files. |
| LaTeX (.tex), BibTeX (.bib) | Kept as source, since models read LaTeX math best. `\part` to `\paragraph` and frame titles make the outline. In BibTeX, each entry is an outline entry. |
| Jupyter notebooks (.ipynb) | Markdown cells (with their headings) and code cells, fenced with the language. Outputs are dropped, except short text and errors. Output images are only named. |
| JSON, YAML | Top-level keys make the outline. Packed JSON is indented first. |
| SVG | Only the words: title, description, text and labels. The drawing data is left out. `as: "source"` gives the markup without the drawing data. |
| Archives (zip, tar, tar.gz) | The answer lists the entries with their size and type. Give `entry` to read one entry through the same readers. A single gzip file (`notes.txt.gz`) is an archive of the one file it packs. Archives inside archives are not opened. |
| Images (png, jpeg, gif, webp, bmp) | The format, the size in pixels and an estimate of the tokens the image would cost (width × height / 750, after scaling down to at most 1,024 pixels on the long side). Only PNG, JPEG and GIF can be scaled down (`as: "image"`). |
| Audio, video, other binaries | Not read. Recordings are listed by `moodle_recordings`. |

## Limits

All readers are bounded. The limits protect against damaged files and
compression bombs:

- archive entries (4,000), uncompressed bytes in all (96 MB), one entry or
  stream (32 MB), compression ratio of an entry (200:1 above 1 MB);
- PDF objects (300,000), pages, slides or sheets (3,000), operators per
  page, nesting of forms;
- lines kept (200,000), and the text kept (32 MB, `Limits.MaxText`): one
  budget for the lines and the cells of the sheets (the cells take at
  most half of it), counting a repeated OpenDocument row or cell and an
  xlsx shared string each time it appears; copies of a repeated
  OpenDocument row or column that hold something (1,000);
- PDF filters: the output of every filter (Flate, LZW, RunLength,
  ASCII85, ASCIIHex) counts toward the stream and total limits, and a
  stream names at most 8 filters;
- a picture scaled down takes at most 200 MB decoded
  (`doctext.MaxDecodedBytes`) and 50 million pixels; a larger one is
  refused as too large before it is decoded. For a progressive JPEG the
  decoder's coefficients count too, and for a CMYK JPEG its extra planes;
- the tool's time limit, which the PDF object scan and the image
  downscaling check as they go.

Sheets past the sheet limit, and an xlsx sheet past the archive limits
above, are left out with the note that only the first part of the file
was read; the sheets after a sheet that is too large are still read.

The PDF object scan runs in linear time: each object ends at the next
`endobj`, and an object that fails to parse is skipped up to it. The
price is that a string inside an object that holds the word "endobj"
ends the object there, so such a rare file is read as damaged from that
point. HTML with many script and style elements is read in linear time
too.

The PDF, archive, RTF, OpenDocument spreadsheet and SVG readers are tested
with fuzz tests (`FuzzPDF`, `FuzzZip`, `FuzzRTFODSSVG`), each input with a
time bound; each known attack file is a regression test that must finish
within 2 seconds and 200 MB. XML is read with Go's
`encoding/xml`, which never loads external entities.

## More than text: `as`

Text stays the default. `as` asks for more, and the text part of the
answer comes first and states what the rest costs:

- `as: "original"` sends the file itself: a PNG, JPEG, GIF or WebP image
  (told by its bytes, not by the type Moodle named) as image content, a
  PDF as an embedded resource (`application/pdf`), and every other file,
  an SVG, an HTML page and a BMP image included, as an embedded resource
  of type `application/octet-stream`, never as a type a client would
  render. For a PDF
  the answer counts its pages and estimates the cost (about 2,500 to 4,600
  tokens per page as text and images), so the model can ask you first.
- `as: "original"` with `pages` sends only those pages of a PDF, as a new
  small PDF: `"pages": "7"`, `"3-5"` or a list, `"4,9,12-14"`, at most 10
  pages. Use it for slides whose content is a diagram, a formula or a
  scan, which text extraction misses; the outline and every answer on a
  PDF name such pages in `notes` (those in `littleText` and
  `imageHeavy`). The new PDF holds each page with its size, rotation,
  content and the fonts, images and drawings its content names, and
  nothing else: no links or other annotations, no form fields, no
  bookmarks, no actions or JavaScript, no embedded files, no metadata. A
  PDF that opens without a password but is encrypted comes out
  decrypted. The answer says which pages were sent and how large the PDF
  is (`sentPages`, `sentBytes` and a note), and estimates its cost. The
  original may be larger than 5 MB (up to the 10 MB read limit) as long
  as the chosen pages fit into 5 MB. The file is read with the same
  limits as for its text (objects, unpacked bytes, nesting).
- `as: "image"` sends an image scaled down to at most 1,024 pixels on the
  long side (a box filter, in memory), after the estimate of its cost. Only
  images: an SVG drawing is never turned into pixels, and other files are
  refused with a hint to use `original`.
- `as: "source"` gives an SVG's markup without its drawing data (path data,
  point lists, inline styles, scripts, styles and editor data), or, with
  `cells`, a spreadsheet's formulas (`=A1*2`) in place of their computed
  values. A sheet with formulas says so in `notes`.

One answer carries at most 5 MB of file or image; a larger file is
refused with "the file is larger than 5 MB, the most sent as a file or
image; read its text instead" (for a PDF, send some of its pages
instead). The file name goes through the same
redaction as every answer; the bytes are passed on as they are.

## When something goes wrong

The answers are fixed texts; none quotes Moodle's message or your input.

| Message | Meaning |
| --- | --- |
| `this is not the address of a file on this Moodle site; use a file link from a moodlemcp answer` | The link points elsewhere, or not to one of Moodle's file scripts |
| `this file is not part of the course's contents; …` | The file belongs to another course; take the link from `moodle_course_contents` of this course |
| `Moodle did not find this file, or it is hidden from you` / `Moodle refused to send this file to you` | Moodle's own answer (by its error code) |
| `this Moodle site does not allow file downloads through the mobile app service` | The site's service has file downloads off; only its administrators can change that |
| `the file is larger than 10 MB, the most this server reads` | Too large to read |
| `this file type cannot be read as text` / `this file is an image; there is no text to read` | Audio, video and unknown binaries; an image gives its size and estimate, or use `as` |
| `the file is damaged or not of the type its name says` / `the file is too large or too deeply compressed to read` / `the file is protected with a password; its text cannot be read` | The reader stopped at a limit or a broken file |
| `there is no section with this number; ask for the outline` / `the range is outside the document` / `the continue value is not one this document gave` | Ask for the outline again and pick from it |
| `there is no sheet with this number; ask for the outline` / `the cell range must look like B2:D40, A:C or 5:9` | `cells` names a sheet number and a range, such as `2!B2:D40` |
| `the archive has no entry of this name; ask for the outline to see its entries` / `entry works only for zip and tar archives` | `entry` takes a name from the archive's list |
| `mode find needs a query` / `pages must look like 3, 3-10 or 3-` | Fix the argument |
| `only images can be sent as an image; …` / `an SVG drawing is never sent as an image; …` / `as "source" works for SVG drawings and spreadsheets (formulas)` | `as` does not fit the file's type |
| `at most 10 pages are sent at once; choose fewer` / `the chosen pages make a PDF larger than 5 MB, …` / `pages with as "original" work only for PDFs; …` | `as: "original"` with `pages` asked for too much or for a file that is not a PDF |
| `this image format cannot be downscaled; only PNG, JPEG and GIF images can` | A BMP or WebP image with `as: "image"`; use `as: "original"` |
| `other file reads use this server's budget for files at the moment; try again in a minute` | Other reads of the same server hold the file budget, or another picture is being scaled down; try again shortly |

## The text cache

Reading a long file takes several calls, and `moodle_search` with
`includeFiles` reads the same files again. So the server keeps, in
memory only:

- the extracted text of the last files read: at most 8 files and 64 MB
  in all, each for 10 minutes, the least recently used going first. An
  entry is found by the file's link, its `timemodified` and its size from
  the course's contents, so a changed file is read again. Files whose
  contents give no size (a section summary's file) and reads with `as`
  are not kept;
- that a file belongs to its course, for 60 seconds: the check fetches
  the course's contents, most of the time a read takes.

Each key is a keyed hash of the site, the connection and the user's
token: one user's entries never answer another user, connection or site.
Nothing is written to disk; a restarted server starts empty.
