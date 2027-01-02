// Package migrate — shell-free argv builders for Ceph RBD volume moves and virt-v2v imports (MIG-02 / MIG-04).
package migrate

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var validRBDToken = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

// ArgvCommand represents a validated shell-free command preview.
type ArgvCommand struct {
	Binary string   `json:"binary"`
	Args   []string `json:"args"`
}

// BuildRBDMoveCommand constructs a safe `rbd cp` command without shell interpolation.
func BuildRBDMoveCommand(srcPool, srcImage, dstPool, dstImage string) (ArgvCommand, error) {
	for _, tok := range []string{srcPool, srcImage, dstPool, dstImage} {
		if !validRBDToken.MatchString(tok) || strings.Contains(tok, "..") {
			return ArgvCommand{}, errors.New("invalid RBD pool or image identifier")
		}
	}
	return ArgvCommand{
		Binary: "rbd",
		Args:   []string{"cp", srcPool + "/" + srcImage, dstPool + "/" + dstImage},
	}, nil
}

// BuildVirtV2VCommand constructs a safe virt-v2v invocation rejecting plaintext tcp:// and unsafe tokens.
func BuildVirtV2VCommand(sourceURI, vmName, outStorage string) (ArgvCommand, error) {
	rawURI := strings.TrimSpace(sourceURI)
	u, err := url.Parse(rawURI)
	if err != nil || u.Host == "" {
		return ArgvCommand{}, errors.New("invalid source URI")
	}
	if u.Scheme != "vpx" && u.Scheme != "esx" && u.Scheme != "https" && u.Scheme != "qemu+tls" && u.Scheme != "qemu+ssh" {
		return ArgvCommand{}, errors.New("unsupported or insecure source URI scheme; plaintext tcp:// forbidden")
	}
	if u.User != nil {
		return ArgvCommand{}, errors.New("embedded credentials forbidden in source URI")
	}
	if !validRBDToken.MatchString(vmName) || strings.Contains(vmName, "..") {
		return ArgvCommand{}, errors.New("invalid VM name")
	}
	if !validRBDToken.MatchString(outStorage) || strings.Contains(outStorage, "..") {
		return ArgvCommand{}, errors.New("invalid target storage pool")
	}
	return ArgvCommand{
		Binary: "virt-v2v",
		Args:   []string{"-ic", rawURI, vmName, "-o", "libvirt", "-os", outStorage, "-of", "qcow2"},
	}, nil
}
