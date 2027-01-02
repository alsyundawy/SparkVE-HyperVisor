// Package smart parses smartctl JSON output and validates SAN (NFS, iSCSI, NVMe-oF) target URIs.
package smart

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

// DiskHealth summarizes parsed smartctl -j health metrics (never fabricated).
type DiskHealth struct {
	Device         string `json:"device"`
	Model          string `json:"model"`
	Healthy        bool   `json:"healthy"`
	TemperatureC   *int   `json:"temperatureC,omitempty"`
	PowerOnHours   *int64 `json:"powerOnHours,omitempty"`
	PercentageUsed *int   `json:"percentageUsed,omitempty"`
	MediaErrors    *int64 `json:"mediaErrors,omitempty"`
}

// ParseSmartctlJSON parses output of `smartctl -j -a <dev>`.
func ParseSmartctlJSON(raw []byte) (DiskHealth, error) {
	if len(raw) == 0 || len(raw) > 2*1024*1024 {
		return DiskHealth{}, errors.New("invalid smartctl json size")
	}
	var doc struct {
		Device struct {
			Name string `json:"name"`
		} `json:"device"`
		ModelName   string `json:"model_name"`
		SmartStatus struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		Temperature struct {
			Current *int `json:"current"`
		} `json:"temperature"`
		PowerOnTime struct {
			Hours *int64 `json:"hours"`
		} `json:"power_on_time"`
		NVMeLog struct {
			PercentageUsed *int   `json:"percentage_used"`
			MediaErrors    *int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return DiskHealth{}, errors.New("malformed smartctl json")
	}
	return DiskHealth{
		Device:         doc.Device.Name,
		Model:          doc.ModelName,
		Healthy:        doc.SmartStatus.Passed,
		TemperatureC:   doc.Temperature.Current,
		PowerOnHours:   doc.PowerOnTime.Hours,
		PercentageUsed: doc.NVMeLog.PercentageUsed,
		MediaErrors:    doc.NVMeLog.MediaErrors,
	}, nil
}

// SANTarget represents a validated NFS, iSCSI, or NVMe-oF storage target definition.
type SANTarget struct {
	Protocol  string `json:"protocol"`
	Endpoint  string `json:"endpoint"`
	Multipath bool   `json:"multipath"`
}

// ValidateSANTarget checks protocol-specific syntax without executing mount or discovery commands.
func ValidateSANTarget(t SANTarget) error {
	proto := strings.ToLower(strings.TrimSpace(t.Protocol))
	ep := strings.TrimSpace(t.Endpoint)
	if ep == "" || strings.ContainsAny(ep, "\r\n\x00 ") {
		return errors.New("invalid san endpoint")
	}
	switch proto {
	case "nfs":
		if !strings.Contains(ep, ":/") || strings.Contains(ep, "..") {
			return errors.New("nfs endpoint must match host:/export without traversal")
		}
		return nil
	case "iscsi":
		if !strings.HasPrefix(ep, "iqn.") && !strings.HasPrefix(ep, "eui.") {
			return errors.New("iscsi target must use iqn or eui prefix")
		}
		return nil
	case "nvme-of", "nvmeof":
		u, err := url.Parse(ep)
		if err != nil || (u.Scheme != "nvme+tcp" && u.Scheme != "nvme+rdma") || u.Hostname() == "" || u.User != nil {
			return errors.New("nvme-of endpoint must use nvme+tcp:// or nvme+rdma:// without userinfo")
		}
		return nil
	default:
		return errors.New("unsupported san protocol; expected nfs, iscsi, or nvme-of")
	}
}
