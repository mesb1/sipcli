package main

// Startup actions (-msg, -call) and exit after them (-exit).

import "flag"

var (
	msgTo     = flag.String("msg-to", "", "recipient of the startup message (with -msg)")
	msgText   = flag.String("msg", "", "text of the startup message (with -msg-to)")
	exitAfter = flag.Bool("exit", false, "exit after -msg and/or -call")
)

var (
	started, msgPending bool
	msgFailed           bool
	connected           bool // at least one call was established
)

// startup performs -msg and -call once.
func startup() {
	if started {
		return
	}
	started = true
	if *msgTo != "" {
		msgPending = true
		sendMessage(*msgTo, *msgText, func(ok bool) { msgPending, msgFailed = false, !ok })
	}
	if *callTo != "" {
		dial(*callTo)
	}
}

func finished() bool {
	return *exitAfter && started && !msgPending && call == nil && redialTo == ""
}

// exitCode is 0 only if everything requested at startup succeeded.
func exitCode() int {
	if !started || msgPending || msgFailed || *callTo != "" && !connected {
		return 1
	}
	return 0
}
