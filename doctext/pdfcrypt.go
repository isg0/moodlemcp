// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5" //nolint:gosec // PDF's standard security handler is defined with MD5; this only reads files.
	"crypto/rc4" //nolint:gosec // PDF's standard security handler is defined with RC4; this only reads files.
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"hash"
)

// pdfCrypt decrypts the strings and streams of a PDF encrypted with the
// standard security handler and an empty user password (files that open
// without a password but carry permissions). A file that needs a
// password is not read.
type pdfCrypt struct {
	key []byte
	// aesStr, aesStm: strings or streams use AES (else RC4); v5: the
	// file key is used as it is (AES-256).
	aesStr, aesStm bool
	noStr, noStm   bool
	v5             bool
}

// padding is the password padding of the standard security handler.
var padding = []byte{0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41, 0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80, 0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A}

// setupCrypt reads the /Encrypt dictionary; it fails for a handler other
// than the standard one or when the empty user password does not open
// the file.
func (f *pdfFile) setupCrypt() error {
	enc := f.dict(f.trailer["Encrypt"])
	if enc == nil {
		return ErrEncrypted
	}
	if f.name(enc["Filter"]) != "Standard" {
		return ErrEncrypted
	}
	v, _ := asInt(f.resolve(enc["V"]))
	r, _ := asInt(f.resolve(enc["R"]))
	o, _ := f.resolve(enc["O"]).(pstring)
	u, _ := f.resolve(enc["U"]).(pstring)
	c := &pdfCrypt{}
	if v >= 4 {
		cfs := f.dict(enc["CF"])
		cfm := func(name pname) (aes, none bool) {
			if name == "Identity" || name == "" {
				return false, name == "Identity"
			}
			m := f.name(f.dict(cfs[name])["CFM"])
			return m == "AESV2" || m == "AESV3", m == "None"
		}
		c.aesStr, c.noStr = cfm(f.name(enc["StrF"]))
		c.aesStm, c.noStm = cfm(f.name(enc["StmF"]))
	}
	if r >= 5 {
		ue, _ := f.resolve(enc["UE"]).(pstring)
		key, ok := userKeyV5(int(r), u, ue)
		if !ok {
			return ErrEncrypted
		}
		c.key, c.v5 = key, true
		f.crypt = c
		return nil
	}
	length := int64(40)
	if n, ok := asInt(f.resolve(enc["Length"])); ok && n >= 40 && n <= 128 {
		length = n
	}
	if r == 2 {
		length = 40
	}
	p, _ := asInt(f.resolve(enc["P"]))
	var id []byte
	if ids := f.array(f.trailer["ID"]); len(ids) > 0 {
		id, _ = f.resolve(ids[0]).(pstring)
	}
	meta := true
	if b, ok := f.resolve(enc["EncryptMetadata"]).(bool); ok {
		meta = b
	}
	key := fileKey(int(r), int(length/8), o, int32(p), id, meta) //nolint:gosec // G115: /P is a 32-bit field.
	if !checkUser(int(r), key, u, id) {
		return ErrEncrypted
	}
	c.key = key
	if v < 4 {
		c.aesStr, c.aesStm = false, false
	}
	f.crypt = c
	return nil
}

// fileKey is algorithm 2 with the empty password.
func fileKey(r, n int, o []byte, p int32, id []byte, meta bool) []byte {
	h := md5.New() //nolint:gosec // see the import.
	h.Write(padding)
	h.Write(o)
	var pb [4]byte
	binary.LittleEndian.PutUint32(pb[:], uint32(p)) //nolint:gosec // G115: /P is a 32-bit field, written as its bits.
	h.Write(pb[:])
	h.Write(id)
	if r >= 4 && !meta {
		h.Write([]byte{0xff, 0xff, 0xff, 0xff})
	}
	key := h.Sum(nil)
	n = min(max(n, 5), 16)
	if r >= 3 {
		for range 50 {
			s := md5.Sum(key[:n]) //nolint:gosec // see the import.
			key = s[:]
		}
	}
	return key[:n]
}

