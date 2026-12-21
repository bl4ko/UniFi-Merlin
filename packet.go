package main

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
)

const limit = 1 << 20

func bounded(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if len(b) > limit {
		return nil, errors.New("oversized controller response")
	}
	return b, err
}

func packet(mac net.HardwareAddr, key, body []byte, gcm bool) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	h := make([]byte, 40)
	copy(h, "TNBU")
	h[7], h[15], h[35] = 1, 1, 1
	copy(h[8:14], mac)
	iv := h[16:32]
	rand.Read(iv)
	if gcm {
		h[15] |= 8
		a, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, err
		}
		binary.BigEndian.PutUint32(h[36:], uint32(len(body)+a.Overhead()))
		return a.Seal(h, iv, body, h), nil
	}
	pad := 16 - len(body)%16
	out := append(h, body...)
	out = append(out, bytes.Repeat([]byte{byte(pad)}, pad)...)
	binary.BigEndian.PutUint32(out[36:], uint32(len(out)-40))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out[40:], out[40:])
	return out, nil
}

func unpack(b, key []byte, gcm bool) ([]byte, error) {
	invalid := errors.New("invalid inform packet")
	if len(b) < 56 || string(b[:4]) != "TNBU" || binary.BigEndian.Uint32(b[4:]) != 1 || int(binary.BigEndian.Uint32(b[36:])) != len(b)-40 {
		return nil, invalid
	}
	flags := binary.BigEndian.Uint16(b[14:])
	if flags&^0x0a != 1 || (gcm && flags&8 == 0) {
		return nil, invalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	iv, body := b[16:32], b[40:]
	if flags&8 != 0 {
		a, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, err
		}
		body, err = a.Open(nil, iv, body, b[:40])
		if err != nil {
			return nil, invalid
		}
	} else {
		if len(body)%16 != 0 {
			return nil, invalid
		}
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(body, body)
		n := int(body[len(body)-1])
		if n < 1 || n > 16 || !bytes.Equal(body[len(body)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
			return nil, invalid
		}
		body = body[:len(body)-n]
	}
	if flags&2 != 0 {
		z, err := zlib.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, invalid
		}
		defer z.Close()
		return bounded(z)
	}
	return body, nil
}
