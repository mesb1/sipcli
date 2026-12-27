package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	mrand "math/rand"
	"net"
	"time"
)

// stun sends a Binding Request on the socket that will be used afterwards.
// Call it before the read loop starts.
func stun(c *net.UDPConn, server string) (*net.UDPAddr, error) {
	srv, err := net.ResolveUDPAddr("udp4", server)
	if err != nil {
		return nil, err
	}
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req, 1)
	binary.BigEndian.PutUint32(req[4:], 0x2112A442)
	rand.Read(req[8:])
	defer c.SetReadDeadline(time.Time{})
	buf := make([]byte, 1500)
	for try := 0; try < 3; try++ {
		if _, err := c.WriteToUDP(req, srv); err != nil {
			return nil, err
		}
		c.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
		for {
			n, _, err := c.ReadFromUDP(buf)
			if err != nil {
				break
			}
			if n < 20 || binary.BigEndian.Uint16(buf) != 0x0101 || !bytes.Equal(buf[8:20], req[8:]) {
				continue
			}
			for i := 20; i+4 <= n; {
				t, l := binary.BigEndian.Uint16(buf[i:]), int(binary.BigEndian.Uint16(buf[i+2:]))
				v := buf[i+4 : min(i+4+l, n)]
				if (t == 0x0020 || t == 0x0001) && len(v) >= 8 && v[1] == 1 {
					port := binary.BigEndian.Uint16(v[2:])
					ip := append(net.IP{}, v[4:8]...)
					if t == 0x0020 { // XOR-MAPPED-ADDRESS
						port ^= 0x2112
						for j := range ip {
							ip[j] ^= req[4+j]
						}
					}
					return &net.UDPAddr{IP: ip, Port: int(port)}, nil
				}
				i += 4 + (l+3)&^3
			}
		}
	}
	return nil, fmt.Errorf("STUN %s did not respond", server)
}

// listenRTP binds a free even port from the range.
func listenRTP(lo, hi int) (*net.UDPConn, error) {
	first := (lo + 1) &^ 1
	if first > hi {
		return nil, fmt.Errorf("no even ports in range %d-%d", lo, hi)
	}
	count := (hi-first)/2 + 1
	start := mrand.Intn(count)
	for i := 0; i < count; i++ {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP, Port: first + (start+i)%count*2})
		if err == nil {
			return c, nil
		}
	}
	return nil, fmt.Errorf("cannot bind any port in %d-%d (busy, or -local-ip is gone)", lo, hi)
}
