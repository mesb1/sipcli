package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	server  = flag.String("server", "", "SIP server host[:port]")
	user    = flag.String("user", "", "extension/login")
	authU   = flag.String("auth-user", "", "authentication login, if different")
	pass    = flag.String("password", "", "password (prefer the SIP_PASS variable)")
	domain  = flag.String("domain", "", "SIP domain (default: server host)")
	port    = flag.Int("sip-port", 0, "local SIP port (0 = any)")
	stunSrv = flag.String("stun", "", "STUN server host:port")
	ports   = flag.String("rtp-ports", "10000-10100", "RTP port range")
	prefs   = flag.String("codecs", "g722,pcma,pcmu", "codecs in order of priority")
	reg     = flag.Bool("register", true, "register with the server")
	callTo  = flag.String("call", "", "call a number or sip:user@host right after start")
	autoAns = flag.Bool("auto-answer", false, "answer incoming calls automatically")
	virtual = flag.Bool("virtual-device", false, "act as a sound card (SIP Speaker / SIP Mic)")
	mic     = flag.String("mic", "", "PulseAudio source (without -virtual-device)")
	speaker = flag.String("speaker", "", "PulseAudio sink (without -virtual-device)")
	radio   = flag.String("radio", "", "internet radio URL sent into the call instead of the microphone (needs ffmpeg)")
)

type Call struct {
	id, local, remote, target string // Call-ID, local and remote From/To, Contact
	routes                    []string
	cseq                      int
	out, up                   bool
	invite                    *Msg   // incoming INVITE
	branch                    string // outgoing INVITE
	ack, ok                   []byte // our ACK / our 200 OK
	okSent, okNext            time.Time
	media                     *Media
	codec                     Codec
	sdp                       string
	cancelled                 bool
	dialed                    string // dialed string, for redial
}

type tx struct {
	data         []byte
	next, expire time.Time
	wait         time.Duration
	on           func(*Msg)
}

var (
	conn        *net.UDPConn
	srvAddr     *net.UDPAddr
	contactAddr string
	call        *Call
	txs         = map[string]*tx{}
	enabled     []Codec
	rtpLo       int
	rtpHi       int
	regID       = token()
	regTag      = token()
	regSeq      int
	regNext     time.Time
)

func send(b []byte) {
	if _, err := conn.WriteToUDP(b, srvAddr); err != nil {
		log.Print("send: ", err)
	}
}

func me() string { return "sip:" + *user + "@" + *domain }

// request sends a request with retransmissions and handles 401/407.
func request(method, ruri, from, to, id string, seq *int, routes []string, extra []string, body string, on func(*Msg)) string {
	*seq++
	branch := "z9hG4bK" + token()
	h := []string{
		"Via: SIP/2.0/UDP " + contactAddr + ";rport;branch=" + branch,
		"Max-Forwards: 70", "From: " + from, "To: " + to, "Call-ID: " + id,
		fmt.Sprintf("CSeq: %d %s", *seq, method),
	}
	if method != "MESSAGE" {
		h = append(h, "Contact: <sip:"+*user+"@"+contactAddr+">")
	}
	for _, r := range routes {
		h = append(h, "Route: "+r)
	}
	data := build(method+" "+ruri+" SIP/2.0", append(h, extra...), body)
	t := &tx{data: data, wait: 500 * time.Millisecond, expire: time.Now().Add(32 * time.Second)}
	t.next = time.Now().Add(t.wait)
	t.on = func(r *Msg) {
		code := r.Status()
		if method == "INVITE" && code >= 300 {
			send(build("ACK "+ruri+" SIP/2.0", []string{h[0], h[1], h[2], "To: " + r.Get("to"), h[4], fmt.Sprintf("CSeq: %d ACK", *seq)}, ""))
		}
		if (code == 401 || code == 407) && !authorized(extra) {
			ch, name := r.Get("www-authenticate"), "Authorization: "
			if code == 407 {
				ch, name = r.Get("proxy-authenticate"), "Proxy-Authorization: "
			}
			u := *authU
			if u == "" {
				u = *user
			}
			auth, err := digest(ch, u, *pass, method, ruri)
			if err == nil {
				b := request(method, ruri, from, to, id, seq, routes, append(append([]string{}, extra...), name+auth), body, on)
				if method == "INVITE" && call != nil && call.id == id {
					call.branch = b
				}
				return
			}
			log.Print(err)
		}
		on(r)
	}
	txs[branch+method] = t
	send(data)
	return branch
}

