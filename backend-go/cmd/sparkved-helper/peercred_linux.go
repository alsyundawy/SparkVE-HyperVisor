//go:build linux

// Package main implements the sparkved-helper privileged Unix-socket RPC daemon.
package main

import (
	"errors"
	"fmt"
	"net"
	"syscall"
)

func verifyPeerCred(conn net.Conn, allowedUIDs map[uint32]bool) (uint32, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errors.New("connection is not a unix domain socket")
	}
	rawConn, err := uc.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("acquire raw socket: %w", err)
	}
	var (
		cred    *syscall.Ucred
		credErr error
	)
	if err := rawConn.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return 0, fmt.Errorf("inspect socket control: %w", err)
	}
	if credErr != nil {
		return 0, fmt.Errorf("SO_PEERCRED failed: %w", credErr)
	}
	if cred == nil {
		return 0, errors.New("SO_PEERCRED returned nil credential")
	}
	if !allowedUIDs[cred.Uid] {
		return cred.Uid, fmt.Errorf("unauthorized peer uid %d", cred.Uid)
	}
	return cred.Uid, nil
}
