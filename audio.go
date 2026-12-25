package main

import (
	"fmt"
	"os/exec"
	"strings"
)

// virtualDevices creates "SIP Speaker" and "SIP Mic" and returns a cleanup function.
func virtualDevices() (func(), error) {
	var ids []string
	clean := func() {
		for i := len(ids) - 1; i >= 0; i-- {
			exec.Command("pactl", "unload-module", ids[i]).Run()
		}
	}
	for _, args := range [][]string{
		{"module-null-sink", "sink_name=sip_speaker", "sink_properties=device.description=SIP_Speaker"},
		{"module-null-sink", "sink_name=sip_mic_sink", "sink_properties=device.description=SIP_Mic_Internal"},
		{"module-remap-source", "master=sip_mic_sink.monitor", "source_name=sip_mic", "source_properties=device.description=SIP_Mic"},
	} {
		out, err := exec.Command("pactl", append([]string{"load-module"}, args...)...).Output()
		if err != nil {
			clean()
			return nil, fmt.Errorf("pactl %s: %w", args[0], err)
		}
		ids = append(ids, strings.TrimSpace(string(out)))
	}
	return clean, nil
}
