package proxyidentity

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// Independently encoded with manual protobuf fields and Node.js crypto's
// aes-256-gcm, not this package's framing or protobuf marshaler. Key and nonce
// are public fixtures and must never be used for real traffic.
const fixedRecordHex = "0d0a0d0a000d0a515549540a21000093e0009001000102030405060708090a0b4d0eb574b780ef7de439e3fec38c6a62eab8e55b85153b515e0e9df1681b65a80c75c088ddb83ffe1ddc0b98fae20a1faf3509ee3f96c6a25efa5a757dcd818b83488616b2bf42087233910f9bfb7cd255e5ad074b162042ed8efbbe0e99dae8f1913d83ca35a16ee72cbe32e0c4c2e05dac75bafaa31c22dbf21c2fcbcf105151f9a4"

const fixedPlainHex = "0a0c636f72652d66697874757265120f696e626f756e642d666978747572651a0d656e7472792d666978747572652227416c696365406578616d706c652e74657374406c616e64696e673b617474723a6d6f64653d75732a10736572766963653a6964656e74697479308080a8b1e39fe7cb17"

func fixtureKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	return key
}

func fixtureClaims() *Claims {
	return &Claims{
		CoreInstanceId: "core-fixture", InboundInstanceId: "inbound-fixture",
		InboundTag: "entry-fixture", Email: "Alice@example.test@landing;attr:mode=us",
		RuleTag: "service:identity", IssuedUnixNs: 1700000000000000000,
	}
}

