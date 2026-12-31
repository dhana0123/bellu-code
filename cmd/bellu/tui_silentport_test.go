package main

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
)

// The case reported on Windows: something accepts connections on the
// configured port (an SSH tunnel whose far end is down) but never answers.
// `bellu` must start its own embedded server instead of waiting on that port
// until the connect deadline.
func TestConnectTUIStartsItsOwnServerWhenTheConfiguredPortIsSilent(t *testing.T) {
	isolate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // hold it open, send nothing
		}
	}()
	silent := ln.Addr().String()
	_, port, _ := net.SplitHostPort(silent)
	t.Setenv("BELLU_PORT", port)
	if _, err := strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}

	l, err := connectTUI(context.Background(), tuiFlags{}, processEnv())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer l.Stop()
	if strings.Contains(l.Base, silent) {
		t.Fatalf("connected to the silent port %s", l.Base)
	}
	if l.CoreVersion == "" {
		t.Fatalf("embedded server answered without a version: %+v", l.Base)
	}
}
