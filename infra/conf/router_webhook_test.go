package conf_test

import (
	"encoding/json"
	"testing"

	"github.com/xtls/xray-core/app/router"
	. "github.com/xtls/xray-core/infra/conf"
)

func TestRouterWebhookPerDestination(t *testing.T) {
	build := func(webhook string) *router.WebhookConfig {
		t.Helper()
		config := new(RouterConfig)
		raw := `{"rules": [{"outboundTag": "direct", "network": "udp", "webhook": ` + webhook + `}]}`
		if err := json.Unmarshal([]byte(raw), config); err != nil {
			t.Fatal(err)
		}
		built, err := config.Build()
		if err != nil {
			t.Fatal(err)
		}
		return built.Rule[0].Webhook
	}

	on := build(`{"url": "http://127.0.0.1/hook", "deduplication": 60, "perDestination": true}`)
	if !on.PerDestination || on.Deduplication != 60 {
		t.Fatalf("perDestination not parsed: %+v", on)
	}

	off := build(`{"url": "http://127.0.0.1/hook", "deduplication": 5}`)
	if off.PerDestination {
		t.Fatalf("perDestination must default to false: %+v", off)
	}
}
