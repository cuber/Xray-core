package conf

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/xtls/xray-core/app/router"
)

func TestRouteProxyIdentityStrictConfig(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	good := `{"version":2,"identity":{"key":"` + key + `"}}`
	for _, value := range []string{
		`null`, `true`, `2`, `{}`, `{"version":2}`, `{"version":2,"identity":null}`,
		`{"version":1,"identity":{"key":"` + key + `"}}`,
		`{"version":2,"identity":{"key":null}}`,
		`{"version":2,"identity":{"key":"bad"}}`,
		`{"version":2,"identity":{"key":"` + key + `","extra":true}}`,
		`{"version":2,"identity":{"key":"` + key + `","key":"` + key + `"}}`,
		`{"version":2,"version":2,"identity":{"key":"` + key + `"}}`,
		`{"version":2,"identity":{"key":"` + key + `"},"extra":0}`,
	} {
		if _, err := buildRouteProxyIdentity(json.RawMessage(value)); err == nil {
			t.Errorf("invalid policy accepted: %s", value)
		} else if strings.Contains(err.Error(), key) {
			t.Fatal("invalid-policy error leaked a key")
		}
	}
	policy, err := buildRouteProxyIdentity(json.RawMessage(good))
	if err != nil || policy.Version != 2 || len(policy.Identity.Key) != 32 {
		t.Fatalf("valid policy rejected: %v", err)
	}
}

func TestRouteProxyIdentityConfigAdmission(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"valid", `"ruleTag":"identity","network":"tcp","outboundTag":"local"`, true},
		{"missing-tag", `"network":"tcp","outboundTag":"local"`, false},
		{"missing-network", `"ruleTag":"identity","outboundTag":"local"`, false},
		{"udp", `"ruleTag":"identity","network":"udp","outboundTag":"local"`, false},
		{"mixed", `"ruleTag":"identity","network":"tcp,udp","outboundTag":"local"`, false},
		{"balancer", `"ruleTag":"identity","network":"tcp","balancerTag":"bal"`, false},
		{"both-targets", `"ruleTag":"identity","network":"tcp","outboundTag":"local","balancerTag":"bal"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"rules":[{"type":"field",` + tc.fields + `,"proxyProtocol":{"version":2,"identity":{"key":"` + key + `"}}}]}`
			var source RouterConfig
			err := json.Unmarshal([]byte(raw), &source)
			var built *router.Config
			if err == nil {
				built, err = source.Build()
			}
			if err == nil {
				r := new(router.Router)
				err = r.Init(context.Background(), built, nil, nil, nil)
				if err == nil {
					t.Cleanup(func() { r.Close() })
				}
			}
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}

func FuzzRouteProxyIdentityConfig(f *testing.F) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for _, seed := range []string{"null", "{}", `{"version":2,"identity":{"key":"` + key + `"}}`, `{"version":2,"version":2}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 8192 {
			return
		}
		policy, err := buildRouteProxyIdentity(json.RawMessage(input))
		if err == nil && (policy == nil || policy.Version != 2 || policy.Identity == nil || len(policy.Identity.Key) != 32) {
			t.Fatal("decoder admitted an incomplete identity policy")
		}
	})
}
