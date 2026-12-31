package main

import "testing"

func TestCheckPanelVersionGuard(t *testing.T) {
	cases := []struct {
		current, newVer, target string
		allow, wantErr          bool
	}{
		{"v1.8.9", "v1.8.10", "v1.8.10", false, false},
		{"v1.8.10", "v1.8.10", "v1.8.10", false, false},
		{"v1.8.10", "v1.8.9", "v1.8.9", false, true}, // replayed old signed pkg
		{"v1.8.10", "v1.8.9", "v1.8.9", true, false}, // explicit downgrade
		{"v1.8.9", "v1.8.8", "v1.8.10", false, true}, // tag/binary mismatch
		{"v1.8.10", "v1.8.9", "", false, true},       // upload downgrade
		{"dev", "v1.8.10", "v1.8.10", false, false},  // dev build can upgrade
	}
	for _, c := range cases {
		err := checkPanelVersionGuard(c.current, c.newVer, c.target, c.allow)
		if (err != nil) != c.wantErr {
			t.Errorf("guard(%s,%s,%s,%v) err=%v wantErr=%v", c.current, c.newVer, c.target, c.allow, err, c.wantErr)
		}
	}
}

func TestReleaseTagFromURL(t *testing.T) {
	u := "https://github.com/duoluo1234/mam-gateway/releases/download/v1.8.10/mam-gateway-v1.8.10-linux-amd64.tar.gz"
	if got := releaseTagFromURL(u); got != "v1.8.10" {
		t.Fatalf("got %q", got)
	}
	if got := releaseTagFromURL("https://example.com/x.tar.gz"); got != "" {
		t.Fatalf("got %q", got)
	}
}
