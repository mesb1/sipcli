package main

// Автодозвон (-recall) и восстановление после потери связи (-reconn).

import (
	"flag"
	"log"
	"net"
	"regexp"
	"strconv"
	"time"
)

var (
	recall     = flag.Bool("recall", false, "перезванивать, если звонок не состоялся или прерван не вами")
	reconn     = flag.Bool("reconn", false, "восстанавливать регистрацию и звонок после потери связи")
	retryDelay = flag.Duration("retry-delay", 5*time.Second, "пауза перед повтором")
	retryMax   = flag.Int("retry-max", 0, "максимум повторов подряд (0 = без ограничения)")
	rtpTimeout = flag.Duration("rtp-timeout", 20*time.Second, "с -reconn: считать связь потерянной без RTP дольше этого")
)

type cause int

const (
	byUser cause = iota // отбой или выход по команде
	byPeer              // собеседник положил трубку или отклонил вызов
	lost                // потеря связи
)

var (
	redialTo   string
	redialAt   time.Time
	attempts   int
	registered bool
)

func scheduleRedial(to string) {
	if *retryMax > 0 && attempts >= *retryMax {
		log.Print("лимит повторов исчерпан")
		return
	}
	attempts++
	redialTo, redialAt = to, time.Now().Add(*retryDelay)
	log.Printf("повторный звонок %s через %s (попытка %d), отмена: hangup", to, *retryDelay, attempts)
}

func checkConnection(now time.Time) {
	if *reconn && call != nil && call.up && call.media.Idle() > *rtpTimeout {
		terminate("пропал поток RTP", lost)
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

// registrationOK замечает смену нашего адреса (по received/rport) и перерегистрируется.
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
		log.Print("новый адрес: ", a)
	}
}

// refreshAddr вызывается перед REGISTER: локальный IP мог измениться.
func refreshAddr() time.Duration {
	if !*reconn {
		return 2 * time.Minute
	}
	if ip := localIP(); *stunSrv == "" && !registered && (!ip.IsLoopback() || srvAddr.IP.IsLoopback()) {
		contactAddr = net.JoinHostPort(ip.String(), strconv.Itoa(conn.LocalAddr().(*net.UDPAddr).Port))
	}
	return 30 * time.Second // чаще обновляемся, чтобы быстрее заметить обрыв
}
