// Copyright (C) 2026 Audrius Butkevicius and Contributors.

package main

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	syncthingprotocol "github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/relay/protocol"
)

// Both parties of a session may join at the same moment, while Serve is not
// (yet, or no longer) parked at its receive; neither join may then be refused
// as long as the session is not full. Serve is deliberately not running when
// the joins arrive, which makes that window deterministic instead of racy.
func TestSessionJoinWhileServeNotReceiving(t *testing.T) {
	// Set by a flag in main; zero when the test binary runs.
	origBuffer := networkBufferSize
	networkBufferSize = 1024
	t.Cleanup(func() { networkBufferSize = origBuffer })

	var serverID, clientID syncthingprotocol.DeviceID
	serverID[0], clientID[0] = 1, 2

	ses := newSession(serverID, clientID, 0, nil)

	relayA, peerA := net.Pipe()
	relayB, peerB := net.Pipe()
	t.Cleanup(func() { _ = relayA.Close(); _ = peerA.Close() })
	t.Cleanup(func() { _ = relayB.Close(); _ = peerB.Close() })

	joins := []struct {
		relay, peer net.Conn
		key         []byte
	}{
		{relayA, peerA, ses.serverkey},
		{relayB, peerB, ses.clientkey},
	}
	for _, j := range joins {
		go sessionConnectionHandler(j.relay)
		if err := protocol.WriteMessage(j.peer, protocol.JoinSessionRequest{Key: j.key}); err != nil {
			t.Fatalf("writing join request: %v", err)
		}
		msg, err := protocol.ReadMessage(j.peer)
		if err != nil {
			t.Fatalf("reading join response: %v", err)
		}
		resp, ok := msg.(protocol.Response)
		if !ok {
			t.Fatalf("unexpected response to join: %v", msg)
		}
		if resp.Code != protocol.ResponseSuccess.Code {
			t.Fatalf("join refused with code %d (%q); want %d (success)",
				resp.Code, resp.Message, protocol.ResponseSuccess.Code)
		}
	}

	// Both sides are in; the session must now proxy between them.
	served := make(chan struct{})
	go func() {
		ses.Serve()
		close(served)
	}()

	go func() { _, _ = peerA.Write([]byte("x")) }()
	buf := make([]byte, 1)
	_ = peerB.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.ReadFull(peerB, buf); err != nil || buf[0] != 'x' {
		t.Fatalf("byte not proxied across the session: %q, %v", buf, err)
	}

	// Close the session's connections and wait for Serve to return, so
	// that its proxy goroutines are not reading globals after the test
	// cleanup starts restoring them.
	_ = relayA.Close()
	_ = relayB.Close()
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("session did not finish after closing its connections")
	}
}

// A connection that was accepted into the session but not yet picked up by
// Serve when the session times out must be closed, not left queued forever.
func TestSessionTimeoutClosesQueuedConnection(t *testing.T) {
	origBuffer, origTimeout := networkBufferSize, messageTimeout
	networkBufferSize = 1024
	messageTimeout = 100 * time.Millisecond
	t.Cleanup(func() { networkBufferSize, messageTimeout = origBuffer, origTimeout })

	var serverID, clientID syncthingprotocol.DeviceID
	serverID[0], clientID[0] = 1, 2

	ses := newSession(serverID, clientID, 0, nil)

	relay, peer := net.Pipe()
	t.Cleanup(func() { _ = relay.Close(); _ = peer.Close() })

	go sessionConnectionHandler(relay)
	if err := protocol.WriteMessage(peer, protocol.JoinSessionRequest{Key: ses.serverkey}); err != nil {
		t.Fatalf("writing join request: %v", err)
	}
	msg, err := protocol.ReadMessage(peer)
	if err != nil {
		t.Fatalf("reading join response: %v", err)
	}
	resp, ok := msg.(protocol.Response)
	if !ok {
		t.Fatalf("unexpected response to join: %v", msg)
	}
	if resp.Code != protocol.ResponseSuccess.Code {
		t.Fatalf("join refused with code %d (%q); want %d (success)",
			resp.Code, resp.Message, protocol.ResponseSuccess.Code)
	}

	// Serve times out with the join still queued; the connection must be
	// closed rather than abandoned in the channel.
	served := make(chan struct{})
	go func() {
		ses.Serve()
		close(served)
	}()

	_ = peer.SetReadDeadline(time.Now().Add(10 * time.Second))
	buf := make([]byte, 1)
	if _, err := peer.Read(buf); !errors.Is(err, io.EOF) {
		t.Fatalf("queued connection not closed on session timeout: %q, %v", buf, err)
	}

	// Wait for Serve to return before the cleanup starts restoring the
	// globals it read.
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("session did not finish after its timeout")
	}
}
