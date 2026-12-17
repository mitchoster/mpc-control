#!/bin/sh
# Build the static armv7 binary for the MPC.
#
#   ./build.sh              -> dist/mpc-control-armv7
#   GOLANG_IMAGE=... ./build.sh
#
# Local Go is used when present. Otherwise the golang image builds it: the tree is streamed in via
# tar and the binary streamed back, so no docker bind mount of this directory is needed (this
# workspace lives inside a container while the docker daemon does not).
set -eu
cd "$(dirname "$0")"
IMAGE=${GOLANG_IMAGE:-golang:1.23-alpine}
OUT=dist/mpc-control-armv7
mkdir -p dist

if command -v go >/dev/null 2>&1; then
    echo "go: $(go version)"
    CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o "$OUT" .
elif command -v docker >/dev/null 2>&1; then
    echo "go: not installed here, building in $IMAGE"
    tar -cf - --exclude=./dist --exclude=./.git . \
        | docker run -i --rm -e CGO_ENABLED=0 -e GOOS=linux -e GOARCH=arm -e GOARM=7 -e OUT="$OUT" "$IMAGE" \
            sh -c 'mkdir -p /src && tar -xf - -C /src && cd /src && go build -trimpath -ldflags "-s -w" -o "$OUT" . && tar -cf - "$OUT"' \
        | tar -xf -
else
    echo "error: neither go nor docker is available; cannot build." >&2
    echo "       A prebuilt binary cannot be faked — see Dockerfile.golang and AGENTS.md." >&2
    exit 1
fi

sha256sum "$OUT" > "$OUT.sha256"
ls -l "$OUT" "$OUT.sha256"
