OUT ?= build
ARM_CC ?= zig cc -target aarch64-linux-musl
ALPINE = alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2

.PHONY: all test test-boot package
all:
	mkdir -p "$(OUT)"
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$(OUT)/agent" .
	$(ARM_CC) -static -Os -s -Wall -Wextra -Werror -o "$(OUT)/dhdmode" psta/dhdmode.c

test:
	test -z "$$(gofmt -l *.go)"
	go vet ./...
	go test -race -count=1 ./...
	shellcheck services-start psta/*.sh

test-boot:
	for fault in gateway client; do \
		docker run --rm --network none -e FAULT=$$fault -v "$(CURDIR):/src:ro" -i $(ALPINE) sh -s < psta/test-boot.sh || exit 1; \
	done

package: all
	cp services-start psta/trial.sh LICENSE NOTICE "$(OUT)/"
	cd "$(OUT)" && shasum -a 256 agent dhdmode services-start trial.sh LICENSE NOTICE > SHA256SUMS
	cd "$(OUT)" && COPYFILE_DISABLE=1 tar -czf UniFi-Merlin-arm64.tar.gz agent dhdmode services-start trial.sh LICENSE NOTICE SHA256SUMS
