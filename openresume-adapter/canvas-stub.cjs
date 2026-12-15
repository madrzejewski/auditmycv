// SPDX-License-Identifier: AGPL-3.0-only
// pdf.js 3 (legacy build) requires the native "canvas" package under Node,
// only to render pages. Text extraction never draws: these empty classes,
// swapped in at build time, keep pdf.js from failing at load time.
class DOMMatrix {}
class Path2D {}
module.exports = { DOMMatrix, Path2D };
