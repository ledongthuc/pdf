package pdf

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"fmt"

	"github.com/xdg-go/stringprep"
)

// CopyRestricted reports whether the AES-256 standard security handler
// disallows copying text and graphics for the current user. It does not
// report restrictions for older security handlers.
func (r *Reader) CopyRestricted() bool { return r.copyRestricted }

// ISO 32000-2, 7.6.4.3, algorithms 2.A and 13. Revision 5 uses the
// earlier Adobe extension's single SHA-256 digest in place of algorithm 2.B.
func (r *Reader) initAES256(d dict, password string) error {
	rev, _ := d["R"].(int64)
	if (rev != 5 && rev != 6) || !standardAESFilter(d, "AESV3", 32) {
		return fmt.Errorf("unsupported PDF: V=5 security handler (R=%d)", rev)
	}
	if n := d["Length"]; n != nil && n != int64(256) {
		return fmt.Errorf("malformed PDF: invalid AES-256 key length")
	}
	for field, size := range map[name]int{"O": 48, "U": 48, "OE": 32, "UE": 32, "Perms": 16} {
		if s, ok := d[field].(string); !ok || len(s) != size {
			return fmt.Errorf("malformed PDF: invalid AES-256 %s entry", field)
		}
	}
	p, ok := d["P"].(int64)
	if !ok || p < -1<<31 || p > 1<<32-1 {
		return fmt.Errorf("malformed PDF: invalid AES-256 permissions")
	}
	metadata := true
	if m, exists := d["EncryptMetadata"]; exists {
		metadata, ok = m.(bool)
		if !ok {
			return fmt.Errorf("malformed PDF: invalid EncryptMetadata")
		}
	}
	if rev == 6 {
		prepared, err := stringprep.SASLprep.Prepare(password)
		if err != nil {
			return ErrInvalidPassword
		}
		password = prepared
	}
	pw := []byte(password[:min(len(password), 127)])
	u := []byte(d["U"].(string))
	// Owner hashes include the full U entry. The first salt authenticates
	// the password and the second derives the key for OE or UE.
	entry, extra, wrapped := []byte(d["O"].(string)), u, d["OE"].(string)
	owner := subtle.ConstantTimeCompare(aes256Hash(rev, pw, entry[32:40], extra), entry[:32]) == 1
	if !owner {
		entry, extra, wrapped = u, nil, d["UE"].(string)
		if subtle.ConstantTimeCompare(aes256Hash(rev, pw, entry[32:40], extra), entry[:32]) != 1 {
			return ErrInvalidPassword
		}
	}
	block, _ := aes.NewCipher(aes256Hash(rev, pw, entry[40:], extra))
	key := make([]byte, 32)
	cipher.NewCBCDecrypter(block, make([]byte, aes.BlockSize)).CryptBlocks(key, []byte(wrapped))

	// Verify the encrypted permissions before installing the file key.
	block, _ = aes.NewCipher(key)
	var perms [aes.BlockSize]byte
	block.Decrypt(perms[:], []byte(d["Perms"].(string)))
	flag := byte('T')
	if !metadata {
		flag = 'F'
	}
	if binary.LittleEndian.Uint32(perms[:4]) != uint32(p) || binary.LittleEndian.Uint32(perms[4:8]) != 0xffffffff || perms[8] != flag || string(perms[9:12]) != "adb" {
		return fmt.Errorf("malformed PDF: inconsistent AES-256 permissions")
	}
	r.key, r.useAES = key, true
	r.clearMetadata = !metadata
	r.copyRestricted = !owner && p&16 == 0
	return nil
}

// Algorithm 2.B. The final ciphertext byte determines when to stop
// after at least 64 rounds. Reuse one buffer for all repetitions.
func aes256Hash(rev int64, pw, salt, user []byte) []byte {
	h := sha256.New()
	h.Write(pw)
	h.Write(salt)
	h.Write(user)
	k := h.Sum(nil)
	if rev == 5 {
		return k
	}
	buf := make([]byte, 64*(len(pw)+sha512.Size+len(user)))
	for round := 1; ; round++ {
		unit := append(buf[:0], pw...)
		unit = append(unit, k...)
		unit = append(unit, user...)
		e := buf[:64*len(unit)]
		for i := len(unit); i < len(e); i *= 2 {
			copy(e[i:], e[:i])
		}
		block, _ := aes.NewCipher(k[:16])
		cipher.NewCBCEncrypter(block, k[16:32]).CryptBlocks(e, e)
		// 256 is congruent to 1 modulo 3.
		sum := 0
		for _, b := range e[:16] {
			sum += int(b)
		}
		switch sum % 3 {
		case 0:
			digest := sha256.Sum256(e)
			k = digest[:]
		case 1:
			digest := sha512.Sum384(e)
			k = digest[:]
		case 2:
			digest := sha512.Sum512(e)
			k = digest[:]
		}
		if round >= 64 && round >= int(e[len(e)-1])+32 {
			return k[:32]
		}
	}
}

func unpadAES256(b []byte) ([]byte, error) {
	if len(b) >= aes.BlockSize {
		n := int(b[len(b)-1])
		if n > 0 && n <= aes.BlockSize {
			for _, v := range b[len(b)-n:] {
				if int(v) != n {
					return nil, fmt.Errorf("malformed PDF: invalid AES-256 padding")
				}
			}
			return b[:len(b)-n], nil
		}
	}
	return nil, fmt.Errorf("malformed PDF: invalid AES-256 padding")
}
