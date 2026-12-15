#!/bin/sh
# Builds openresume-parser.mjs: OpenResume's parser at a pinned commit, bundled
# with esbuild for Node. Run inside the analyzer image build (see its Dockerfile).
#   OPENRESUME_COMMIT  the commit to build (update after reviewing upstream)
set -eu
COMMIT=${OPENRESUME_COMMIT:-4f8255a2c763479837f69f1dccf2a3338730cd79}
OUT=${1:-/out}
HERE=$(cd "$(dirname "$0")" && pwd)
WORK=$(mktemp -d)

git clone -q https://github.com/xitanggg/open-resume.git "$WORK/open-resume"
git -C "$WORK/open-resume" -c advice.detachedHead=false checkout -q "$COMMIT"
cd "$WORK"
npm init -y >/dev/null
# The exact versions of OpenResume's lock file (pdf.js, and Redux Toolkit,
# imported by its skills extractor), and the bundler.
npm install --no-audit --no-fund --save-exact pdfjs-dist@3.7.107 @reduxjs/toolkit@1.9.5 esbuild@0.25.12 >/dev/null
cp "$HERE/adapter.mjs" "$HERE/pdf-worker-node.mjs" "$HERE/canvas-stub.cjs" .
npx esbuild adapter.mjs --bundle --platform=node --format=esm --target=node20 \
  --tsconfig=open-resume/tsconfig.json \
  --alias:pdfjs-dist/build/pdf.worker.entry=./pdf-worker-node.mjs \
  --alias:pdfjs-dist=pdfjs-dist/legacy/build/pdf.js \
  --alias:canvas=./canvas-stub.cjs \
  --banner:js="import { createRequire } from 'module'; const require = createRequire(import.meta.url);" \
  --log-level=warning --outfile="$OUT/openresume-parser.mjs"
mkdir -p "$OUT/source"
cp "$HERE/adapter.mjs" "$HERE/pdf-worker-node.mjs" "$HERE/canvas-stub.cjs" "$HERE/build.sh" "$HERE/README.md" "$HERE/LICENSE" "$OUT/source/"
echo "$COMMIT" > "$OUT/source/OPENRESUME_COMMIT"
