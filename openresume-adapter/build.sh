#!/bin/sh
# Build the pinned OpenResume text parser for the same Node version as the engine.
set -eu
COMMIT=4f8255a2c763479837f69f1dccf2a3338730cd79
SOURCE_SHA256=fb3a4dbb0d1384bf3a2024235303374bef0c054aabd2f6316ce1654d2cdd9fbc
PDFJS_VERSION=6.5.438
OUT=${1:-/out}
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
HERE=$(cd "$(dirname "$0")" && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
cd "$WORK"
curl -fsSL --retry 3 -o source.tar.gz "https://codeload.github.com/xitanggg/open-resume/tar.gz/$COMMIT"
echo "$SOURCE_SHA256  source.tar.gz" | sha256sum -c -
mkdir open-resume
tar -xzf source.tar.gz --strip-components=1 -C open-resume
npm install --no-audit --no-fund --save-exact "pdfjs-dist@$PDFJS_VERSION" @reduxjs/toolkit@1.9.5 esbuild@0.25.12 >/dev/null
cp "$HERE/adapter.mjs" "$HERE/pdf-worker-node.mjs" "$HERE/pdf-node.mjs" .
mkdir -p "$OUT/source"
./node_modules/.bin/esbuild adapter.mjs --bundle --platform=node --format=esm --target=node24 \
  --tsconfig=open-resume/tsconfig.json \
  --alias:pdfjs-dist/build/pdf.worker.entry=./pdf-worker-node.mjs \
  --alias:pdfjs-dist=./pdf-node.mjs \
  --banner:js="import { createRequire } from 'module'; const require = createRequire(import.meta.url);" \
  --log-level=warning --outfile="$OUT/openresume-parser.mjs"
# An upstream sample exercises PDF.js and the OpenResume profile extractor.
node "$OUT/openresume-parser.mjs" open-resume/public/resume-example/laverne-resume.pdf > profile.json
node -e 'if (!require("./profile.json").profile.email) process.exit(1)'
cp "$HERE/adapter.mjs" "$HERE/pdf-worker-node.mjs" "$HERE/pdf-node.mjs" "$HERE/build.sh" "$HERE/README.md" "$HERE/LICENSE" "$OUT/source/"
echo "$COMMIT" > "$OUT/source/OPENRESUME_COMMIT"
echo "$PDFJS_VERSION" > "$OUT/source/PDFJS_VERSION"
