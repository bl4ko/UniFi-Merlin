OUT ?= build
ARM_CC ?= zig cc -target aarch64-linux-musl
ifeq ($(shell uname -s),Darwin)
TAR_OWNER = --uid 0 --gid 0
else
TAR_OWNER = --owner=0 --group=0
endif
ALPINE = alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2

TOOLCHAIN = gnuton/asuswrt-merlin-toolchains-docker@sha256:8c9681987352d6eb8a38708126c9c39edd8dd28a7bf6c0cedc0e9534387f9ab3
BINARIES = agent dhdmode services-start
DATA = trial.sh LICENSE NOTICE

.PHONY: all test test-boot package package-mesh mesh-tools
all:
	mkdir -p "$(OUT)"
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$(OUT)/agent" .
	$(ARM_CC) -static -Os -s -Wall -Wextra -Werror -o "$(OUT)/dhdmode" psta/dhdmode.c

test:
	test -z "$$(gofmt -l *.go)"
	go vet ./...
	go test -race -count=1 ./...
	shellcheck services-start psta/*.sh firmware/*.sh
	mkdir -p "$(OUT)"
	$(CC) -std=c99 -O2 -Wall -Wextra -Werror -o "$(OUT)/test-boot" firmware/test-boot.c
	"$(OUT)/test-boot"
	cd mesh && shellcheck -x -a -s busybox ./*.sh

test-boot:
	docker run --rm --network none -v "$(CURDIR):/src:ro" -i $(ALPINE) sh -s < mesh/test-guard.sh
	for fault in gateway client; do \
		docker run --rm --network none -e FAULT=$$fault -v "$(CURDIR):/src:ro" -i $(ALPINE) sh -s < psta/test-boot.sh || exit 1; \
	done

mesh-tools:
	mkdir -p "$(OUT)"
	$(ARM_CC) -static -Os -s -Wall -Wextra -Werror -o "$(OUT)/mesh-radio" mesh/radio.c
	docker run --rm --platform linux/amd64 --network none --user root \
		-v "$(CURDIR)/mesh:/code:ro" -w /tmp $(TOOLCHAIN) sh /code/compile-profile.sh > "$(OUT)/mesh-profile"
	cp mesh/mesh.sh mesh/parents.sh "$(OUT)/"

package-mesh: BINARIES += mesh-profile mesh-radio mesh.sh parents.sh
package-mesh: ARCHIVE = UniFi-Merlin-mesh-arm64.tar.gz
package-mesh: mesh-tools package

ARCHIVE = UniFi-Merlin-arm64.tar.gz
package: all
	cp services-start psta/trial.sh LICENSE NOTICE "$(OUT)/"
	cd "$(OUT)" && chmod 700 $(BINARIES) && chmod 600 $(DATA)
	cd "$(OUT)" && shasum -a 256 $(BINARIES) $(DATA) > SHA256SUMS
	cd "$(OUT)" && chmod 600 SHA256SUMS && COPYFILE_DISABLE=1 tar $(TAR_OWNER) --numeric-owner --format=ustar -czf "$(ARCHIVE)" $(BINARIES) $(DATA) SHA256SUMS
