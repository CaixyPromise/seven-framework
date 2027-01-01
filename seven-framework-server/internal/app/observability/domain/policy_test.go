package domain

import "testing"

func TestPolicyChecksRecipientsAndRouting(t *testing.T) {
	p := Policy{DigestSeconds: 60, Users: []string{"1", "01", " 1 "}, Roles: []string{"3"}, Feishu: Destination{Code: "group", Kind: "FEISHU_WEBHOOK", Targets: []string{"wrong"}}}
	if err := p.Normalize(); err != nil || len(p.Users) != 1 || len(p.Feishu.Targets) != 0 {
		t.Fatal("unexpected normalization", err)
	}
	r := Rule{Enabled: true, Inbox: true, Feishu: true}
	if !p.Accepts(r) {
		t.Fatal("configured routes rejected")
	}
	r.Email = true
	if p.Accepts(r) {
		t.Fatal("enabled without email destination")
	}
	for _, bad := range []Policy{{DigestSeconds: 59}, {DigestSeconds: 60, Users: []string{"0"}}, {DigestSeconds: 60, Wecom: Destination{Code: "wx", Kind: "WECOM_APP"}}, {DigestSeconds: 60, Email: Destination{Code: "mail", Kind: "FEISHU_APP", Targets: []string{"x"}}}} {
		if bad.Normalize() == nil {
			t.Fatal("accepted invalid policy")
		}
	}
}
