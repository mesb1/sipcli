package main

// Binding to a particular local address (-local-ip).

import (
	"flag"
	"log"
	"net"
)

var localAddr = flag.String("local-ip", "", "local IPv4 address for SIP, RTP and STUN (default: chosen by the OS)")

// bindIP is nil when -local-ip is not set, which means all interfaces.
var bindIP net.IP

func parseLocalIP() {
	if *localAddr == "" {
		return
	}
	if bindIP = net.ParseIP(*localAddr).To4(); bindIP == nil || bindIP.IsUnspecified() {
		log.Fatal("invalid -local-ip: ", *localAddr)
	}
}
