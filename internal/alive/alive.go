// Package alive lets go of connections that don't answer any more. After a
// change of the network one can be dead without a word, and with HTTP/2 every
// request goes on taking it, though a new one would get through.
package alive

import (
	"net/http"
	"time"
)

// HTTP2 asks a quiet connection whether it is still there. Together that is
// less than any request here waits for an answer.
var HTTP2 = &http.HTTP2Config{SendPingTimeout: 5 * time.Second, PingTimeout: 5 * time.Second}

// Always has every client without a transport of its own do so. It is called
// first of all in a program.
func Always() {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		t.HTTP2 = HTTP2
	}
}