func authorized(h []string) bool {
	for _, x := range h {
		if strings.Contains(x, "Authorization: ") {
			return true
		}
	}
	return false
}

func register(expires int) {
	regNext = time.Now().Add(refreshAddr())
	seq := new(int)
	*seq = regSeq
	regSeq += 2 // the second number is for the authenticated retry
	request("REGISTER", "sip:"+*domain, "<"+me()+">;tag="+regTag, "<"+me()+">", regID, seq, nil,
		[]string{"Expires: " + strconv.Itoa(expires)}, "", func(r *Msg) {
			if c := r.Status(); c == 200 {
				got := expires
				if expires > 0 {
					got = granted(r, expires)
					scheduleRefresh(got)
				}
				log.Printf("registration: OK (expires=%d)", got)
				if expires > 0 {
					registrationOK(r)
					startup()
				}
			} else if c >= 300 && !(expires > 0 && tooBrief(r)) {
				log.Print("registration: ", r.Start)
				registrationLost()
				if *exitAfter && !*reconn && !started {
					started, msgFailed = true, true
				}
			}
		})
}

func newMedia() (*Media, *net.UDPAddr, error) {
	c, err := listenRTP(rtpLo, rtpHi)
	if err != nil {
		return nil, nil, err
	}
	a := &net.UDPAddr{IP: localIP(), Port: c.LocalAddr().(*net.UDPAddr).Port}
	if *stunSrv != "" {
		if p, err := stun(c, *stunSrv); err == nil {
			a = p
		} else {
			log.Print(err)
		}
	}
	return &Media{conn: c, done: make(chan struct{})}, a, nil
}

func localIP() net.IP {
	if bindIP != nil {
		return bindIP
	}
	c, err := net.DialUDP("udp4", nil, srvAddr)
	if err != nil {
		return net.IPv4(127, 0, 0, 1)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP
}

func makeSDP(a *net.UDPAddr, list []Codec) string {
	var pts, maps string
	for _, c := range list {
		pts += " " + strconv.Itoa(int(c.PT))
		maps += fmt.Sprintf("a=rtpmap:%d %s/8000\r\n", c.PT, c.Name)
	}
	return fmt.Sprintf("v=0\r\no=- %d 1 IN IP4 %s\r\ns=sipcli\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP%s\r\n%sa=ptime:20\r\na=sendrecv\r\n",
		time.Now().Unix(), a.IP, a.IP, a.Port, pts, maps)
}

// readSDP returns the peer address and the first common codec in our order.
func readSDP(s string) (*net.UDPAddr, Codec, error) {
	var ip string
	var p int
	offered := map[string]bool{}
	audio := false
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) == 0:
		case strings.HasPrefix(l, "m="):
			audio = f[0] == "m=audio" && len(f) > 3 && p == 0
			if audio {
				p, _ = strconv.Atoi(f[1])
				for _, x := range f[3:] {
					offered[x] = true
				}
			}
		case f[0] == "c=IN" && len(f) == 3 && (audio || ip == ""):
			ip = f[2]
		}
	}
	a := &net.UDPAddr{IP: net.ParseIP(ip), Port: p}
	for _, c := range enabled {
		if a.IP != nil && p > 0 && offered[strconv.Itoa(int(c.PT))] {
			return a, c, nil
		}
	}
	return nil, Codec{}, fmt.Errorf("no common codec or invalid SDP")
}

func endCall(why string, by cause) {
	if call == nil {
		return
	}
	again := ""
	if call.out && (by == lost && (*reconn || *recall) || by == byPeer && *recall) {
		again = call.dialed
	}
	if call.media != nil {
		call.media.Close()
	}
	call = nil
	log.Print("call ended: ", why)
	if again != "" {
		scheduleRedial(again)
	}
}

func startMedia() {
	if err := call.media.Start(call.codec, *mic, *speaker, *radio); err != nil {
		log.Print("audio: ", err)
		hangup()
		return
	}
	call.up, attempts, connected = true, 0, true
	log.Printf("call established, codec %s", call.codec.Name)
}

