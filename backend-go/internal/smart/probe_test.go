package smart

import "testing"

func TestIsPhysicalBlockDevice(t *testing.T) {
	for _, good := range []string{"sda", "sdb", "nvme0n1", "nvme1n1p1", "vda"} {
		if !IsPhysicalBlockDevice(good) {
			t.Fatalf("expected %s to be accepted", good)
		}
	}
	for _, bad := range []string{"loop0", "ram1", "dm-0", "zram0", "sr0", "zd0", "../sda", "sda;id", ""} {
		if IsPhysicalBlockDevice(bad) {
			t.Fatalf("expected %s to be rejected", bad)
		}
	}
}
