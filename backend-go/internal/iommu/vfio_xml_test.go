package iommu

import (
	"strings"
	"testing"
)

func TestBuildVFIOHostdevXML(t *testing.T) {
	out, err := BuildVFIOHostdevXML("0000:03:00.1", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `domain="0x0000"`) || !strings.Contains(out, `bus="0x03"`) || !strings.Contains(out, `slot="0x00"`) || !strings.Contains(out, `function="0x1"`) || !strings.Contains(out, `bar="off"`) {
		t.Fatalf("unexpected vfio xml:\n%s", out)
	}
	if _, err := BuildVFIOHostdevXML("0000:03:00.1;id", false); err == nil {
		t.Fatal("expected invalid BDF rejection")
	}
}