func dial(num string) {
	if call != nil {
		log.Print("already in a call")
		return
	}
	redialTo = ""
	m, a, err := newMedia()
	if err != nil {
		log.Print(err)
		if *reconn || *recall {
			scheduleRedial(num)
		}
		return
	}
	target := num
	if !strings.HasPrefix(num, "sip:") {
		target = "sip:" + num + "@" + *domain
	}
	c := &Call{dialed: num, id: token(), out: true, target: target, local: "<" + me() + ">;tag=" + token(), remote: "<" + target + ">", media: m}
	call = c
	c.branch = request("INVITE", target, c.local, c.remote, c.id, &c.cseq, nil, nil, makeSDP(a, enabled), func(r *Msg) { invited(c, r) })
}

func invited(c *Call, r *Msg) {
	code := r.Status()
	if code < 200 {
		log.Print(r.Start)
		return
	}
	if code >= 300 {
		if call == c {
			by := byPeer
			if code == 408 || code >= 500 && code < 600 {
				by = lost
			}
			endCall(r.Start, by)
		}
		return
	}
	c.remote = r.Get("to")
	if u := uri(r.Get("contact")); u != "" {
		c.target = u
	}
	c.routes = nil
	for _, v := range r.H["record-route"] {
		for _, one := range strings.Split(v, ",") {
			c.routes = append([]string{strings.TrimSpace(one)}, c.routes...)
		}
	}
	seq, _ := r.CSeq()
	h := []string{"Via: SIP/2.0/UDP " + contactAddr + ";rport;branch=z9hG4bK" + token(), "Max-Forwards: 70",
		"From: " + c.local, "To: " + c.remote, "Call-ID: " + c.id, fmt.Sprintf("CSeq: %d ACK", seq)}
	for _, x := range c.routes {
		h = append(h, "Route: "+x)
	}
	c.ack = build("ACK "+c.target+" SIP/2.0", h, "")
	send(c.ack)
	if call != c || c.cancelled { // answered after we cancelled
		request("BYE", c.target, c.local, c.remote, c.id, &c.cseq, c.routes, nil, "", func(*Msg) {})
		if call == c {
			endCall("cancelled", byUser)
		}
		return
	}
	a, codec, err := readSDP(r.Body)
	if err != nil {
		log.Print(err)
		hangup()
		return
	}
	c.codec = codec
	c.media.SetRemote(a)
	startMedia()
}

func reply(req *Msg, code int, reason, tag, body string) []byte {
	var h []string
	for _, k := range []string{"via", "record-route"} {
		for _, v := range req.H[k] {
			h = append(h, map[string]string{"via": "Via: ", "record-route": "Record-Route: "}[k]+v)
		}
	}
	to := req.Get("to")
	if tag != "" && !strings.Contains(to, "tag=") {
		to += ";tag=" + tag
	}
	h = append(h, "From: "+req.Get("from"), "To: "+to, "Call-ID: "+req.Get("call-id"), "CSeq: "+req.Get("cseq"))
	if req.Method() != "MESSAGE" {
		h = append(h, "Contact: <sip:"+*user+"@"+contactAddr+">")
	}
	h = append(h, "Allow: INVITE, ACK, BYE, CANCEL, OPTIONS, MESSAGE")
	b := build(fmt.Sprintf("SIP/2.0 %d %s", code, reason), h, body)
	send(b)
	return b
}

func answer() {
	c := call
	if c == nil || c.out || c.ok != nil {
		log.Print("no incoming call")
		return
	}
	a, codec, err := readSDP(c.invite.Body)
	if err != nil {
		log.Print(err)
		hangup()
		return
	}
	m, pub, err := newMedia()
	if err != nil {
		log.Print(err)
		hangup()
		return
	}
	m.SetRemote(a)
	c.media, c.codec, c.sdp = m, codec, makeSDP(pub, []Codec{codec})
	c.ok = reply(c.invite, 200, "OK", strings.SplitN(c.local, "tag=", 2)[1], c.sdp)
	c.okSent, c.okNext = time.Now(), time.Now().Add(time.Second)
	startMedia()
}

func hangup() {
	redialTo = "" // cancel a scheduled redial
	terminate("hung up", byUser)
}

