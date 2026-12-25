//go:build linux

package main

import (
	"encoding/binary"
	"net"
	"syscall"
	"time"
	"unsafe"
)

const (
	linuxTCPInfoOpt    = 11 // TCP_INFO
	linuxTCPInfoMinLen = 152
	linuxTCPInfoRTTOff = 68  // tcpi_rtt (us, uint32)
	linuxTCPInfoMinOff = 148 // tcpi_min_rtt (us, uint32)
)

// readTCPMinRTT reads Linux kernel TCP_INFO.tcpi_min_rtt (falling back to tcpi_rtt)
// directly from the established TCP socket to avoid userspace scheduling jitter.
func readTCPMinRTT(c net.Conn) (time.Duration, bool) {
	tc, ok := c.(*net.TCPConn)
	if !ok || tc == nil {
		return 0, false
	}
	raw, err := tc.SyscallConn()
	if err != nil {
		return 0, false
	}
	var buf [256]byte
	buflen := uint32(len(buf))
	var errno syscall.Errno
	ctrlErr := raw.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall6(
			syscall.SYS_GETSOCKOPT,
			fd,
			syscall.IPPROTO_TCP,
			linuxTCPInfoOpt,
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&buflen)),
			0,
		)
	})
	if ctrlErr != nil || errno != 0 || buflen < linuxTCPInfoMinLen {
		return 0, false
	}
	us := binary.LittleEndian.Uint32(buf[linuxTCPInfoMinOff : linuxTCPInfoMinOff+4])
	if us == 0 {
		us = binary.LittleEndian.Uint32(buf[linuxTCPInfoRTTOff : linuxTCPInfoRTTOff+4])
	}
	if us == 0 || us > 30_000_000 { // sanity check: <= 30s
		return 0, false
	}
	return time.Duration(us) * time.Microsecond, true
}
