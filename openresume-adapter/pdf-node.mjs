// SPDX-License-Identifier: AGPL-3.0-only
// OpenResume uses each embedded font's original name to recognize bold text.
// PDF.js 6 exposes it when fontExtraProperties is requested.
import { getDocument as load } from "./node_modules/pdfjs-dist/legacy/build/pdf.mjs";
export { GlobalWorkerOptions } from "./node_modules/pdfjs-dist/legacy/build/pdf.mjs";

export function getDocument(data) {
  return load({ data, fontExtraProperties: true, useWasm: false, verbosity: 0 });
}
