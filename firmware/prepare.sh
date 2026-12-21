#!/bin/sh
set -eu
source_dir=$(CDPATH='' cd "$(dirname "$0")" && pwd)
cd "${1:?Pass a clean checkout of the RT-AC86U fork}"
base=ba7bc82e112b0b02c32707ae988ded0fd4703927
changes=$(git status --porcelain)
if test "$(git rev-parse HEAD)" != "$base" || test -n "$changes"; then
    echo "Expected a clean RT-AC86U checkout at $base" >&2
    exit 1
fi
test -f release/src/router/rc/init.c
test "$(git hash-object release/src/router/rc/init.c)" = "$(git rev-parse HEAD:release/src/router/rc/init.c)"
test ! -e release/src/router/rc/merlin-boot.h
test ! -L release/src/router/rc/merlin-boot.h
git apply --check --unidiff-zero "$source_dir/init.patch"
cp "$source_dir/merlin-boot.h" release/src/router/rc/merlin-boot.h
git apply --unidiff-zero "$source_dir/init.patch"
