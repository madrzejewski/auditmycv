# Analysis engine changelog

The engine version is the version of the analysis logic (checks, parsers,
extractors, score). Bump it whenever a report could change for the same PDF:
users can then refresh their reports with it.

- **2.2.2**: isolate the temporary files of concurrent analyses and update the
  OpenResume text reader to PDF.js 6.5.438.
- **2.2.1**: hardening, same checks. pdfminer.six and pypdf run in child processes
  with their own memory (384 MiB), CPU (15 s) and time limits, and every external
  tool only gets the time left under a 40-second deadline: a small hostile PDF
  (thousands of text objects, decompression bomb) now yields a report with that
  extractor marked as failed, instead of killing the sandbox.
- **2.2.0**: report format 2. Text of every extractor (plus pdftotext's layout
  mode) for side-by-side tabs; rule-based field extraction the way a classic ATS
  does it (regular expressions: contact, links, date ranges and years of
  experience, degrees, languages and levels, driving licence, personal data);
  writing advice (results with numbers, action verbs, length, title, summary,
  LinkedIn, language levels, order, personal data, photo, clichés) at a new
  "info" level; a stable code and parameters on every finding, so the website
  translates them. The readability score and verdict ignore the advice.
  (2.1.0 was used for an internal test and is retired.)
- **2.0.0**: four extractors (adds Apache Tika 3.4.0), candidate form from two
  parsers (ATScan's own, OpenResume's), "dates read apart" finding.
- **1.0.0**: three extractors (pdftotext, pdfminer.six, pypdf) and the atscheck checks.
