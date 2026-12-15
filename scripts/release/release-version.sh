#!/bin/sh
# Print exactly one validated value for the workflow environment file.
set -eu
version=${1-}
case "$version" in
    ''|*[!0123456789.]*) echo "Expected a numeric major.minor.patch version" >&2; exit 1 ;;
esac
if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
    echo "Expected a numeric major.minor.patch version" >&2
    exit 1
fi
printf '%s\n' "$version"
