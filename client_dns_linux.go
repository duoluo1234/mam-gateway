//go:build linux

package main

import (
	"encoding/binary"
	"net"
	"sync"
	"syscall"
	"unsafe"
)

var dnsSnifferOnce sync.Once

type sockFilter struct {
	Code uint16
	Jt   uint8
	Jf   uint8
	K    uint32
}

type sockFprog struct {
	Len    uint16
	Filter *sockFilter
}

func htons16(v uint16) uint16 {
	return (v << 8) | (v >> 8)
}

func attachIPv4Port53BPF(fd int) error {
	// Classic cBPF for L3 IPv4 packet (AF_PACKET + SOCK_DGRAM):
	// Pass only: (UDP && dst port 53) || (TCP && dst port 53 && SYN), truncate to 64 bytes.
	prog := []sockFilter{
		{0x30, 0, 0, 9},          // 0: ldb [9] (ip.proto)
		{0x15, 0, 4, 17},         // 1: jeq #17 (UDP) -> 2, else -> 6
		{0xb1, 0, 0, 0},          // 2: ldx 4*([0]&0xf) (IHL)
		{0x48, 0, 0, 2},          // 3: ldh [x + 2] (udp.dport)
		{0x15, 7, 8, 53},         // 4: jeq #53 -> 12 (accept), else -> 13 (drop)
		{0x06, 0, 0, 0},          // 5: unused pad
		{0x15, 0, 6, 6},          // 6: jeq #6 (TCP) -> 7, else -> 13 (drop)
		{0xb1, 0, 0, 0},          // 7: ldx 4*([0]&0xf)
		{0x48, 0, 0, 2},          // 8: ldh [x + 2] (tcp.dport)
		{0x15, 0, 3, 53},         // 9: jeq #53 -> 10, else -> 13 (drop)
		{0x50, 0, 0, 13},         // 10: ldb [x + 13] (tcp.flags)
		{0x45, 0, 1, 0x02},       // 11: jset #0x02 (SYN) -> 12 (accept), else -> 13 (drop)
		{0x06, 0, 0, 64},         // 12: ret #64
		{0x06, 0, 0, 0},          // 13: ret #0
	}
	fp := sockFprog{
		Len:    uint16(len(prog)),
		Filter: &prog[0],
	}
	_, _, errno := syscall.Syscall6(
		syscall.SYS_SETSOCKOPT,
		uintptr(fd),
		uintptr(syscall.SOL_SOCKET),
		uintptr(syscall.SO_ATTACH_FILTER),
		uintptr(unsafe.Pointer(&fp)),
		unsafe.Sizeof(fp),
		0,
	)
	if errno != 0 {
		return errno
	}
	_ = syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_RCVBUF, 2<<20)
	return nil
}

func attachIPv6Port53BPF(fd int) error {
	// Classic cBPF for L3 IPv6 packet (fixed 40-byte header):
	// Pass only: (UDP && dst port 53) || (TCP && dst port 53 && SYN), truncate to 80 bytes.
	prog := []sockFilter{
		{0x30, 0, 0, 6},    // 0: ldb [6] (ip6.nxt)
		{0x15, 0, 2, 17},   // 1: jeq #17 (UDP) -> 2, else -> 4
		{0x28, 0, 0, 42},   // 2: ldh [42] (udp.dport)
		{0x15, 5, 6, 53},   // 3: jeq #53 -> 9 (accept), else -> 10 (drop)
		{0x15, 0, 5, 6},    // 4: jeq #6 (TCP) -> 5, else -> 10 (drop)
		{0x28, 0, 0, 42},   // 5: ldh [42] (tcp.dport)
		{0x15, 0, 3, 53},   // 6: jeq #53 -> 7, else -> 10 (drop)
		{0x30, 0, 0, 53},   // 7: ldb [53] (tcp.flags)
		{0x45, 0, 1, 0x02}, // 8: jset #0x02 (SYN) -> 9 (accept), else -> 10 (drop)
		{0x06, 0, 0, 80},   // 9: ret #80
		{0x06, 0, 0, 0},    // 10: ret #0
	}
	fp := sockFprog{
		Len:    uint16(len(prog)),
		Filter: &prog[0],
	}
	_, _, errno := syscall.Syscall6(
		syscall.SYS_SETSOCKOPT,
		uintptr(fd),
		uintptr(syscall.SOL_SOCKET),
		uintptr(syscall.SO_ATTACH_FILTER),
		uintptr(unsafe.Pointer(&fp)),
		unsafe.Sizeof(fp),
		0,
	)
	if errno != 0 {
		return errno
	}
	_ = syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_RCVBUF, 2<<20)
	return nil
}

func startClientDNSSniffer() {
	dnsSnifferOnce.Do(func() {
		go runIPv4DNSSniffer()
		go runIPv6DNSSniffer()
	})
}

func runIPv4DNSSniffer() {
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM, int(htons16(syscall.ETH_P_IP)))
	if err != nil {
		return
	}
	defer syscall.Close(fd)
	if err := attachIPv4Port53BPF(fd); err != nil {
		return
	}

	buf := make([]byte, 128)
	for {
		n, from, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if err == syscall.EINTR {
				continue
			}
			return
		}
		ll, ok := from.(*syscall.SockaddrLinklayer)
		if !ok || ll.Pkttype != syscall.PACKET_HOST {
			continue
		}
		if n < 28 || (buf[0]>>4) != 4 {
			continue
		}
		ihl := int(buf[0]&0x0f) * 4
		if ihl < 20 || n < ihl+8 {
			continue
		}
		proto := buf[9]
		dport := binary.BigEndian.Uint16(buf[ihl+2 : ihl+4])
		if dport != 53 {
			continue
		}
		if proto == 17 {
			// UDP: verify DNS header QR bit == 0 (query)
			if n < ihl+12 {
				continue
			}
			flags := binary.BigEndian.Uint16(buf[ihl+10 : ihl+12])
			if (flags & 0x8000) != 0 {
				continue
			}
		} else if proto == 6 {
			// TCP: count once per incoming TCP/53 SYN connection
			if n < ihl+14 || (buf[ihl+13]&0x02) == 0 || (buf[ihl+13]&0x10) != 0 {
				continue
			}
		} else {
			continue
		}
		srcIP := net.IPv4(buf[12], buf[13], buf[14], buf[15]).String()
		recordClientDNSQueryFromIP(srcIP)
	}
}

func runIPv6DNSSniffer() {
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM, int(htons16(syscall.ETH_P_IPV6)))
	if err != nil {
		return
	}
	defer syscall.Close(fd)
	if err := attachIPv6Port53BPF(fd); err != nil {
		return
	}

	buf := make([]byte, 160)
	for {
		n, from, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if err == syscall.EINTR {
				continue
			}
			return
		}
		ll, ok := from.(*syscall.SockaddrLinklayer)
		if !ok || ll.Pkttype != syscall.PACKET_HOST {
			continue
		}
		if n < 48 || (buf[0]>>4) != 6 {
			continue
		}
		nxt := buf[6]
		dport := binary.BigEndian.Uint16(buf[42:44])
		if dport != 53 {
			continue
		}
		if nxt == 17 {
			if n < 52 {
				continue
			}
			flags := binary.BigEndian.Uint16(buf[50:52])
			if (flags & 0x8000) != 0 {
				continue
			}
		} else if nxt == 6 {
			if n < 54 || (buf[53]&0x02) == 0 || (buf[53]&0x10) != 0 {
				continue
			}
		} else {
			continue
		}
		ip := make(net.IP, 16)
		copy(ip, buf[8:24])
		recordClientDNSQueryFromIP(ip.String())
	}
}
