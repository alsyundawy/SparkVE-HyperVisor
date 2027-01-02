package agent

import "testing"

func TestParseCorosyncQuorumOutput(t *testing.T) {
	sample := `Quorum information
------------------
Ring ID:          1.12
Quorate:          Yes

Votequorum information
----------------------
Expected votes:   3
Total votes:      3
Quorum:           2
Nodes:            3
`
	q := ParseCorosyncQuorumOutput(sample)
	if !q.Available || !q.Quorate || q.Nodes != 3 || q.TotalVotes != 3 || q.ExpectedVotes != 3 || q.Quorum != 2 {
		t.Fatalf("unexpected quorum parsed: %+v", q)
	}
}

func TestParseCephStatusJSON(t *testing.T) {
	raw := []byte(`{"fsid":"abc","health":{"status":"HEALTH_OK"},"monmap":{"num_mons":3},"osdmap":{"num_osds":3,"num_up_osds":3,"num_in_osds":3},"pgmap":{"num_pgs":33,"bytes_total":322122547200,"bytes_used":1048576,"bytes_avail":322121498624}}`)
	st := ParseCephStatusJSON(raw, "2027-01-01T00:00:00Z")
	if !st.Available || st.Health != "HEALTH_OK" || st.Mons != 3 || st.OSDsUp != 3 || st.PGs != 33 {
		t.Fatalf("unexpected ceph status: %+v", st)
	}
}