func fixtureHex(t testing.TB, value string) []byte {
	t.Helper()
	data, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fixtureCodec(t testing.TB) *Codec {
	t.Helper()
	codec, err := New(fixtureKey())
	if err != nil {
		t.Fatal(err)
	}
	return codec
}

func TestCodecIndependentFixedNonceVector(t *testing.T) {
	record := fixtureHex(t, fixedRecordHex)
	before := bytes.Clone(record)
	codec := fixtureCodec(t)
	claims, nonce, err := codec.OpenRecord(record)
	if err != nil || !proto.Equal(claims, fixtureClaims()) || !bytes.Equal(nonce[:], fixtureKey()[:NonceSize]) {
		t.Fatalf("independent vector mismatch: claims=%v nonce=%x err=%v", claims, nonce, err)
	}
	if !bytes.Equal(record, before) {
		t.Fatal("decoder mutated caller frame")
	}
	plain, err := (proto.MarshalOptions{Deterministic: true}).Marshal(claims)
	if err != nil || !bytes.Equal(plain, fixtureHex(t, fixedPlainHex)) {
		t.Fatalf("claims wire mismatch: %x %v", plain, err)
	}
	// A fixed nonce is injected only through the unexported test constructor.
	fixed, err := newWithRandomSource(fixtureKey(), bytes.NewReader(fixtureKey()[:NonceSize]))
	if err != nil {
		t.Fatal(err)
	}
	got, err := fixed.SealRecord(fixtureClaims())
	if err != nil || !bytes.Equal(got, record) {
		t.Fatalf("producer differs from independent fixture: %x %v", got, err)
	}
	if size, err := RecordSize(record[:PrefixSize]); err != nil || size != len(record) {
		t.Fatalf("size=%d err=%v", size, err)
	}
}

func TestCodecParseKeyAndOwnership(t *testing.T) {
	canonical := base64.StdEncoding.EncodeToString(fixtureKey())
	got, err := ParseKey(canonical)
	if err != nil || !bytes.Equal(got, fixtureKey()) {
		t.Fatal("canonical key rejected")
	}
	for _, input := range []string{
		"", "secret-key-canary", canonical + "\n", " " + canonical,
		strings.TrimRight(canonical, "="), canonical[:len(canonical)-2] + "9=",
		base64.StdEncoding.EncodeToString(make([]byte, 31)),
		base64.StdEncoding.EncodeToString(make([]byte, 33)),
		base64.URLEncoding.EncodeToString(bytes.Repeat([]byte{255}, 32)),
	} {
		if key, err := ParseKey(input); err == nil || key != nil || strings.Contains(err.Error(), input) && input != "" {
			t.Fatalf("invalid key accepted or disclosed: len=%d", len(input))
		}
	}
	for _, size := range []int{0, 1, 16, 24, 31, 33, 64} {
		if codec, err := New(make([]byte, size)); err == nil || codec != nil {
			t.Fatalf("invalid AES-256 key size=%d", size)
		}
	}
	key := fixtureKey()
	codec, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	clear(key)
	if _, _, err := codec.OpenRecord(fixtureHex(t, fixedRecordHex)); err != nil {
		t.Fatal("codec retained caller-owned key")
	}
}

func TestCodecRejectsEveryBitFlipAndTruncation(t *testing.T) {
	codec := fixtureCodec(t)
	record := fixtureHex(t, fixedRecordHex)
	for index := range record {
		for bit := range 8 {
			mutated := bytes.Clone(record)
			mutated[index] ^= 1 << bit
			claims, nonce, err := codec.OpenRecord(mutated)
			if err == nil || claims != nil || nonce != [NonceSize]byte{} {
				t.Fatalf("bit flip accepted: byte=%d bit=%d", index, bit)
			}
		}
	}
	for size := range len(record) {
		claims, nonce, err := codec.OpenRecord(record[:size])
		if err == nil || claims != nil || nonce != [NonceSize]byte{} {
			t.Fatalf("truncation accepted: size=%d", size)
		}
	}
	for _, extra := range [][]byte{{0}, record, {0xe0, 0, 1, 1}, {0xe1, 0, 1, 1}} {
		mutated := append(bytes.Clone(record), extra...)
		binary.BigEndian.PutUint16(mutated[14:16], uint16(len(mutated)-PrefixSize))
		if claims, _, err := codec.OpenRecord(mutated); err == nil || claims != nil {
			t.Fatal("trailing/duplicate/unknown TLV accepted")
		}
		binary.BigEndian.PutUint16(mutated[17:19], uint16(len(mutated)-PrefixSize-3))
		if claims, _, err := codec.OpenRecord(mutated); err == nil || claims != nil {
			t.Fatal("envelope extension accepted after rewriting both lengths")
		}
	}
	for _, size := range []int{0, 15, 17, 65535} {
		if size != 65535 {
			if _, err := RecordSize(make([]byte, size)); err == nil {
				t.Fatalf("bad prefix length=%d", size)
			}
			continue
		}
		prefix := bytes.Clone(record[:PrefixSize])
		binary.BigEndian.PutUint16(prefix[14:16], uint16(size))
		if _, err := RecordSize(prefix); err == nil {
			t.Fatal("oversized advertised record accepted")
		}
	}
	// Version one intentionally emits/accepts only UNSPEC, not carrier tuples.
	for _, family := range []byte{0x11, 0x12, 0x21, 0x22, 0x31} {
		prefix := bytes.Clone(record[:PrefixSize])
		prefix[13] = family
		if _, err := RecordSize(prefix); err == nil {
			t.Fatal("unsupported address family accepted")
		}
	}
}

// sealPlain bypasses all claims validation to test authenticated malformed
// plaintext. It uses standard GCM directly, not Codec.SealRecord.
func sealPlain(t testing.TB, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(fixtureKey())
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	header := fixtureHex(t, "0d0a0d0a000d0a515549540a21000000e0000001")
	size := len(header) + NonceSize + len(plain) + aead.Overhead()
	binary.BigEndian.PutUint16(header[14:16], uint16(size-PrefixSize))
	binary.BigEndian.PutUint16(header[17:19], uint16(size-PrefixSize-3))
	additional := append([]byte("xray-proxy-identity/v1"), header...)
	nonce := fixtureKey()[:NonceSize]
	return aead.Seal(append(header, nonce...), nonce, plain, additional)
}

func TestCodecRejectsAuthenticatedMalformedClaims(t *testing.T) {
	codec := fixtureCodec(t)
	plain := fixtureHex(t, fixedPlainHex)
	invalid := [][]byte{
		nil,
		{0xff},
		{0x0a, 0xff},
		{0x0a, 1, 0xff},
		append(bytes.Clone(plain), 0x38, 1),
		append(bytes.Clone(plain), 0x0a, 1, 'x'),
		append(bytes.Clone(plain), 0x30, 1),
		append(bytes.Clone(plain), 0x32, 1, 1),
	}
	for field := protowire.Number(1); field <= 6; field++ {
		without := []byte{}
		for data := plain; len(data) > 0; {
			num, typ, n := protowire.ConsumeTag(data)
			length := n + protowire.ConsumeFieldValue(num, typ, data[n:])
			if num != field {
				without = append(without, data[:length]...)
			}
			data = data[length:]
		}
		invalid = append(invalid, without)
	}
	for index, bad := range invalid {
		claims, nonce, err := codec.OpenRecord(sealPlain(t, bad))
		if !errors.Is(err, ErrClaims) || claims != nil || nonce != [NonceSize]byte{} {
			t.Fatalf("malformed authenticated claims accepted: case=%d err=%v", index, err)
		}
	}
}

func TestCodecRequiredClaimsAndBounds(t *testing.T) {
	codec := fixtureCodec(t)
	for _, mutate := range []func(*Claims){
		func(c *Claims) { c.CoreInstanceId = "" },
		func(c *Claims) { c.InboundInstanceId = "" },
		func(c *Claims) { c.InboundTag = "" },
		func(c *Claims) { c.Email = "" },
		func(c *Claims) { c.RuleTag = "" },
		func(c *Claims) { c.IssuedUnixNs = 0 },
		func(c *Claims) { c.IssuedUnixNs = -1 },
		func(c *Claims) { c.CoreInstanceId = strings.Repeat("c", MaxTagSize+1) },
		func(c *Claims) { c.InboundInstanceId = strings.Repeat("i", MaxTagSize+1) },
		func(c *Claims) { c.InboundTag = strings.Repeat("t", MaxTagSize+1) },
		func(c *Claims) { c.RuleTag = strings.Repeat("r", MaxTagSize+1) },
		func(c *Claims) { c.Email = strings.Repeat("e", MaxEmailSize+1) },
		func(c *Claims) { c.Email = "invalid\xff" },
		func(c *Claims) { c.InboundTag = "invalid\xff" },
		func(c *Claims) { c.ProtoReflect().SetUnknown([]byte{0x38, 1}) },
	} {
		claims := fixtureClaims()
		mutate(claims)
		if record, err := codec.SealRecord(claims); !errors.Is(err, ErrClaims) || record != nil {
			t.Fatal("invalid claims emitted a record")
		}
		plain, _ := proto.Marshal(claims)
		if decoded, _, err := codec.OpenRecord(sealPlain(t, plain)); err == nil || decoded != nil {
			t.Fatal("invalid authenticated claims decoded")
		}
	}
	if record, err := codec.SealRecord(nil); !errors.Is(err, ErrClaims) || record != nil {
		t.Fatal("nil claims emitted")
	}
	claims := fixtureClaims()
	claims.Email = strings.Repeat("\u00e9", MaxEmailSize/2)
	record, err := codec.SealRecord(claims)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := codec.OpenRecord(record); err != nil || !proto.Equal(got, claims) {
		t.Fatal("byte-bound UTF-8 claims did not round trip")
	}
	claims.CoreInstanceId = strings.Repeat("c", MaxTagSize)
	claims.InboundInstanceId = strings.Repeat("i", MaxTagSize)
	claims.InboundTag = strings.Repeat("t", MaxTagSize)
	claims.RuleTag = strings.Repeat("r", MaxTagSize)
	claims.Email = strings.Repeat("e", MaxEmailSize)
	if record, err := codec.SealRecord(claims); !errors.Is(err, ErrClaims) || record != nil {
		t.Fatal("aggregate bound not enforced")
	}
	for recordAADSize+NonceSize+16+proto.Size(claims) > MaxRecordSize {
		claims.Email = claims.Email[:len(claims.Email)-1]
	}
	record, err = codec.SealRecord(claims)
	if err != nil || len(record) != MaxRecordSize {
		t.Fatalf("exact record bound=%d err=%v", len(record), err)
	}
	if got, _, err := codec.OpenRecord(record); err != nil || !proto.Equal(got, claims) {
		t.Fatal("exact-bound record did not decode")
	}
	claims.Email += "e"
	if record, err := codec.SealRecord(claims); !errors.Is(err, ErrClaims) || record != nil {
		t.Fatal("one byte over record bound accepted")
	}
}

type failedRandomSource struct{}

func (failedRandomSource) Read([]byte) (int, error) {
	return 0, errors.New("random-source-secret-canary")
}

func TestCodecErrorsAndFreshNonces(t *testing.T) {
	for _, source := range []io.Reader{failedRandomSource{}, bytes.NewReader(nil), bytes.NewReader(make([]byte, NonceSize-1)), nil} {
		codec, err := newWithRandomSource(fixtureKey(), source)
		if err != nil {
			t.Fatal(err)
		}
		record, err := codec.SealRecord(fixtureClaims())
		if record != nil || !errors.Is(err, ErrRecord) || strings.Contains(err.Error(), "canary") {
			t.Fatal("entropy failure emitted a record or exposed cause")
		}
	}
	for _, codec := range []*Codec{nil, {}} {
		if record, err := codec.SealRecord(fixtureClaims()); record != nil || !errors.Is(err, ErrRecord) {
			t.Fatal("uninitialized codec sealed")
		}
		if claims, nonce, err := codec.OpenRecord(fixtureHex(t, fixedRecordHex)); claims != nil || nonce != [NonceSize]byte{} || !errors.Is(err, ErrRecord) {
			t.Fatal("uninitialized codec opened")
		}
	}
	other, err := New(bytes.Repeat([]byte{0x55}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if claims, nonce, err := other.OpenRecord(fixtureHex(t, fixedRecordHex)); claims != nil || nonce != [NonceSize]byte{} || !errors.Is(err, ErrRecord) {
		t.Fatal("wrong key authenticated record")
	}
	codec := fixtureCodec(t)
	seen := map[[NonceSize]byte]bool{}
	for range 128 {
		record, err := codec.SealRecord(fixtureClaims())
		if err != nil {
			t.Fatal(err)
		}
		claims, nonce, err := codec.OpenRecord(record)
		if err != nil || !proto.Equal(claims, fixtureClaims()) || seen[nonce] {
			t.Fatal("repeated claims did not get an independent nonce")
		}
		seen[nonce] = true
	}
}

func TestCodecConcurrentSealOpen(t *testing.T) {
	codec := fixtureCodec(t)
	const workers, iterations = 8, 64
	nonces := make(chan [NonceSize]byte, workers*iterations)
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claims := fixtureClaims()
			claims.Email = strings.Repeat("u", worker+1) + "@example.test"
			for range iterations {
				record, err := codec.SealRecord(claims)
				if err != nil {
					t.Error(err)
					return
				}
				got, nonce, err := codec.OpenRecord(record)
				if err != nil || !proto.Equal(got, claims) {
					t.Errorf("cross-stream identity: %v", err)
					return
				}
				nonces <- nonce
			}
		}()
	}
	wg.Wait()
	close(nonces)
	seen := map[[NonceSize]byte]bool{}
	for nonce := range nonces {
		if seen[nonce] {
			t.Fatal("nonce repeated across concurrent streams")
		}
		seen[nonce] = true
	}
	if len(seen) != workers*iterations {
		t.Fatal("missing concurrent records")
	}
}

func FuzzCodecOpenRecord(f *testing.F) {
	f.Add(fixtureHex(f, fixedRecordHex))
	f.Add([]byte{})
	f.Add(fixtureHex(f, fixedRecordHex)[:PrefixSize])
	codec := fixtureCodec(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > MaxRecordSize*2 {
			return
		}
		claims, nonce, err := codec.OpenRecord(data)
		if err != nil {
			if claims != nil || nonce != [NonceSize]byte{} {
				t.Fatal("failed decode exposed unauthenticated state")
			}
			return
		}
		if ValidateClaims(claims) != nil || len(data) > MaxRecordSize {
			t.Fatal("decoder admitted invalid state")
		}
	})
}

func FuzzCodecClaims(f *testing.F) {
	f.Add("user@example.test", "in", "rule", int64(1))
	f.Add("", "", "", int64(0))
	codec := fixtureCodec(f)
	f.Fuzz(func(t *testing.T, email, inbound, rule string, issued int64) {
		if len(email)+len(inbound)+len(rule) > MaxRecordSize*2 {
			return
		}
		claims := fixtureClaims()
		claims.Email, claims.InboundTag, claims.RuleTag, claims.IssuedUnixNs = email, inbound, rule, issued
		record, err := codec.SealRecord(claims)
		if err != nil {
			if record != nil {
				t.Fatal("failed encode returned a frame")
			}
			return
		}
		got, _, err := codec.OpenRecord(record)
		if err != nil || !proto.Equal(got, claims) {
			t.Fatal("valid claims were not preserved")
		}
	})
}
