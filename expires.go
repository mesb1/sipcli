package main

// Registration lifetime: -expires, the value granted by the server, 423 Interval Too Brief.

import (
	"flag"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var expiresSec = flag.Int("expires", 300, "registration lifetime in seconds")

var expiresRe = regexp.MustCompile(`(?i);\s*expires=(\d+)`)

// granted returns the lifetime the server gave to our contact.
func granted(r *Msg, asked int) int {
	for _, h := range r.H["contact"] {
		for _, c := range strings.Split(h, ",") {
			if strings.Contains(c, contactAddr) {
				if s := expiresRe.FindStringSubmatch(c); s != nil {
					n, _ := strconv.Atoi(s[1])
					return n
				}
			}
		}
	}
	if n, err := strconv.Atoi(r.Get("expires")); err == nil {
		return n
	}
	return asked
}

// scheduleRefresh plans the next REGISTER at half of the granted lifetime.
func scheduleRefresh(seconds int) {
	d := time.Duration(max(seconds/2, 5)) * time.Second
	if *reconn {
		d = min(d, 30*time.Second)
	}
	regNext = time.Now().Add(d)
}

// tooBrief handles 423: raise -expires to Min-Expires and retry.
func tooBrief(r *Msg) bool {
	n, err := strconv.Atoi(r.Get("min-expires"))
	if r.Status() != 423 || err != nil || n <= *expiresSec {
		return false
	}
	log.Printf("registration: server requires expires of at least %d", n)
	*expiresSec, regNext = n, time.Now()
	return true
}
