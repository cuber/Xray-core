package conf

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
)

// Reject ambiguity inside the new object without changing legacy rule parsing.
func proxyIdentityObject(raw json.RawMessage, allowed ...string) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, errors.New("invalid route proxy identity object")
	}
	fields := make(map[string]json.RawMessage, len(allowed))
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, errors.New("invalid route proxy identity field")
		}
		found := false
		for _, field := range allowed {
			found = found || name == field
		}
		if _, duplicate := fields[name]; !found || duplicate {
			return nil, errors.New("unknown or duplicate route proxy identity field")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("invalid route proxy identity field value")
		}
		fields[name] = value
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, errors.New("invalid route proxy identity object ending")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("trailing route proxy identity data")
	}
	return fields, nil
}

func buildRouteProxyIdentity(raw json.RawMessage) (*router.RouteProxyProtocol, error) {
	fields, err := proxyIdentityObject(raw, "version", "identity")
	if err != nil || len(fields) != 2 {
		return nil, errors.New("route proxyProtocol requires version and identity")
	}
	var version uint32
	if err := json.Unmarshal(fields["version"], &version); err != nil || version != 2 {
		return nil, errors.New("route proxy identity requires PROXY version 2")
	}
	identity, err := proxyIdentityObject(fields["identity"], "key")
	if err != nil || len(identity) != 1 {
		return nil, errors.New("route proxy identity requires exactly one key")
	}
	var encoded string
	if err := json.Unmarshal(identity["key"], &encoded); err != nil {
		return nil, errors.New("invalid route proxy identity key")
	}
	key, err := proxyidentity.ParseKey(encoded)
	if err != nil {
		return nil, err
	}
	return &router.RouteProxyProtocol{Version: 2, Identity: &router.RouteProxyIdentity{Key: key}}, nil
}
