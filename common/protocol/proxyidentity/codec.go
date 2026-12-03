// Package proxyidentity authenticates route-selected identity metadata without
// changing the application stream or its proxy authentication protocol.
package proxyidentity

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

const (
	Version       = 1
	MaxRecordSize = 4096
	MaxEmailSize  = 3072
	MaxTagSize    = 255
	NonceSize     = 12
	TLVType       = 0xe0
	PrefixSize    = 16
	recordAADSize = PrefixSize + 4
)

var (
	signature = []byte("\r\n\r\n\x00\r\nQUIT\n")
	purpose   = []byte("xray-proxy-identity/v1")
	ErrRecord = errors.New("invalid encrypted proxy identity record")
	ErrClaims = errors.New("invalid proxy identity claims")
)

// Codec is immutable and may be shared by concurrent logical streams.
type Codec struct {
	aead   cipher.AEAD
	random io.Reader
}

func ParseKey(value string) ([]byte, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(key) != 32 || base64.StdEncoding.EncodeToString(key) != value {
		return nil, errors.New("proxy identity requires a canonical Base64 32-byte key")
	}
	return key, nil
}

func New(key []byte) (*Codec, error) {
	return newWithRandomSource(key, rand.Reader)
}

func newWithRandomSource(key []byte, random io.Reader) (*Codec, error) {
	if len(key) != 32 {
		return nil, errors.New("proxy identity requires a 32-byte key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("proxy identity cipher unavailable")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("proxy identity AEAD unavailable")
	}
	return &Codec{aead: aead, random: random}, nil
}

func validText(value string, limit int) bool {
	return len(value) != 0 && len(value) <= limit && utf8.ValidString(value)
}

func ValidateClaims(claims *Claims) error {
	if claims == nil || !validText(claims.CoreInstanceId, MaxTagSize) ||
		!validText(claims.InboundInstanceId, MaxTagSize) || !validText(claims.InboundTag, MaxTagSize) ||
		!validText(claims.Email, MaxEmailSize) || !validText(claims.RuleTag, MaxTagSize) ||
		claims.IssuedUnixNs <= 0 || len(claims.ProtoReflect().GetUnknown()) != 0 {
		return ErrClaims
	}
	return nil
}

func aad(prefix []byte) []byte {
	result := make([]byte, 0, len(purpose)+len(prefix))
	result = append(result, purpose...)
	return append(result, prefix...)
}

// SealRecord emits PROXY v2/UNSPEC, with one versioned authenticated TLV.
func (c *Codec) SealRecord(claims *Claims) ([]byte, error) {
	if c == nil || c.aead == nil || c.random == nil {
		return nil, ErrRecord
	}
	if err := ValidateClaims(claims); err != nil {
		return nil, err
	}
	plain, err := (proto.MarshalOptions{Deterministic: true}).Marshal(claims)
	if err != nil {
		return nil, ErrClaims
	}
	size := recordAADSize + NonceSize + len(plain) + c.aead.Overhead()
	if size > MaxRecordSize {
		return nil, ErrClaims
	}
	header := make([]byte, recordAADSize, size)
	copy(header, signature)
	header[12] = 0x21
	header[13] = 0 // Identity does not claim a source IP or carrier transport.
	binary.BigEndian.PutUint16(header[14:16], uint16(size-PrefixSize))
	header[16] = TLVType
	binary.BigEndian.PutUint16(header[17:19], uint16(size-PrefixSize-3))
	header[19] = Version
	// Read directly so entropy failures return no record instead of the random
	// nonce helper's process-fatal crypto/rand.Read behavior.
	var nonce [NonceSize]byte
	if _, err := io.ReadFull(c.random, nonce[:]); err != nil {
		return nil, ErrRecord
	}
	authenticated := aad(header)
	header = append(header, nonce[:]...)
	return c.aead.Seal(header, nonce[:], plain, authenticated), nil
}

// RecordSize bounds a complete advertised frame before callers allocate/read it.
func RecordSize(prefix []byte) (int, error) {
	if len(prefix) != PrefixSize || !bytes.Equal(prefix[:12], signature) ||
		prefix[12] != 0x21 || prefix[13] != 0 {
		return 0, ErrRecord
	}
	size := PrefixSize + int(binary.BigEndian.Uint16(prefix[14:16]))
	if size < recordAADSize+NonceSize+16 || size > MaxRecordSize {
		return 0, ErrRecord
	}
	return size, nil
}

func (c *Codec) OpenRecord(record []byte) (*Claims, [NonceSize]byte, error) {
	var nonce [NonceSize]byte
	if c == nil || c.aead == nil || len(record) < PrefixSize {
		return nil, nonce, ErrRecord
	}
	size, err := RecordSize(record[:PrefixSize])
	if err != nil || size != len(record) || record[16] != TLVType || record[19] != Version ||
		int(binary.BigEndian.Uint16(record[17:19])) != len(record)-PrefixSize-3 {
		return nil, nonce, ErrRecord
	}
	plain, err := c.aead.Open(nil, record[recordAADSize:recordAADSize+NonceSize], record[recordAADSize+NonceSize:], aad(record[:recordAADSize]))
	if err != nil {
		return nil, nonce, ErrRecord
	}
	claims := new(Claims)
	if !validClaimFields(plain) {
		return nil, nonce, ErrClaims
	}
	if err := proto.Unmarshal(plain, claims); err != nil || ValidateClaims(claims) != nil {
		return nil, nonce, ErrClaims
	}
	copy(nonce[:], record[recordAADSize:recordAADSize+NonceSize])
	return claims, nonce, nil
}

// Each version-one field occurs exactly once with its declared wire type. Do
// not let protobuf's last-value-wins behavior hide ambiguous authenticated data.
func validClaimFields(data []byte) bool {
	var seen uint8
	for len(data) > 0 {
		number, typ, n := protowire.ConsumeTag(data)
		if n < 0 || number < 1 || number > 6 || seen&(1<<number) != 0 ||
			(number < 6 && typ != protowire.BytesType) || (number == 6 && typ != protowire.VarintType) {
			return false
		}
		seen |= 1 << number
		data = data[n:]
		n = protowire.ConsumeFieldValue(number, typ, data)
		if n < 0 {
			return false
		}
		data = data[n:]
	}
	return seen == 0x7e
}