func terminate(why string, by cause) {
	c := call
	switch {
	case c == nil:
		return
	case c.up || c.ok != nil || (c.out && c.ack != nil):
		request("BYE", c.target, c.local, c.remote, c.id, &c.cseq, c.routes, nil, "", func(*Msg) {})
	case c.out:
		c.cancelled = true
		send(build("CANCEL "+c.target+" SIP/2.0", []string{"Via: SIP/2.0/UDP " + contactAddr + ";rport;branch=" + c.branch,
			"Max-Forwards: 70", "From: " + c.local, "To: " + c.remote, "Call-ID: " + c.id, fmt.Sprintf("CSeq: %d CANCEL", c.cseq)}, ""))
	default:
		reply(c.invite, 486, "Busy Here", strings.SplitN(c.local, "tag=", 2)[1], "")
	}
	endCall(why, by)
}

func handle(m *Msg) {
	if m.Status() > 0 {
		_, method := m.CSeq()
		key := m.Branch() + method
		if t := txs[key]; t != nil {
			if m.Status() >= 200 {
				delete(txs, key)
			} else if method == "INVITE" {
				t.next, t.expire = time.Now().Add(time.Hour), time.Now().Add(3*time.Minute)
			}
			t.on(m)
		} else if method == "INVITE" && m.Status() == 200 && call != nil && call.id == m.Get("call-id") {
			send(call.ack) // retransmitted 200 OK
		}
		return
	}
	same := call != nil && call.id == m.Get("call-id")
	switch m.Method() {
	case "INVITE":
		switch {
		case same && call.ok != nil: // retransmission or re-INVITE
			if a, _, err := readSDP(m.Body); err == nil {
				call.media.SetRemote(a)
			}
			reply(m, 200, "OK", "", call.sdp)
		case same:
			reply(m, 180, "Ringing", "", "")
		case call != nil:
			reply(m, 486, "Busy Here", token(), "")
		default:
			tag := token()
			call = &Call{id: m.Get("call-id"), invite: m, local: m.Get("to") + ";tag=" + tag, remote: m.Get("from"),
				target: uri(m.Get("contact")), routes: m.H["record-route"]}
			reply(m, 180, "Ringing", tag, "")
			log.Printf("incoming call from %s: answer / hangup", m.Get("from"))
			if *autoAns {
				answer()
			}
		}
	case "ACK":
		if same {
			call.okNext = time.Time{}
		}
	case "BYE":
		reply(m, 200, "OK", "", "")
		if same {
			endCall("remote side hung up", byPeer)
		}
	case "CANCEL":
		reply(m, 200, "OK", "", "")
		if same && !call.out && call.ok == nil {
			reply(call.invite, 487, "Request Terminated", strings.SplitN(call.local, "tag=", 2)[1], "")
			endCall("call cancelled by caller", byPeer)
		}
	case "MESSAGE":
		gotMessage(m)
	case "OPTIONS", "NOTIFY":
		reply(m, 200, "OK", token(), "")
	default:
		reply(m, 501, "Not Implemented", token(), "")
	}
}

func timers() {
	now := time.Now()
	for k, t := range txs {
		if now.After(t.expire) {
			delete(txs, k)
			log.Print("timeout: server not responding")
			if strings.HasSuffix(k, "REGISTER") || strings.HasSuffix(k, "MESSAGE") {
				t.on(&Msg{Start: "SIP/2.0 408 Request Timeout", H: map[string][]string{}})
			}
			if call != nil && call.branch != "" && strings.HasPrefix(k, call.branch) {
				endCall("timeout", lost)
			}
		} else if now.After(t.next) {
			send(t.data)
			t.wait = min(t.wait*2, 4*time.Second)
			t.next = now.Add(t.wait)
		}
	}
	if call != nil && call.ok != nil && !call.okNext.IsZero() && now.After(call.okNext) {
		if now.Sub(call.okSent) > 32*time.Second {
			hangup()
		} else {
			send(call.ok)
			call.okNext = now.Add(2 * time.Second)
		}
	}
	for k, at := range seenMsg {
		if now.Sub(at) > time.Minute {
			delete(seenMsg, k)
		}
	}
	checkConnection(now)
	if *reg && now.After(regNext) {
		register(*expiresSec)
	}
}

