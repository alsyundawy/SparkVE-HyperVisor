package lxc

import "testing"

func TestParseLXCLSFancy(t *testing.T) {
	sample := "NAME    STATE   IPV4       MEMORY\napp-01  RUNNING 192.0.2.5  512MB\ndb-01   STOPPED -          -\n"
	got := ParseLXCLSFancy([]byte(sample))
	if len(got) != 2 || got[0].Name != "app-01" || got[0].State != "RUNNING" || got[1].IPv4 != "" {
		t.Fatalf("unexpected parsed LXC list: %+v", got)
	}
}
