// SPDX-License-Identifier: AGPL-3.0-only
// OpenResume imports a browser worker entry. Node runs this worker in-process.
import { WorkerMessageHandler } from "./node_modules/pdfjs-dist/legacy/build/pdf.worker.mjs";
globalThis.pdfjsWorker = { WorkerMessageHandler };
export default "in-process";
