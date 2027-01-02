// Package smartclient invokes sparkved-helper's cached smart.probe RPC without
// coupling the privileged helper binary back to internal/helperclient.
package smartclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/smart"
)

// ProbeHostDevicesViaHelper calls sparkved-helper's cached smart.probe RPC.
// Direct local probing is used only if the helper socket is unavailable and SPARKVE_DIRECT_SMART=1.
func ProbeHostDevicesViaHelper(ctx context.Context) ([]smart.DiskHealth, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var disks []smart.DiskHealth
	err := helperclient.New("", 0).Call(ctx, helperproto.MethodSmartProbe, struct{}{}, &disks)
	if err == nil {
		return disks, nil
	}
	if errors.Is(err, helperclient.ErrHelperUnavailable) && os.Getenv("SPARKVE_DIRECT_SMART") == "1" {
		return smart.ProbeHostDevicesCached(ctx)
	}
	if strings.Contains(err.Error(), "NOT_CONFIGURED") || strings.Contains(err.Error(), "SMART_UNAVAILABLE") {
		return nil, fmt.Errorf("%w: %v", smart.ErrSmartUnavailable, err)
	}
	return nil, err
}
