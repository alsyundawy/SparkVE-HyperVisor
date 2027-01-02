//go:build !linux

// Package main implements the sparkved-helper privileged Unix-socket RPC daemon.
package main

import (
	"errors"
	"net"
)

func verifyPeerCred(_ net.Conn, _ map[uint32]bool) (uint32, error) {
	return 0, errors.New("SO_PEERCRED peer verification is only supported on Linux")
}