// checkUser tells whether key opens the file (algorithms 4 and 5).
func checkUser(r int, key, u, id []byte) bool {
	if len(u) < 16 {
		return false
	}
	if r == 2 {
		got := rc4XOR(key, padding)
		return bytes.Equal(got, u[:min(32, len(u))])
	}
	h := md5.New() //nolint:gosec // see the import.
	h.Write(padding)
	h.Write(id)
	x := rc4XOR(key, h.Sum(nil))
	for i := 1; i <= 19; i++ {
		k := make([]byte, len(key))
		for j := range key {
			k[j] = key[j] ^ byte(i)
		}
		x = rc4XOR(k, x)
	}
	return bytes.Equal(x[:16], u[:16])
}

func rc4XOR(key, data []byte) []byte {
	c, err := rc4.NewCipher(key) //nolint:gosec // see the import.
	if err != nil {
		return nil
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

// userKeyV5 opens an AES-256 file (R5, R6) with the empty password.
func userKeyV5(r int, u, ue []byte) ([]byte, bool) {
	if len(u) < 48 || len(ue) < 32 {
		return nil, false
	}
	if !bytes.Equal(hashV5(r, nil, u[32:40], nil), u[:32]) {
		return nil, false
	}
	k := hashV5(r, nil, u[40:48], nil)
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, false
	}
	out := make([]byte, 32)
	cipher.NewCBCDecrypter(block, make([]byte, 16)).CryptBlocks(out, ue[:32])
	return out, true
}

// hashV5 is the password hash of R5 (SHA-256) and R6 (algorithm 2.B).
func hashV5(r int, pw, salt, udata []byte) []byte {
	sum := sha256.Sum256(append(append(append([]byte{}, pw...), salt...), udata...))
	k := sum[:]
	if r == 5 {
		return k
	}
	for i := 0; ; i++ {
		k1 := bytes.Repeat(append(append(append([]byte{}, pw...), k...), udata...), 64)
		block, err := aes.NewCipher(k[:16])
		if err != nil {
			return nil
		}
		e := make([]byte, len(k1))
		cipher.NewCBCEncrypter(block, k[16:32]).CryptBlocks(e, k1)
		m := 0
		for _, b := range e[:16] {
			m += int(b)
		}
		var h hash.Hash
		switch m % 3 {
		case 0:
			h = sha256.New()
		case 1:
			h = sha512.New384()
		default:
			h = sha512.New()
		}
		h.Write(e)
		k = h.Sum(nil)
		if i >= 63 && int(e[len(e)-1]) <= i-31 {
			return k[:32]
		}
	}
}

// decrypt decrypts a string or stream of the object ref.
func (c *pdfCrypt) decrypt(ref pref, data []byte) []byte {
	return c.decryptAs(ref, data, true)
}

func (c *pdfCrypt) decryptAs(ref pref, data []byte, stream bool) []byte {
	useAES, none := c.aesStm, c.noStm
	if !stream {
		useAES, none = c.aesStr, c.noStr
	}
	if none {
		return data
	}
	key := c.key
	if !c.v5 {
		h := md5.New() //nolint:gosec // see the import.
		h.Write(c.key)
		h.Write([]byte{byte(ref.n), byte(ref.n >> 8), byte(ref.n >> 16), byte(ref.g), byte(ref.g >> 8)}) //nolint:gosec // G115: object keys take the low bytes.
		if useAES {
			h.Write([]byte("sAlT"))
		}
		key = h.Sum(nil)[:min(len(c.key)+5, 16)]
	}
	if !useAES && !c.v5 {
		return rc4XOR(key, data)
	}
	return aesCBC(key, data)
}

// aesCBC decrypts AES-CBC data with its IV in front and PKCS#7 padding.
func aesCBC(key, data []byte) []byte {
	if len(data) < 32 || len(data)%16 != 0 {
		return nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	out := make([]byte, len(data)-16)
	cipher.NewCBCDecrypter(block, data[:16]).CryptBlocks(out, data[16:])
	if p := int(out[len(out)-1]); p >= 1 && p <= 16 && p <= len(out) {
		out = out[:len(out)-p]
	}
	return out
}
