package main

// SIP MESSAGE (RFC 3428).

import (
	"log"
	"strings"
	"time"
	"unicode"
)

const maxMessage = 1000 // байт: запрос должен укладываться в один UDP-пакет без фрагментации

var seenMsg = map[string]time.Time{} // защита от повторного вывода при ретрансляциях

func sendMessage(num, text string) {
	if len(text) > maxMessage {
		log.Printf("сообщение длиннее %d байт", maxMessage)
		return
	}
	target := num
	if !strings.HasPrefix(num, "sip:") {
		target = "sip:" + num + "@" + *domain
	}
	seq := new(int)
	request("MESSAGE", target, "<"+me()+">;tag="+token(), "<"+target+">", token(), seq, nil,
		[]string{"Content-Type: text/plain;charset=UTF-8"}, text, func(r *Msg) {
			switch c := r.Status(); {
			case c >= 300:
				log.Printf("сообщение для %s не доставлено: %s", num, clean(r.Start))
			case c == 202:
				log.Printf("сообщение для %s принято сервером (202)", num)
			case c >= 200:
				log.Printf("сообщение для %s доставлено", num)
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
	log.Printf("сообщение от %s: %s", clean(uri(m.Get("from"))), clean(m.Body))
}

// clean не даёт чужому тексту управлять терминалом.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
}
