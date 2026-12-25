package main

// SIP MESSAGE (RFC 3428).

import (
	"log"
	"strings"
	"time"
	"unicode"
)

const maxMessage = 1000 // bytes: the request must fit in one UDP packet without fragmentation

var seenMsg = map[string]time.Time{} // avoids printing retransmissions twice

// done (may be nil) receives the delivery result.
func sendMessage(num, text string, done func(ok bool)) {
	if len(text) > maxMessage {
		log.Printf("message is longer than %d bytes", maxMessage)
		if done != nil {
			done(false)
		}
		return
	}
	target := num
	if !strings.HasPrefix(num, "sip:") {
		target = "sip:" + num + "@" + *domain
	}
	seq := new(int)
	request("MESSAGE", target, "<"+me()+">;tag="+token(), "<"+target+">", token(), seq, nil,
		[]string{"Content-Type: text/plain;charset=UTF-8"}, text, func(r *Msg) {
			if done != nil && r.Status() >= 200 {
				done(r.Status() < 300)
			}
			switch c := r.Status(); {
			case c >= 300:
				log.Printf("message to %s not delivered: %s", num, clean(r.Start))
			case c == 202:
				log.Printf("message to %s accepted by the server (202)", num)
			case c >= 200:
				log.Printf("message to %s delivered", num)
			}
		})
}

func gotMessage(m *Msg) {
	ct := strings.ToLower(m.Get("content-type"))
	if ct != "" && !strings.HasPrefix(ct, "text/") {
		reply(m, 415, "Unsupported Media Type", token(), "")
		return
	}
	reply(m, 200, "OK", token(), "")
	key := m.Get("call-id") + " " + m.Get("cseq")
	if _, ok := seenMsg[key]; ok {
		return
	}
	seenMsg[key] = time.Now()
	log.Printf("message from %s: %s", clean(uri(m.Get("from"))), clean(m.Body))
}

// clean keeps remote text from controlling the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
}
