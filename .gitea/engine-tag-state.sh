#!/bin/sh
# Only an explicit not-found for this exact reference allows publication.
set -eu
image=${1:?expected a full image reference}
if message=$(docker buildx imagetools inspect --raw "$image" 2>&1 >/dev/null); then
    echo present
elif [ "$message" = "ERROR: $image: not found" ]; then
    echo missing
else
    echo "Could not verify the engine tag. Check registry access and retry." >&2
    exit 1
fi
