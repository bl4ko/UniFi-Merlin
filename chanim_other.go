//go:build !linux || !arm64

package main

import "errors"

func readChannelStats(string) (map[int]measurement, error) {
	return nil, errors.New("channel surveys require ARM64 Linux")
}
