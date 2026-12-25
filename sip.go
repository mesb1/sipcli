package main

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Msg struct {
	Start string
	H     map[string][]string
	Body  string
}

var compact = map[string]string{"v": "via", "f": "from", "t": "to", "i": "call-id", "m": "contact", "l": "content-length", "c": "content-type"}

func parse(b []byte) (*Msg, bool) {
	head, body, ok := strings.Cut(string(b), "\r\n\r\n")
	if !ok {
		return nil, false
	}
	lines := strings.Split(head, "\r\n")
	m := &Msg{Start: lines[0], H: map[string][]string{}, Body: body}
	for _, l := range lines[1:] {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if full := compact[k]; full != "" {
			k = full
		}
		m.H[k] = append(m.H[k], strings.TrimSpace(v))
	}
	return m, len(strings.Fields(m.Start)) >= 2 && m.Get("call-id") != "" && m.Get("cseq") != ""
}

func (m *Msg) Get(k string) string {
	if v := m.H[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// Status returns 0 for requests.
func (m *Msg) Status() int {
	f := strings.Fields(m.Start)
	if f[0] != "SIP/2.0" {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

func (m *Msg) Method() string { return strings.Fields(m.Start)[0] }

func (m *Msg) CSeq() (int, string) {
	var n int
	var s string
	fmt.Sscan(m.Get("cseq"), &n, &s)
	return n, s
}

var branchRe = regexp.MustCompile(`branch=([^;,\s]+)`)

func (m *Msg) Branch() string {
	if s := branchRe.FindStringSubmatch(m.Get("via")); s != nil {
		return s[1]
	}
	return ""
}

// uri extracts the address from a header like "Name" <sip:a@b>;tag=x
func uri(h string) string {
	if i := strings.IndexByte(h, '<'); i >= 0 {
		if j := strings.IndexByte(h[i:], '>'); j > 0 {
			return h[i+1 : i+j]
		}
	}
	s, _, _ := strings.Cut(h, ";")
	return s
}

func build(start string, headers []string, body string) []byte {
	typed := false
	for _, h := range headers {
		typed = typed || strings.HasPrefix(h, "Content-Type:")
	}
	if body != "" && !typed {
		headers = append(headers, "Content-Type: application/sdp")
	}
	headers = append(headers, "User-Agent: sipcli", "Content-Length: "+strconv.Itoa(len(body)))
	return []byte(start + "\r\n" + strings.Join(headers, "\r\n") + "\r\n\r\n" + body)
}

func token() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

var paramRe = regexp.MustCompile(`(\w+)=(?:"([^"]*)"|([^,\s]+))`)

func md5hex(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

// digest builds a (Proxy-)Authorization value (MD5, with or without qop=auth).
func digest(challenge, user, pass, method, ruri string) (string, error) {
	p := map[string]string{}
	for _, s := range paramRe.FindAllStringSubmatch(challenge, -1) {
		p[strings.ToLower(s[1])] = s[2] + s[3]
	}
	if a := p["algorithm"]; a != "" && !strings.EqualFold(a, "MD5") {
		return "", fmt.Errorf("algorithm %s is not supported", a)
	}
	ha1 := md5hex(user + ":" + p["realm"] + ":" + pass)
	ha2 := md5hex(method + ":" + ruri)
	out := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", algorithm=MD5`, user, p["realm"], p["nonce"], ruri)
	if p["qop"] != "" {
		cn := token()
		out += fmt.Sprintf(`, qop=auth, nc=00000001, cnonce="%s", response="%s"`, cn,
			md5hex(ha1+":"+p["nonce"]+":00000001:"+cn+":auth:"+ha2))
	} else {
		out += fmt.Sprintf(`, response="%s"`, md5hex(ha1+":"+p["nonce"]+":"+ha2))
	}
	if p["opaque"] != "" {
		out += fmt.Sprintf(`, opaque="%s"`, p["opaque"])
	}
	return out, nil
}
