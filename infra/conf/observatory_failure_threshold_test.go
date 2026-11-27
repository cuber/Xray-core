package conf_test

import (
	"fmt"
	"testing"

	"github.com/xtls/xray-core/app/observatory/burst"
	. "github.com/xtls/xray-core/infra/conf"
)

func TestObservatoryFailureThresholdJSON(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, value := range []int{-1, 0, 1, 3, 26, 1001} {
			settings := fmt.Sprintf(`"subjectSelector":["probe"],"pingConfig":{"sampling":25,"failureThreshold":%d}`, value)
			if grouped {
				settings = `"pingGroups":[{` + settings + `}]`
			}
			msg, err := loadJSON(func() Buildable { return new(BurstObservatoryConfig) })(`{` + settings + `}`)
			if value < 1 || value > 25 {
				if err == nil {
					t.Fatalf("grouped=%v value=%d accepted", grouped, value)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			cfg := msg.(*burst.Config)
			ping := cfg.PingConfig
			if grouped {
				ping = cfg.PingGroups[0].PingConfig
			}
			if ping.GetFailureThreshold() != int32(value) {
				t.Fatalf("loaded %v", ping)
			}
		}
	}
}
