// Copyright (C) 2014 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

// priorityTestConn is a minimal protocol.Connection stub that only
// implements the methods used by deviceConnectionTracker. Close records
// the call on the conn's own channel.
type priorityTestConn struct {
	protocol.ConnectionInfo // unused; satisfies the interface

	id     protocol.DeviceID
	prio   int
	cid    string
	closed chan string
}

func (c *priorityTestConn) DeviceID() protocol.DeviceID { return c.id }
func (c *priorityTestConn) ConnectionID() string        { return c.cid }
func (c *priorityTestConn) Priority() int               { return c.prio }
func (c *priorityTestConn) Close(err error)             { c.closed <- c.cid }

func (c *priorityTestConn) Index(ctx context.Context, idx *protocol.Index) error { return nil }
func (c *priorityTestConn) IndexUpdate(ctx context.Context, idxUp *protocol.IndexUpdate) error {
	return nil
}
func (c *priorityTestConn) Request(ctx context.Context, req *protocol.Request) ([]byte, error) {
	return nil, nil
}
func (c *priorityTestConn) ClusterConfig(config *protocol.ClusterConfig, passwords map[string]string) {
}
func (c *priorityTestConn) DownloadProgress(ctx context.Context, dp *protocol.DownloadProgress) {}
func (c *priorityTestConn) Start()                                                              {}
func (c *priorityTestConn) Statistics() protocol.Statistics                                     { return protocol.Statistics{} }
func (c *priorityTestConn) Closed() <-chan struct{}                                             { return nil }

// TestDeviceConnectionTrackerUpgradeThreshold checks that adding a
// replacement connection closes exactly the connections that are worse
// than the new one by more than the upgrade threshold, and never the new
// connection itself (issue #11017).
func TestDeviceConnectionTrackerUpgradeThreshold(t *testing.T) {
	var d protocol.DeviceID
	hello := protocol.Hello{NumConnections: 2}
	const threshold = 10

	mkConn := func(prio int) *priorityTestConn {
		return &priorityTestConn{
			id:     d,
			prio:   prio,
			cid:    string(rune('a' + prio)),
			closed: make(chan string, 1),
		}
	}

	worse := mkConn(50)  // worse than 30+10, should be closed
	kept := mkConn(35)   // worse than 30 but within the threshold, kept
	better := mkConn(25) // better than 30, kept
	fresh := mkConn(30)  // the replacement connection itself, kept

	var tracker deviceConnectionTracker
	tracker.connections = map[protocol.DeviceID][]protocol.Connection{d: {worse, kept, better}}
	tracker.wantConnections = map[protocol.DeviceID]int{d: hello.NumConnections}

	tracker.accountAddedConnection(fresh, hello, threshold)

	// Only "worse" (priority 50 > 30+10) may be closed. Before the fix the
	// cutoff was 30-10=20, so the freshly added connection (and every
	// other connection) was closed as well.
	select {
	case cid := <-worse.closed:
		if cid != worse.cid {
			t.Fatalf("unexpected closed connection %q", cid)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("connection with priority 50 was not closed")
	}

	// Give any incorrect Close calls a moment to surface, then check that
	// the other three connections are all still open.
	time.Sleep(300 * time.Millisecond)
	for _, c := range []*priorityTestConn{kept, better, fresh} {
		select {
		case cid := <-c.closed:
			t.Fatalf("connection %q (priority %d) should not have been closed", cid, c.prio)
		default:
		}
	}
}
