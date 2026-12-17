#!/bin/sh
# Run the test suite. Same container fallback as build.sh.
#
#   ./tools/test.sh            # go test ./...
#   ./tools/test.sh -run Sign  # extra args go to `go test`
set -eu
cd "$(dirname "$0")/.."
IMAGE=${GOLANG_IMAGE:-golang:1.23-alpine}

if command -v go >/dev/null 2>&1; then
    exec go test "$@" ./...
fi
if command -v docker >/dev/null 2>&1; then
    tar -cf - --exclude=./dist --exclude=./.git . \
        | docker run -i --rm "$IMAGE" \
            sh -c 'mkdir -p /src && tar -xf - -C /src && cd /src && go vet ./... && go test ./...'
    exit $?
fi
echo "error: neither go nor docker is available; cannot run the tests." >&2
exit 1
