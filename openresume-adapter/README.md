# OpenResume parser adapter (AGPL-3.0)

[OpenResume](https://github.com/xitanggg/open-resume)'s rule-based resume parser, run as a separate command-line
program inside AuditMyCV's sandbox: `node openresume-parser.mjs cv.pdf` prints the parsed resume as JSON.

- OpenResume's code is used **unmodified**, at a pinned commit (`build.sh`). The only code here is the entry point
  that calls `parseResumeFromPdf()`, plus two stubs swapped in at build time: pdf.js's worker run in-process under Node,
  and empty classes in place of the native `canvas` package (only needed to draw pages, never to read text).
- This directory and the bundle built from it are licensed under the **AGPL-3.0** (see `LICENSE`), like
  OpenResume. AuditMyCV itself only starts this program and reads its output (arm's length), so AuditMyCV's own code is
  not part of the combined work. Publish this directory (it is self-contained) to meet the AGPL's source offer.
- The analyzer image also copies these sources next to the bundle (`/opt/openresume/source`).

## Following upstream

OpenResume's last commit is from October 2024. To check for changes:

```bash
git ls-remote https://github.com/xitanggg/open-resume HEAD
```

If it differs from `OPENRESUME_COMMIT` in `build.sh`, review the diff of `src/app/lib/parse-resume-from-pdf`,
update the commit, rebuild the analyzer image and run `make test-sandbox`.

Upstream notes that the parser targets single-column resumes in English: on French CVs, section titles are often
missed. AuditMyCV shows it as "a simple English-language ATS parser", next to its own French/English parser.
