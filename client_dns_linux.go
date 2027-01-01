//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	dnsSnifferOnce   sync.Once
	dnsSnifferWakeCh = make(chan struct{}, 1)
)

func notifyDNSSnifferPowerState() {
	select {
	case dnsSnifferWakeCh <- struct{}{}:
	default:
	}
}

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

func attachPort53DualStackBPF(fd int) error {
	// Classic cBPF for L3 IPv4/IPv6 packets on AF_PACKET + SOCK_DGRAM + ETH_P_ALL:
	// Pass only: IPv4/IPv6 && ((UDP && (dport == 53 || sport == 53)) || (TCP && dport == 53 && SYN)).
	// Using ETH_P_ALL is required so Linux delivers PACKET_OUTGOING DNS responses in addition to PACKET_HOST queries.
	prog := []sockFilter{
		{0x30, 0, 0, 0},      // 0: ldb [0] (ip version & ihl)
		{0x54, 0, 0, 0xf0},   // 1: and #0xf0
		{0x15, 0, 13, 0x40},  // 2: jeq #0x40 (IPv4) -> 3, else -> 16 (IPv6 check)

		// IPv4 branch (3..15)
		{0x30, 0, 0, 9},      // 3: ldb [9] (ip.proto)
		{0x15, 0, 5, 17},     // 4: jeq #17 (UDP) -> 5, else -> 10 (TCP check)
		{0xb1, 0, 0, 0},      // 5: ldx 4*([0]&0xf) (IHL)
		{0x48, 0, 0, 2},      // 6: ldh [x + 2] (udp.dport)
		{0x15, 20, 0, 53},    // 7: jeq #53 -> 28 (accept), else -> 8
		{0x48, 0, 0, 0},      // 8: ldh [x + 0] (udp.sport)
		{0x15, 18, 19, 53},   // 9: jeq #53 -> 28 (accept), else -> 29 (drop)
		{0x15, 0, 18, 6},     // 10: jeq #6 (TCP) -> 11, else -> 29 (drop)
		{0xb1, 0, 0, 0},      // 11: ldx 4*([0]&0xf)
		{0x48, 0, 0, 2},      // 12: ldh [x + 2] (tcp.dport)
		{0x15, 0, 15, 53},    // 13: jeq #53 -> 14, else -> 29 (drop)
		{0x50, 0, 0, 13},     // 14: ldb [x + 13] (tcp.flags)
		{0x45, 12, 13, 0x02}, // 15: jset #0x02 (SYN) -> 28 (accept), else -> 29 (drop)

		// IPv6 branch (16..27)
		{0x15, 0, 12, 0x60},  // 16: jeq #0x60 (IPv6) -> 17, else -> 29 (drop)
		{0x30, 0, 0, 6},      // 17: ldb [6] (ip6.nxt)
		{0x15, 0, 4, 17},     // 18: jeq #17 (UDP) -> 19, else -> 23 (TCP check)
		{0x28, 0, 0, 42},     // 19: ldh [42] (udp.dport)
		{0x15, 7, 0, 53},     // 20: jeq #53 -> 28 (accept), else -> 21
		{0x28, 0, 0, 40},     // 21: ldh [40] (udp.sport)
		{0x15, 5, 6, 53},     // 22: jeq #53 -> 28 (accept), else -> 29 (drop)
		{0x15, 0, 5, 6},      // 23: jeq #6 (TCP) -> 24, else -> 29 (drop)
		{0x28, 0, 0, 42},     // 24: ldh [42] (tcp.dport)
		{0x15, 0, 3, 53},     // 25: jeq #53 -> 26, else -> 29 (drop)
		{0x30, 0, 0, 53},     // 26: ldb [53] (tcp.flags)
		{0x45, 0, 1, 0x02},   // 27: jset #0x02 (SYN) -> 28 (accept), else -> 29 (drop)

		// Verdicts (28..29)
		{0x06, 0, 0, 4096},   // 28: ret #4096 (cover large EDNS0 UDP answers)
		{0x06, 0, 0, 0},      // 29: ret #0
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
	_ = syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4<<20)
	return nil
}

func startClientDNSSniffer() {
	dnsSnifferOnce.Do(func() {
		go runDualStackDNSSniffer()
	})
}

