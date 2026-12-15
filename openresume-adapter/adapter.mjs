// SPDX-License-Identifier: AGPL-3.0-only
//
// OpenResume's resume parser, run as a command-line program:
//   node openresume-parser.mjs /path/to/cv.pdf   ->   JSON on stdout
//
// The parser (https://github.com/xitanggg/open-resume, AGPL-3.0) is used
// unmodified: this file only calls its parseResumeFromPdf() and prints the
// result. The bundle built from it is AGPL-3.0, like this adapter; ATScan
// runs it as a separate program and only reads its output.
import { readFile } from "node:fs/promises";
import { parseResumeFromPdf } from "lib/parse-resume-from-pdf";

const path = process.argv[2];
if (!path) {
  process.stderr.write("usage: openresume-parser <file.pdf>\n");
  process.exit(2);
}
try {
  const resume = await parseResumeFromPdf(new Uint8Array(await readFile(path)));
  process.stdout.write(JSON.stringify(resume));
} catch (error) {
  process.stderr.write(String(error?.message ?? error).slice(0, 300) + "\n");
  process.exit(1);
}