func main() {
	status := 0
	defer func() { os.Exit(status) }() // runs last, after the devices are removed
	log.SetFlags(log.Ltime)
	flag.Parse()
	if *server == "" || *user == "" {
		flag.Usage()
		os.Exit(2)
	}
	if (*msgTo == "") != (*msgText == "") {
		log.Fatal("-msg and -msg-to must be used together")
	}
	if len(*msgText) > maxMessage {
		log.Fatalf("-msg is longer than %d bytes", maxMessage)
	}
	if *exitAfter && *msgTo == "" && *callTo == "" {
		log.Fatal("-exit requires -msg or -call")
	}
	parseLocalIP()
	if *expiresSec < 1 {
		log.Fatal("invalid -expires")
	}
	if *pass == "" {
		*pass = os.Getenv("SIP_PASS")
	}
	host, p, err := net.SplitHostPort(*server)
	if err != nil {
		host, p = *server, "5060"
	}
	if *domain == "" {
		*domain = host
	}
	if srvAddr, err = net.ResolveUDPAddr("udp4", net.JoinHostPort(host, p)); err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Sscanf(*ports, "%d-%d", &rtpLo, &rtpHi); err != nil || rtpLo < 1 || rtpHi > 65535 || rtpLo > rtpHi {
		log.Fatal("invalid -rtp-ports")
	}
	for _, n := range strings.Split(*prefs, ",") {
		c, ok := codecs[strings.ToLower(strings.TrimSpace(n))]
		if !ok {
			log.Fatal("unknown codec: ", n)
		}
		enabled = append(enabled, c)
	}
	if conn, err = net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP, Port: *port}); err != nil {
		log.Fatal(err)
	}
	contactAddr = net.JoinHostPort(localIP().String(), strconv.Itoa(conn.LocalAddr().(*net.UDPAddr).Port))
	if *stunSrv != "" {
		if a, err := stun(conn, *stunSrv); err == nil {
			contactAddr = a.String()
			log.Print("STUN: public SIP address ", contactAddr)
		} else {
			log.Print(err)
		}
	}
	if *radio != "" {
		if *virtual {
			log.Fatal("-radio and -virtual-device cannot be combined")
		}
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			log.Fatal("install ffmpeg to use -radio")
		}
	}
	if *radioReconn && *radio == "" {
		log.Fatal("-radio-reconn requires -radio")
	}
	if *virtual {
		clean, err := virtualDevices()
		if err != nil {
			log.Fatal(err)
		}
		defer clean()
		*mic, *speaker = "sip_speaker.monitor", "sip_mic_sink"
		log.Print("devices created: output SIP_Speaker, microphone SIP_Mic")
	}

	msgs, lines := make(chan *Msg, 32), make(chan string)
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if !from.IP.Equal(srvAddr.IP) { // accept SIP only from our server
				continue
			}
			if m, ok := parse(buf[:n]); ok {
				msgs <- m
			}
		}
	}()
	go func() {
		s := bufio.NewScanner(os.Stdin)
		for s.Scan() {
			lines <- s.Text()
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	tick := time.NewTicker(100 * time.Millisecond)
	log.Print("commands: call <number>, answer, hangup, msg <number> <text>, quit")

	quit := func() {
		hangup()
		if *reg {
			register(0)
		}
		for end := time.After(time.Second); ; {
			select {
			case m := <-msgs:
				handle(m)
			case <-end:
				return
			}
		}
	}
	if !*reg {
		startup() // with registration: once it succeeds
	}
	for {
		if finished() {
			status = exitCode()
			quit()
			return
		}
		select {
		case m := <-msgs:
			handle(m)
		case <-tick.C:
			timers()
		case <-sig:
			if *exitAfter {
				status = exitCode()
			}
			quit()
			return
		case l := <-lines:
			f := strings.Fields(l)
			switch {
			case len(f) >= 3 && f[0] == "msg":
				rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "msg"))
				sendMessage(f[1], strings.TrimSpace(strings.TrimPrefix(rest, f[1])), nil)
			case len(f) == 2 && f[0] == "call":
				attempts = 0
				dial(f[1])
			case len(f) == 1 && f[0] == "answer":
				answer()
			case len(f) == 1 && f[0] == "hangup":
				hangup()
			case len(f) == 1 && f[0] == "quit":
				quit()
				return
			default:
				log.Print("commands: call <number>, answer, hangup, msg <number> <text>, quit")
			}
		}
	}
}
