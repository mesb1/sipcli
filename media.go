package main

import (
	"context"
	"encoding/binary"
	"io"
	"log"
	mrand "math/rand"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"time"

	"github.com/gotranspile/g722"
)

type Codec struct {
	Name string
	PT   byte
	Rate int // audio sample rate (G722 is still 8000 in SDP)
}

var codecs = map[string]Codec{"pcmu": {"PCMU", 0, 8000}, "pcma": {"PCMA", 8, 8000}, "g722": {"G722", 9, 16000}}

// G.711 as defined by ITU-T.
func ulawEnc(s int16) byte {
	v, sign := int(s), 0
	if v < 0 {
		v, sign = -v, 0x80
	}
	v = min(v, 32635) + 0x84
	exp := 7
	for m := 0x4000; v&m == 0 && exp > 0; m >>= 1 {
		exp--
	}
	return byte(^(sign | exp<<4 | (v>>(exp+3))&15))
}

func ulawDec(b byte) int16 {
	b = ^b
	v := ((int(b&15) << 3) + 0x84) << ((b >> 4) & 7)
	v -= 0x84
	if b&0x80 != 0 {
		v = -v
	}
	return int16(v)
}

func alawEnc(s int16) byte {
	v, mask := int(s)>>3, 0xD5
	if v < 0 {
		v, mask = -v-1, 0x55
	}
	seg := 0
	for end := 0x1F; seg < 8 && v > end; end = end<<1 | 1 {
		seg++
	}
	if seg == 8 {
		return byte(0x7F ^ mask)
	}
	return byte((seg<<4 | (v>>max(seg, 1))&15) ^ mask)
}

func alawDec(b byte) int16 {
	b ^= 0x55
	v, seg := int(b&15)<<4+8, int(b&0x70)>>4
	if seg > 0 {
		v = (v + 0x100) << (seg - 1)
	}
	if b&0x80 == 0 {
		v = -v
	}
	return int16(v)
}

type Media struct {
	conn   *net.UDPConn
	mu     sync.Mutex
	remote *net.UDPAddr
	jitter map[uint16][]byte
	next   uint16
	play   bool
	done   chan struct{}
	procs  []*exec.Cmd
	lastRx time.Time
	radio  *radioSource
}

// Idle returns the time since the last received RTP packet.
func (m *Media) Idle() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Since(m.lastRx)
}

func (m *Media) SetRemote(a *net.UDPAddr) { m.mu.Lock(); m.remote = a; m.mu.Unlock() }

