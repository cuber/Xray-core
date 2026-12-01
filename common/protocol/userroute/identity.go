// Package userroute implements the bounded identity grammar of Core spec028.
package userroute

import (
	"errors"
	"strings"
)

const (
	MaxSuffixBytes      = 512
	MaxLandingBytes     = 255
	MaxKeys             = 8
	MaxValuesPerKey     = 16
	MaxKeyBytes         = 32
	MaxValueBytes       = 64
	MaxFacts            = MaxKeys * MaxValuesPerKey
	MaxAlternativeBytes = 2048
	MaxAtoms            = 16
	MaxAlternatives     = 128
)

type Status uint8

const (
	Plain Status = iota
	Valid
	Noncanonical
	InvalidSyntax
	LimitExceeded
)

var (
	errNoncanonical  = errors.New("user route identity is not canonical")
	errInvalidSyntax = errors.New("invalid user route identity syntax")
	errLimitExceeded = errors.New("user route identity limit exceeded")
)

func (s Status) String() string {
	switch s {
	case Plain:
		return "plain"
	case Valid:
		return "valid"
	case Noncanonical:
		return "noncanonical"
	case LimitExceeded:
		return "limit_exceeded"
	default:
		return "invalid_syntax"
	}
}

func (s Status) Err() error {
	switch s {
	case Plain, Valid:
		return nil
	case Noncanonical:
		return errNoncanonical
	case LimitExceeded:
		return errLimitExceeded
	default:
		return errInvalidSyntax
	}
}

type factSpan struct {
	keyStart, keyEnd     uint16
	valueStart, valueEnd uint16
}

// View is caller-owned and never retained by a compiled matcher. Offsets are
// relative to the bounded suffix, not the unbounded opaque principal.
type View struct {
	raw        string
	start      int
	landingEnd uint16
	count      uint16
	status     Status
	facts      [MaxFacts]factSpan
}

type searchSite uint8

const (
	searchRecognitionSemi searchSite = iota
	searchRecognitionAt
	searchRecognitionSuffix
	searchParseAt
	searchValidateAt
	searchLanding
	searchAttributeEnd
	searchKeyEnd
	searchValueEnd
	searchSiteCount
)

func IsStructured(raw string) bool {
	hookRecognition()
	semi := indexByte(raw, ';', searchRecognitionSemi)
	if semi < 0 {
		return false
	}
	at := lastIndexByte(raw, '@', searchRecognitionAt)
	return at >= 0 && (semi > at || indexByte(raw[at+1:], ';', searchRecognitionSuffix) >= 0)
}

// Validate leaves legacy identities untouched and allocates no fact array.
func Validate(raw string) error {
	if !IsStructured(raw) {
		return nil
	}
	return scan(raw, lastIndexByte(raw, '@', searchValidateAt)+1, nil).Err()
}

func (v *View) Parse(raw string) Status {
	hookParse()
	v.raw = raw
	v.start = lastIndexByte(raw, '@', searchParseAt) + 1
	v.count = 0
	v.landingEnd = 0
	if !IsStructured(raw) {
		v.status = Plain
		return v.status
	}
	v.status = scan(raw, v.start, v)
	return v.status
}

func (v *View) Status() Status { return v.status }

func (v *View) Principal() string {
	if v.status != Valid {
		return ""
	}
	return v.raw[:v.start-1]
}

func (v *View) Landing() string {
	if v.status == Valid {
		return v.raw[v.start : v.start+int(v.landingEnd)]
	}
	if v.status == Plain && v.start > 0 {
		return strings.ToLower(v.raw[v.start:])
	}
	return ""
}

func (v *View) FactCount() int {
	if v.status != Valid {
		return 0
	}
	return int(v.count)
}

func (v *View) Fact(index int) (string, string) {
	if index < 0 || index >= v.FactCount() {
		return "", ""
	}
	f := v.facts[index]
	return v.raw[v.start+int(f.keyStart) : v.start+int(f.keyEnd)],
		v.raw[v.start+int(f.valueStart) : v.start+int(f.valueEnd)]
}

func (v *View) Has(key, value string) bool {
	found, _ := v.find(key, value)
	return found
}

// The count is used by the deterministic complexity gate, not exported metrics.
func (v *View) find(key, value string) (bool, int) {
	hookMembership()
	lo, hi := 0, v.FactCount()
	comparisons := 0
	for lo < hi {
		comparisons++
		hookTuple()
		mid := lo + (hi-lo)/2
		k, val := v.Fact(mid)
		order := strings.Compare(k, key)
		if order == 0 {
			order = strings.Compare(val, value)
		}
		switch {
		case order == 0:
			return true, comparisons
		case order < 0:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return false, comparisons
}

func token(s string, max int, dot bool) Status {
	if len(s) == 0 {
		return InvalidSyntax
	}
	if len(s) > max {
		return LimitExceeded
	}
	for i := range len(s) {
		hookTokenByte()
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || dot && c == '.' {
			continue
		}
		if c >= 'A' && c <= 'Z' || c == ' ' || c == '\t' {
			return Noncanonical
		}
		return InvalidSyntax
	}
	return Valid
}

func scan(raw string, start int, view *View) Status {
	hookScan(view != nil)
	if len(raw)-start > MaxSuffixBytes {
		return LimitExceeded
	}
	landingEnd := start + indexByte(raw[start:], ';', searchLanding)
	if status := token(raw[start:landingEnd], MaxLandingBytes, true); status != Valid {
		return status
	}
	if view != nil {
		view.landingEnd = uint16(landingEnd - start)
	}
	var previousKey string
	keys, facts := 0, 0
	for pos := landingEnd + 1; ; {
		end := len(raw)
		if semi := indexByte(raw[pos:], ';', searchAttributeEnd); semi >= 0 {
			end = pos + semi
		}
		eq := indexByte(raw[pos:end], '=', searchKeyEnd)
		if eq < 0 {
			return InvalidSyntax
		}
		keyEnd := pos + eq
		key := raw[pos:keyEnd]
		if status := token(key, MaxKeyBytes, false); status != Valid {
			return status
		}
		if keys > 0 && compareTokens(key, previousKey, true) <= 0 {
			return Noncanonical
		}
		keys++
		if keys > MaxKeys {
			return LimitExceeded
		}
		previousKey = key
		var previousValue string
		values := 0
		for valueStart := keyEnd + 1; ; {
			valueEnd := end
			if comma := indexByte(raw[valueStart:end], ',', searchValueEnd); comma >= 0 {
				valueEnd = valueStart + comma
			}
			value := raw[valueStart:valueEnd]
			if status := token(value, MaxValueBytes, true); status != Valid {
				return status
			}
			if values > 0 && compareTokens(value, previousValue, false) <= 0 {
				return Noncanonical
			}
			values++
			if values > MaxValuesPerKey || facts >= MaxFacts {
				return LimitExceeded
			}
			previousValue = value
			if view != nil {
				hookFactWrite()
				view.facts[facts] = factSpan{uint16(pos - start), uint16(keyEnd - start), uint16(valueStart - start), uint16(valueEnd - start)}
				view.count = uint16(facts + 1)
			}
			facts++
			if valueEnd == end {
				break
			}
			valueStart = valueEnd + 1
		}
		if end == len(raw) {
			return Valid
		}
		pos = end + 1
	}
}
