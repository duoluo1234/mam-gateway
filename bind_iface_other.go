//go:build !linux

package main

import "syscall"

func bindSocketToIface(iface string) func(network, address string, c syscall.RawConn) error {
	return nil
}