// Start launches the audio source and sink and the RTP exchange.
// With radio set no sound card is used and incoming audio is discarded.
func (m *Media) Start(c Codec, mic, speaker, radio string) error {
	rate := strconv.Itoa(c.Rate)
	args := func(dev string) []string {
		a := []string{"--raw", "--format=s16le", "--channels=1", "--latency-msec=20", "--rate=" + rate}
		if dev != "" {
			a = append(a, "--device="+dev)
		}
		return a
	}
	var spk io.Writer = io.Discard
	var out io.Reader
	var cmds []*exec.Cmd
	var err error
	ffmpeg := func(ctx context.Context) *exec.Cmd {
		a := []string{"-nostdin", "-loglevel", "error"}
		if strings.HasPrefix(radio, "http://") || strings.HasPrefix(radio, "https://") {
			a = append(a, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5")
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", append(a, "-i", radio, "-vn", "-ac", "1", "-ar", rate, "-f", "s16le", "pipe:1")...)
		cmd.Stderr = os.Stderr
		return cmd
	}
	switch {
	case radio != "" && *radioReconn:
		m.radio = newRadioSource(c.Rate/50*2, ffmpeg)
		out = m.radio
	case radio != "":
		rec := ffmpeg(context.Background())
		if out, err = rec.StdoutPipe(); err != nil {
			return err
		}
		cmds = append(cmds, rec)
	default:
		rec, play := exec.Command("parec", args(mic)...), exec.Command("pacat", args(speaker)...)
		if out, err = rec.StdoutPipe(); err != nil {
			return err
		}
		if spk, err = play.StdinPipe(); err != nil {
			return err
		}
		cmds = append(cmds, rec, play)
	}
	for _, p := range cmds {
		if err := p.Start(); err != nil {
			return err
		}
		m.procs = append(m.procs, p)
	}
	m.jitter, m.lastRx = map[uint16][]byte{}, time.Now()
	go m.send(c, out, radio != "")
	go m.recv(c)
	go m.playout(c, spk)
	return nil
}

func (m *Media) send(c Codec, mic io.Reader, pace bool) {
	enc := g722.NewEncoder(64000, 0)
	raw := make([]byte, c.Rate/50*2) // 20 ms
	pcm := make([]int16, c.Rate/50)
	pkt := make([]byte, 12+160)
	seq, ts, ssrc := uint16(mrand.Uint32()), mrand.Uint32(), mrand.Uint32()
	marker := byte(0x80)
	next := time.Now()
	for {
		if _, err := io.ReadFull(mic, raw); err != nil {
			select {
			case <-m.done: // the call is already closed
			default:
				log.Print("audio source ended: ", err)
			}
			return
		}
		if pace { // ffmpeg delivers faster than real time
			if time.Since(next) > 200*time.Millisecond {
				next = time.Now() // after a pause, do not catch up in a burst
			}
			time.Sleep(time.Until(next))
			next = next.Add(20 * time.Millisecond)
		}
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
		}
		switch c.PT {
		case 9:
			enc.Encode(pkt[12:], pcm)
		default:
			for i, s := range pcm {
				if c.PT == 0 {
					pkt[12+i] = ulawEnc(s)
				} else {
					pkt[12+i] = alawEnc(s)
				}
			}
		}
		pkt[0], pkt[1] = 0x80, marker|c.PT
		binary.BigEndian.PutUint16(pkt[2:], seq)
		binary.BigEndian.PutUint32(pkt[4:], ts)
		binary.BigEndian.PutUint32(pkt[8:], ssrc)
		m.mu.Lock()
		dst := m.remote
		m.mu.Unlock()
		m.conn.WriteToUDP(pkt, dst)
		seq, ts, marker = seq+1, ts+160, 0
	}
}

func (m *Media) recv(c Codec) {
	buf := make([]byte, 2000)
	got := false
	for {
		n, from, err := m.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n < 12 || buf[0]>>6 != 2 || buf[1]&0x7F != c.PT {
			continue
		}
		off, end := 12+int(buf[0]&15)*4, n
		if buf[0]&0x10 != 0 && off+4 <= n {
			off += 4 + int(binary.BigEndian.Uint16(buf[off+2:]))*4
		}
		if buf[0]&0x20 != 0 {
			end -= int(buf[n-1])
		}
		if off >= end {
			continue
		}
		seq := binary.BigEndian.Uint16(buf[2:])
		m.mu.Lock()
		if !got {
			got = true
			m.remote = from // symmetric RTP: helps with NAT
			log.Printf("RTP: receiving stream from %s", from)
		}
		m.lastRx = time.Now()
		m.jitter[seq] = append([]byte{}, buf[off:end]...)
		if len(m.jitter) > 12 { // overflow or sequence jump
			m.jitter, m.play = map[uint16][]byte{seq: m.jitter[seq]}, false
		}
		m.mu.Unlock()
	}
}

// playout: a simple jitter buffer that starts after 3 packets.
func (m *Media) playout(c Codec, spk io.Writer) {
	dec := g722.NewDecoder(64000, 0)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-m.done:
			return
		case <-tick.C:
		}
		var p []byte
		m.mu.Lock()
		if !m.play && len(m.jitter) >= 3 {
			first := true
			for s := range m.jitter {
				if first || int16(s-m.next) < 0 {
					m.next, first = s, false
				}
			}
			m.play = true
		}
		if m.play {
			p = m.jitter[m.next]
			delete(m.jitter, m.next)
			m.next++
			m.play = len(m.jitter) > 0
		}
		m.mu.Unlock()
		pcm := make([]int16, c.Rate/50) // silence if the packet is missing
		if p != nil {
			if c.PT == 9 {
				pcm = make([]int16, len(p)*2)
				pcm = pcm[:dec.Decode(pcm, p)]
			} else {
				pcm = make([]int16, len(p))
				for i, b := range p {
					if c.PT == 0 {
						pcm[i] = ulawDec(b)
					} else {
						pcm[i] = alawDec(b)
					}
				}
			}
		}
		out := make([]byte, len(pcm)*2)
		for i, s := range pcm {
			binary.LittleEndian.PutUint16(out[2*i:], uint16(s))
		}
		if _, err := spk.Write(out); err != nil {
			return
		}
	}
}

func (m *Media) Close() {
	close(m.done)
	m.conn.Close()
	if m.radio != nil {
		m.radio.Close()
	}
	for _, p := range m.procs {
		p.Process.Kill()
		p.Wait()
	}
}
