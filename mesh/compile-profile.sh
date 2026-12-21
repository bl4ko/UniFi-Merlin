#!/bin/sh
set -eu
ln -s /home/docker/am-toolchains/brcm-arm-hnd /opt/toolchains
tools=/opt/toolchains/crosstools-arm-gcc-5.3-linux-4.1-glibc-2.22-binutils-2.25/usr
LD_LIBRARY_PATH="$tools/lib" "$tools/bin/arm-linux-gcc" -Os -Wall -Wextra -Werror -s -o /tmp/mesh-profile /code/profile.c -ldl
cat /tmp/mesh-profile
