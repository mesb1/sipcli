package main

// Radio stream reconnection without dropping the call (-radio-reconn).

import (
	"context"
	"flag"
	"io"
	"log"
	"os/exec"
	"time"
)

var (
	radioReconn  = flag.Bool("radio-reconn", false, "reconnect the -radio stream when it drops (pause: -retry-delay)")
	radioTimeout = flag.Duration("radio-timeout", 10*time.Second, "with -radio-reconn: restart if no data arrives for this long")
)

type radioSource struct {
	ctx    context.Context
	cancel context.CancelFunc
	frames chan []byte
	exited chan struct{}
}

func newRadioSource(frameSize int, command func(context.Context) *exec.Cmd) *radioSource {
	ctx, cancel := context.WithCancel(context.Background())
	r := &radioSource{ctx, cancel, make(chan []byte, 50), make(chan struct{})}
	go func() {
		defer close(r.exited)
		for ctx.Err() == nil {
			err := r.run(frameSize, command)
			if ctx.Err() != nil {
				return
			}
			log.Printf("radio: stream interrupted (%v), retrying in %s", err, *retryDelay)
			select {
			case <-ctx.Done():
			case <-time.After(*retryDelay):
			}
		}
	}()
	return r
}

// run reads one ffmpeg process until it exits or stalls.
func (r *radioSource) run(size int, command func(context.Context) *exec.Cmd) error {
	ctx, stop := context.WithCancel(r.ctx)
	defer stop()
	cmd := command(ctx)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	defer stop() // runs before Wait: kill first, then reap
	watchdog := time.AfterFunc(*radioTimeout, stop)
	defer watchdog.Stop()
	first := true
	for {
		frame := make([]byte, size)
		watchdog.Reset(*radioTimeout)
		if _, err := io.ReadFull(out, frame); err != nil {
			return err
		}
		watchdog.Stop() // waiting for the queue is not a stall
		if first {
			log.Print("radio: stream connected")
			first = false
		}
		select {
		case r.frames <- frame:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Read returns the next frame, or silence while there is no stream.
func (r *radioSource) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, io.EOF
	}
	select {
	case f := <-r.frames:
		return copy(p, f), nil
	default:
		clear(p)
		return len(p), nil
	}
}

func (r *radioSource) Close() { r.cancel(); <-r.exited }
