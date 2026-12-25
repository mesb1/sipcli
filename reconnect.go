package main

// Redialling (-recall) and recovery after a connection loss (-reconn).

import (
	"flag"
	"log"
	"net"
	"regexp"
	"strconv"
	"time"
)

var (
	recall     = flag.Bool("recall", false, "redial if the call failed or was ended by anyone but you")
	reconn     = flag.Bool("reconn", false, "restore registration and the call after a connection loss")
	retryDelay = flag.Duration("retry-delay", 5*time.Second, "pause before a retry")
	retryMax   = flag.Int("retry-max", 0, "maximum consecutive retries (0 = unlimited)")
	rtpTimeout = flag.Duration("rtp-timeout", 20*time.Second, "with -reconn: treat the call as lost after this long without RTP")
)

type cause int

const (
	byUser cause = iota // hangup or quit by the user
	byPeer              // the peer hung up or rejected the call
	lost                // connection lost
)

var (
	redialTo   string
	redialAt   time.Time
	attempts   int
	registered bool
)

func scheduleRedial(to string) {
	if *retryMax > 0 && attempts >= *retryMax {
		log.Print("retry limit reached")
		return
	}
	attempts++
	redialTo, redialAt = to, time.Now().Add(*retryDelay)
	log.Printf("redialling %s in %s (attempt %d), type hangup to cancel", to, *retryDelay, attempts)
}

func checkConnection(now time.Time) {
	if *reconn && call != nil && call.up && call.media.Idle() > *rtpTimeout {
		terminate("RTP stream lost", lost)
	}
	if redialTo != "" && call == nil && now.After(redialAt) && (!*reg || registered) {
		dial(redialTo)
	}
}

func registrationLost() {
	registered = false
	if *reconn {
		regNext = time.Now().Add(*retryDelay)
	}
}

var (
	receivedRe = regexp.MustCompile(`;received=([0-9.]+)`)
	rportRe    = regexp.MustCompile(`;rport=(\d+)`)
)

// registrationOK detects an address change (received/rport) and re-registers.
func registrationOK(r *Msg) {
	registered = true
	if !*reconn {
		return
	}
	ip, port, err := net.SplitHostPort(contactAddr)
	if err != nil {
		return
	}
	if s := receivedRe.FindStringSubmatch(r.Get("via")); s != nil {
		ip = s[1]
	}
	if s := rportRe.FindStringSubmatch(r.Get("via")); s != nil {
		port = s[1]
	}
	if a := net.JoinHostPort(ip, port); a != contactAddr {
		contactAddr, regNext = a, time.Now().Add(time.Second)
		log.Print("new address: ", a)
	}
}

// refreshAddr runs before REGISTER: the local IP may have changed.
func refreshAddr() time.Duration {
	if !*reconn {
		return 2 * time.Minute
	}
	if ip := localIP(); *stunSrv == "" && !registered && (!ip.IsLoopback() || srvAddr.IP.IsLoopback()) {
		contactAddr = net.JoinHostPort(ip.String(), strconv.Itoa(conn.LocalAddr().(*net.UDPAddr).Port))
	}
	return 30 * time.Second // refresh more often to notice a loss sooner
}