func runDualStackDNSSniffer() {
	buf := make([]byte, 4096)
	var lastEnobufsLog time.Time
	for {
		if !isDNSQueryLogEnabled() {
			setDNSQueryLogSnifferStatus("paused", "")
			<-dnsSnifferWakeCh
			continue
		}

		fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM, int(htons16(syscall.ETH_P_ALL)))
		if err != nil {
			msg := fmt.Sprintf("AF_PACKET 初始化失败（请检查 CAP_NET_RAW 权限）: %v", err)
			log.Printf("[dns-sniffer] %s", msg)
			setDNSQueryLogSnifferStatus("failed", msg)
			<-dnsSnifferWakeCh
			continue
		}
		if err := attachPort53DualStackBPF(fd); err != nil {
			_ = syscall.Close(fd)
			msg := fmt.Sprintf("cBPF 过滤器挂载失败: %v", err)
			log.Printf("[dns-sniffer] %s", msg)
			setDNSQueryLogSnifferStatus("failed", msg)
			<-dnsSnifferWakeCh
			continue
		}
		// 1s read timeout so toggling capture off closes the AF_PACKET socket cleanly without racing Close(fd)
		_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 1})
		setDNSQueryLogSnifferStatus("running", "")

		failed := false
		for isDNSQueryLogEnabled() {
			n, from, err := syscall.Recvfrom(fd, buf, 0)
			if err != nil {
				if err == syscall.EINTR || err == syscall.EAGAIN || err == syscall.EWOULDBLOCK {
					continue
				}
				if err == syscall.ENOBUFS {
					// Transient kernel ring overflow under burst traffic: log rate-limited and keep sniffing
					if time.Since(lastEnobufsLog) > 30*time.Second {
						log.Printf("[dns-sniffer] AF_PACKET 接收缓冲短暂溢出 (ENOBUFS)，已继续抓包")
						lastEnobufsLog = time.Now()
					}
					continue
				}
				msg := fmt.Sprintf("AF_PACKET 读取异常中断: %v", err)
				log.Printf("[dns-sniffer] %s", msg)
				setDNSQueryLogSnifferStatus("failed", msg)
				failed = true
				break
			}
			ll, ok := from.(*syscall.SockaddrLinklayer)
			if !ok || n < 28 {
				continue
			}
			ver := buf[0] >> 4
			if ver == 4 {
				ihl := int(buf[0]&0x0f) * 4
				if ihl < 20 || n < ihl+8 {
					continue
				}
				proto := buf[9]
				sport := binary.BigEndian.Uint16(buf[ihl : ihl+2])
				dport := binary.BigEndian.Uint16(buf[ihl+2 : ihl+4])
				if proto == 17 {
					if n < ihl+20 {
						continue
					}
					flags := binary.BigEndian.Uint16(buf[ihl+10 : ihl+12])
					if ll.Pkttype == syscall.PACKET_HOST && dport == 53 && (flags&0x8000) == 0 {
						srcIP := net.IPv4(buf[12], buf[13], buf[14], buf[15]).String()
						if recordDNSQueryPacket(srcIP, sport, buf[ihl+8:n]) {
							recordClientDNSQueryFromIP(srcIP)
						}
					} else if ll.Pkttype == syscall.PACKET_OUTGOING && sport == 53 && (flags&0x8000) != 0 {
						dstIP := net.IPv4(buf[16], buf[17], buf[18], buf[19]).String()
						recordDNSResponsePacket(dstIP, dport, buf[ihl+8:n])
					}
				} else if proto == 6 {
					if ll.Pkttype != syscall.PACKET_HOST || dport != 53 {
						continue
					}
					if n < ihl+14 || (buf[ihl+13]&0x02) == 0 || (buf[ihl+13]&0x10) != 0 {
						continue
					}
					srcIP := net.IPv4(buf[12], buf[13], buf[14], buf[15]).String()
					recordClientDNSQueryFromIP(srcIP)
				}
			} else if ver == 6 {
				if n < 48 {
					continue
				}
				nxt := buf[6]
				sport := binary.BigEndian.Uint16(buf[40:42])
				dport := binary.BigEndian.Uint16(buf[42:44])
				if nxt == 17 {
					if n < 60 {
						continue
					}
					flags := binary.BigEndian.Uint16(buf[50:52])
					if ll.Pkttype == syscall.PACKET_HOST && dport == 53 && (flags&0x8000) == 0 {
						ip := make(net.IP, 16)
						copy(ip, buf[8:24])
						srcIP := ip.String()
						if recordDNSQueryPacket(srcIP, sport, buf[48:n]) {
							recordClientDNSQueryFromIP(srcIP)
						}
					} else if ll.Pkttype == syscall.PACKET_OUTGOING && sport == 53 && (flags&0x8000) != 0 {
						ip := make(net.IP, 16)
						copy(ip, buf[24:40])
						dstIP := ip.String()
						recordDNSResponsePacket(dstIP, dport, buf[48:n])
					}
				} else if nxt == 6 {
					if ll.Pkttype != syscall.PACKET_HOST || dport != 53 {
						continue
					}
					if n < 54 || (buf[53]&0x02) == 0 || (buf[53]&0x10) != 0 {
						continue
					}
					ip := make(net.IP, 16)
					copy(ip, buf[8:24])
					recordClientDNSQueryFromIP(ip.String())
				}
			}
		}
		_ = syscall.Close(fd)
		if failed {
			// Wait for toggle signal so user can revive sniffer without restarting mam-panel
			<-dnsSnifferWakeCh
		}
	}
}
