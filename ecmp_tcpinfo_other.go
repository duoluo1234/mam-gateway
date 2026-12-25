//go:build !linux

package main

import (
	"net"
	"time"
)

func readTCPMinRTT(c net.Conn) (time.Duration, bool) {
	return 0, false
}
