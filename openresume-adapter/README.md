# OpenResume parser adapter (AGPL-3.0)

[OpenResume](https://github.com/xitanggg/open-resume)'s rule-based resume parser, run as a separate command-line
program inside AuditMyCV's sandbox: `node openresume-parser.mjs cv.pdf` prints the parsed resume as JSON.

- The build pins the OpenResume source archive by commit and checksum. Its parser runs unmodified.
  The adapter passes the local PDF bytes to PDF.js, enables original font names for the parser and
  loads the bundled worker in-process under Node 24. The build verifies an upstream sample resume.
- This directory and the bundle built from it are licensed under the **AGPL-3.0** (see `LICENSE`), like
  OpenResume. AuditMyCV itself only starts this program and reads its output (arm's length), so AuditMyCV's own code is
  not part of the combined work. Publish this directory (it is self-contained) to meet the AGPL's source offer.
- The analyzer image also copies these sources next to the bundle (`/opt/openresume/source`).

## Following upstream

OpenResume's last commit is from October 2024. To check for changes:

```bash
git ls-remote https://github.com/xitanggg/open-resume HEAD
```

If it differs from `COMMIT` in `build.sh`, review the diff of `src/app/lib/parse-resume-from-pdf`,
update the commit and archive SHA-256, rebuild the analyzer image and run `make test-sandbox`.

Upstream notes that the parser targets single-column resumes in English: on French CVs, section titles are often
missed. AuditMyCV shows it as "a simple English-language ATS parser", next to its own French/English parser.
