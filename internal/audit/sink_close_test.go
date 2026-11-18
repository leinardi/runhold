/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package audit

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

const (
	// closeBudget is the context Close is given; closeAllowance is how long past it Close may
	// take to return once the in-flight delivery has been interrupted.
	closeBudget    = 100 * time.Millisecond
	closeAllowance = 100 * time.Millisecond
	// blockedWindow is how long a delivery must stay unfinished before the test treats it as
	// blocked on the peer: a real elapsed window, since a blocked Write has no signal of its own.
	blockedWindow = 200 * time.Millisecond
	// hugeSyslogBody is far more than a loopback socket's send and receive buffers together, so
	// a peer that never reads blocks the Write.
	hugeSyslogBody = 32 << 20
)

// A webhook that accepts and never answers must not hold Close past its context: the request
// runs on a context Close cancels, and the worker exits.
func TestSinkAuditor_CloseInterruptsAHangingWebhook(t *testing.T) {
	t.Parallel()

	received := make(chan struct{}, 1)
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case received <- struct{}{}:
		default:
		}

		<-release
	}))
	defer srv.Close()
	defer close(release)

	sink, err := newWebhookSink(&config.AuditSinkConfig{Type: sinkTypeWebhook, URL: srv.URL})
	if err != nil {
		t.Fatalf("newWebhookSink: %v", err)
	}

	exited := make(chan struct{})
	sinkAud := newSinkAuditor(&recordingAuditor{}, []Sink{sink}, func() { close(exited) })

	sinkAud.Fanout(&Event{OperationID: "op-hanging", Action: "container.restart"})

	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("the webhook never received the delivery")
	}

	ctx, cancel := context.WithTimeout(context.Background(), closeBudget)
	defer cancel()

	started := time.Now()
	closeErr := sinkAud.Close(ctx)
	elapsed := time.Since(started)

	if !errors.Is(closeErr, errSinkDeliveryInterrupted) {
		t.Fatalf("Close = %v, want errSinkDeliveryInterrupted", closeErr)
	}

	if elapsed > closeBudget+closeAllowance {
		t.Fatalf("Close took %v, want within %v", elapsed, closeBudget+closeAllowance)
	}

	select {
	case <-exited:
	default:
		t.Fatal("Close returned before the worker goroutine exited")
	}

	if status := sinkAud.SinkStatus()[0]; status.Healthy {
		t.Fatalf("an interrupted delivery was counted healthy: %+v", status)
	}
}

// A syslog Write already blocked on a peer that never reads is not stopped by canceling a
// context; the sink moves the connection's write deadline into the past, which is. The worker
// exits, and the broken connection is dropped so the next delivery redials.
func TestSinkAuditor_CloseInterruptsABlockedSyslogWrite(t *testing.T) {
	t.Parallel()

	var listenConfig net.ListenConfig

	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	accepted := make(chan net.Conn, 2)

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			// Small buffers on the side that never reads, so the sender fills them sooner.
			if tcp, ok := conn.(*net.TCPConn); ok {
				_ = tcp.SetReadBuffer(4096)
			}

			accepted <- conn
		}
	}()

	sink, err := newSyslogSink(&config.AuditSinkConfig{
		Type:    sinkTypeSyslog,
		Address: "tcp://" + listener.Addr().String(),
	})
	if err != nil {
		t.Fatalf("newSyslogSink: %v", err)
	}

	exited := make(chan struct{})
	sinkAud := newSinkAuditor(&recordingAuditor{}, []Sink{sink}, func() { close(exited) })

	sinkAud.Fanout(&Event{
		OperationID: "op-blocked",
		Action:      "container.restart",
		TargetName:  strings.Repeat("x", hugeSyslogBody),
	})

	var first net.Conn

	select {
	case first = <-accepted:
		defer first.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("the syslog sink never connected")
	}

	// An ordering barrier over a real window: the delivery must still be running, which with a
	// peer that never reads means its Write is blocked.
	time.Sleep(blockedWindow)

	select {
	case <-exited:
		t.Fatal("the worker exited before Close; the Write was never blocked")
	default:
	}

	ctx, cancel := context.WithTimeout(context.Background(), closeBudget)
	defer cancel()

	closeErr := sinkAud.Close(ctx)
	if !errors.Is(closeErr, errSinkDeliveryInterrupted) {
		t.Fatalf("Close = %v, want errSinkDeliveryInterrupted", closeErr)
	}

	select {
	case <-exited:
	case <-time.After(closeAllowance):
		t.Fatal("the worker goroutine did not exit after Close's context ended")
	}

	sink.mu.Lock()
	dropped := sink.conn == nil
	sink.mu.Unlock()

	if !dropped {
		t.Fatal("the broken connection was kept; the next delivery would reuse it")
	}

	redeliverCtx, redeliverCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer redeliverCancel()

	err = sink.Deliver(redeliverCtx, &Event{OperationID: "op-after", Action: "container.restart"})
	if err != nil {
		t.Fatalf("the next delivery failed: %v", err)
	}

	select {
	case second := <-accepted:
		second.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("the next delivery did not redial")
	}
}
