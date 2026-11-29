package router_test

import (
	"context"
	"testing"

	"github.com/golang/mock/gomock"
	. "github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	routing_session "github.com/xtls/xray-core/features/routing/session"
	"github.com/xtls/xray-core/testing/mocks"
)

func newPrependTestRouter(t *testing.T) *Router {
	t.Helper()
	config := &Config{
		Rule: []*RoutingRule{
			{
				RuleTag:   "catchall",
				TargetTag: &RoutingRule_Tag{Tag: "direct"},
				Networks:  []net.Network{net.Network_TCP, net.Network_UDP},
			},
		},
	}
	mockCtl := gomock.NewController(t)
	t.Cleanup(mockCtl.Finish)
	r := new(Router)
	common.Must(r.Init(context.TODO(), config, mocks.NewDNSClient(mockCtl), &mockOutboundManager{
		Manager:         mocks.NewOutboundManager(mockCtl),
		HandlerSelector: mocks.NewOutboundHandlerSelector(mockCtl),
	}, nil))
	return r
}

func banRule(ruleTag, email string, port uint32) *RoutingRule {
	return &RoutingRule{
		RuleTag:   ruleTag,
		TargetTag: &RoutingRule_Tag{Tag: "block"},
		UserEmail: []string{email},
		PortList:  &net.PortList{Range: []*net.PortRange{{From: port, To: port}}},
	}
}

func addRules(t *testing.T, r *Router, shouldAppend bool, rules ...*RoutingRule) error {
	t.Helper()
	return r.AddRule(serial.ToTypedMessage(&Config{Rule: rules}), shouldAppend)
}

func ruleTags(r *Router) []string {
	var tags []string
	for _, rt := range r.ListRule() {
		tags = append(tags, rt.GetRuleTag())
	}
	return tags
}

func pickTag(t *testing.T, r *Router, email string, port net.Port) string {
	t.Helper()
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{
		User: &protocol.MemoryUser{Email: email},
	})
	ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{
		Target: net.TCPDestination(net.ParseAddress("10.0.0.1"), port),
	}})
	route, err := r.PickRoute(routing_session.AsRoutingContext(ctx))
	common.Must(err)
	return route.GetOutboundTag()
}

func equalTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPrependRuleGoesFirst(t *testing.T) {
	r := newPrependTestRouter(t)

	if got := pickTag(t, r, "user123", 22); got != "direct" {
		t.Fatalf("before ban: expected direct, got %s", got)
	}

	common.Must(addRules(t, r, true, banRule("prepend:rwban:abc:22", "user123", 22)))

	if got, want := ruleTags(r), []string{"prepend:rwban:abc:22", "catchall"}; !equalTags(got, want) {
		t.Fatalf("rule order: got %v want %v", got, want)
	}
	if got := pickTag(t, r, "user123", 22); got != "block" {
		t.Errorf("banned user on :22: expected block, got %s", got)
	}
	if got := pickTag(t, r, "user123", 443); got != "direct" {
		t.Errorf("banned user on :443: expected direct, got %s", got)
	}
	if got := pickTag(t, r, "other", 22); got != "direct" {
		t.Errorf("other user on :22: expected direct, got %s", got)
	}

	common.Must(r.RemoveRule("prepend:rwban:abc:22"))
	if got, want := ruleTags(r), []string{"catchall"}; !equalTags(got, want) {
		t.Fatalf("after remove: got %v want %v", got, want)
	}
	if got := pickTag(t, r, "user123", 22); got != "direct" {
		t.Errorf("after unban: expected direct, got %s", got)
	}
}

func TestPrependMixedWithAppend(t *testing.T) {
	r := newPrependTestRouter(t)

	common.Must(addRules(t, r, true,
		banRule("prepend:a", "u1", 22),
		banRule("tail", "u2", 22),
		banRule("prepend:b", "u3", 22),
	))
	common.Must(addRules(t, r, true, banRule("prepend:c", "u4", 22)))

	want := []string{"prepend:c", "prepend:a", "prepend:b", "catchall", "tail"}
	if got := ruleTags(r); !equalTags(got, want) {
		t.Fatalf("rule order: got %v want %v", got, want)
	}
	// "tail" sits after the catch-all and never matches.
	if got := pickTag(t, r, "u2", 22); got != "direct" {
		t.Errorf("appended rule after catch-all: expected direct, got %s", got)
	}
}

func TestPrependDuplicateTagRejected(t *testing.T) {
	r := newPrependTestRouter(t)
	common.Must(addRules(t, r, true, banRule("prepend:x", "u1", 22)))
	if err := addRules(t, r, true, banRule("prepend:x", "u1", 22)); err == nil {
		t.Fatal("expected duplicate ruleTag error")
	}
	if got, want := ruleTags(r), []string{"prepend:x", "catchall"}; !equalTags(got, want) {
		t.Fatalf("rule list changed after failed add: got %v want %v", got, want)
	}
}

func TestPrependIgnoredOnReplace(t *testing.T) {
	r := newPrependTestRouter(t)
	common.Must(addRules(t, r, false,
		banRule("first", "u1", 22),
		banRule("prepend:second", "u2", 22),
	))
	if got, want := ruleTags(r), []string{"first", "prepend:second"}; !equalTags(got, want) {
		t.Fatalf("replace mode order: got %v want %v", got, want)
	}
}
