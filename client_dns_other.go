//go:build !linux

package main

func startClientDNSSniffer() {
	setDNSQueryLogSnifferStatus("unsupported", "当前非 Linux 环境，不支持 AF_PACKET 旁路抓包")
}

func notifyDNSSnifferPowerState() {}
