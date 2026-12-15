// SPDX-License-Identifier: AGPL-3.0-only
// OpenResume imports "pdfjs-dist/build/pdf.worker.entry" (a browser worker).
// In Node, pdf.js runs its worker in-process when globalThis.pdfjsWorker is
// set: this stub, swapped in at build time, does that. OpenResume's own files
// are not changed.
// Relative path on purpose: the build aliases "pdfjs-dist" to its legacy build.
import * as worker from "./node_modules/pdfjs-dist/legacy/build/pdf.worker.js";
globalThis.pdfjsWorker = worker;
export default "in-process";
