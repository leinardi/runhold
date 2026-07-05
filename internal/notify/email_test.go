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

package notify_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/notify"
)

const (
	rsaKeyBits    = 2048
	certSerialBig = 1
)

// fakeSMTPServer is a minimal, single-connection-at-a-time SMTP server for exercising EmailChannel
// end to end: EHLO/STARTTLS/AUTH/MAIL/RCPT/DATA. It records the envelope and body of the last
// message it accepted.
type fakeSMTPServer struct {
	listener  net.Listener
	tlsConfig *tls.Config // nil disables the STARTTLS extension

	mu       sync.Mutex
	mailFrom string
	rcptTo   []string
	body     string
	authSeen bool
}

func newFakeSMTPServer(t *testing.T, offerStartTLS bool) *fakeSMTPServer {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	server := &fakeSMTPServer{listener: listener}

	if offerStartTLS {
		server.tlsConfig = generateTestTLSConfig(t)
	}

	go server.serve()

	t.Cleanup(func() { listener.Close() })

	return server
}

func (server *fakeSMTPServer) port() int {
	tcpAddr, ok := server.listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0
	}

	return tcpAddr.Port
}

func (server *fakeSMTPServer) serve() {
	for {
		conn, err := server.listener.Accept()
		if err != nil {
			return
		}

		server.handleConn(conn)
	}
}

// handleConn runs one scripted SMTP conversation: EHLO, optional STARTTLS, optional AUTH,
// MAIL/RCPT/DATA, QUIT. Each verb's handling lives in its own method so this stays a plain dispatch
// loop.
func (server *fakeSMTPServer) handleConn(conn net.Conn) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	fmt.Fprint(conn, "220 fake.smtp ESMTP\r\n")

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}

		line = strings.TrimRight(line, "\r\n")

		var ok bool

		conn, reader, ok = server.dispatch(conn, reader, line)
		if !ok {
			return
		}
	}
}

// dispatch handles one SMTP line and returns the (possibly TLS-upgraded) connection/reader to keep
// using, plus whether the conversation should continue.
func (server *fakeSMTPServer) dispatch(
	conn net.Conn, reader *bufio.Reader, line string,
) (net.Conn, *bufio.Reader, bool) {
	switch {
	case strings.HasPrefix(line, "EHLO"):
		server.handleEHLO(conn)
	case strings.HasPrefix(line, "STARTTLS"):
		return server.handleSTARTTLS(conn)
	case strings.HasPrefix(line, "AUTH"):
		server.handleAUTH(conn)
	case strings.HasPrefix(line, "MAIL FROM:"):
		server.handleMAILFROM(conn, line)
	case strings.HasPrefix(line, "RCPT TO:"):
		server.handleRCPTTO(conn, line)
	case strings.HasPrefix(line, "DATA"):
		server.handleDATA(conn, reader)
	case strings.HasPrefix(line, "QUIT"):
		fmt.Fprint(conn, "221 Bye\r\n")

		return conn, reader, false
	default:
		fmt.Fprint(conn, "500 unrecognized command\r\n")
	}

	return conn, reader, true
}

func (server *fakeSMTPServer) handleEHLO(conn net.Conn) {
	if server.tlsConfig != nil {
		fmt.Fprint(conn, "250-fake.smtp\r\n250 STARTTLS\r\n")

		return
	}

	fmt.Fprint(conn, "250 fake.smtp\r\n")
}

func (server *fakeSMTPServer) handleSTARTTLS(conn net.Conn) (net.Conn, *bufio.Reader, bool) {
	fmt.Fprint(conn, "220 2.0.0 ready to start TLS\r\n")

	tlsConn := tls.Server(conn, server.tlsConfig)

	err := tlsConn.HandshakeContext(context.Background())
	if err != nil {
		return conn, nil, false
	}

	return tlsConn, bufio.NewReader(tlsConn), true
}

func (server *fakeSMTPServer) handleAUTH(conn net.Conn) {
	server.mu.Lock()
	server.authSeen = true
	server.mu.Unlock()

	fmt.Fprint(conn, "235 2.7.0 authenticated\r\n")
}

func (server *fakeSMTPServer) handleMAILFROM(conn net.Conn, line string) {
	server.mu.Lock()
	server.mailFrom = line
	server.mu.Unlock()

	fmt.Fprint(conn, "250 OK\r\n")
}

func (server *fakeSMTPServer) handleRCPTTO(conn net.Conn, line string) {
	server.mu.Lock()
	server.rcptTo = append(server.rcptTo, line)
	server.mu.Unlock()

	fmt.Fprint(conn, "250 OK\r\n")
}

// handleDATA reads the message body up to the terminating "." line.
func (server *fakeSMTPServer) handleDATA(conn net.Conn, reader *bufio.Reader) {
	fmt.Fprint(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")

	var data strings.Builder

	for {
		dataLine, err := reader.ReadString('\n')
		if err != nil {
			return
		}

		if dataLine == ".\r\n" {
			break
		}

		data.WriteString(dataLine)
	}

	server.mu.Lock()
	server.body = data.String()
	server.mu.Unlock()

	fmt.Fprint(conn, "250 OK\r\n")
}

func (server *fakeSMTPServer) snapshot() (mailFrom string, rcptTo []string, body string) {
	server.mu.Lock()
	defer server.mu.Unlock()

	return server.mailFrom, append([]string(nil), server.rcptTo...), server.body
}

func (server *fakeSMTPServer) sawAuth() bool {
	server.mu.Lock()
	defer server.mu.Unlock()

	return server.authSeen
}

// generateTestTLSConfig builds a throwaway self-signed certificate so the fake SMTP server can
// exercise EmailChannel's STARTTLS upgrade.
func generateTestTLSConfig(t *testing.T) *tls.Config {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, rsaKeyBits)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(certSerialBig),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}

	return &tls.Config{Certificates: []tls.Certificate{cert}}
}

func testEmailConfig(server *fakeSMTPServer, passwordFile string) *config.EmailChannelConfig {
	return &config.EmailChannelConfig{
		SMTPHost:     "127.0.0.1",
		SMTPPort:     server.port(),
		From:         "runhold@example.com",
		To:           []string{"admin@example.com"},
		PasswordFile: passwordFile,
	}
}

// TestEmailChannel_SendStartTLSVerificationFailureReturnsError locks in that EmailChannel performs
// real certificate verification during STARTTLS rather than silently downgrading — a relay
// presenting a self-signed/untrusted certificate must fail loudly, not send in the clear.
func TestEmailChannel_SendStartTLSVerificationFailureReturnsError(t *testing.T) {
	t.Parallel()

	server := newFakeSMTPServer(t, true)

	channel, err := notify.NewEmailChannel(testEmailConfig(server, ""), time.Second)
	if err != nil {
		t.Fatalf("NewEmailChannel: %v", err)
	}

	err = channel.Send(
		context.Background(),
		&notify.Notification{Event: notify.EventPruneCompleted},
	)
	if err == nil {
		t.Fatal("Send: want error for an untrusted STARTTLS certificate, got nil")
	}
}

func TestEmailChannel_SendWithoutStartTLSSupport(t *testing.T) {
	t.Parallel()

	server := newFakeSMTPServer(t, false)

	channel, err := notify.NewEmailChannel(testEmailConfig(server, ""), time.Second)
	if err != nil {
		t.Fatalf("NewEmailChannel: %v", err)
	}

	err = channel.Send(context.Background(), &notify.Notification{
		Event:   notify.EventPruneCompleted,
		Summary: "prune reclaimed 1.2GB",
		Link:    "/maintenance/prune?runId=1",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	mailFrom, rcptTo, body := server.snapshot()

	if !strings.Contains(mailFrom, "runhold@example.com") {
		t.Errorf("mailFrom = %q, want it to contain the From address", mailFrom)
	}

	if len(rcptTo) != 1 || !strings.Contains(rcptTo[0], "admin@example.com") {
		t.Errorf("rcptTo = %v, want it to contain the To address", rcptTo)
	}

	if !strings.Contains(body, "prune reclaimed 1.2GB") ||
		!strings.Contains(body, "/maintenance/prune?runId=1") {
		t.Errorf("body = %q, want summary and link", body)
	}
}

func TestEmailChannel_SendAuthenticatesWhenPasswordConfigured(t *testing.T) {
	t.Parallel()

	server := newFakeSMTPServer(t, false)

	passwordFile := filepath.Join(t.TempDir(), "password")

	err := os.WriteFile(passwordFile, []byte("hunter2\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	channel, err := notify.NewEmailChannel(testEmailConfig(server, passwordFile), time.Second)
	if err != nil {
		t.Fatalf("NewEmailChannel: %v", err)
	}

	err = channel.Send(
		context.Background(),
		&notify.Notification{Event: notify.EventPruneCompleted},
	)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	if !server.sawAuth() {
		t.Error("server never saw an AUTH command, want EmailChannel to authenticate")
	}
}

func TestEmailChannel_SendUnreachableHostReturnsError(t *testing.T) {
	t.Parallel()

	channel, err := notify.NewEmailChannel(&config.EmailChannelConfig{
		SMTPHost: "127.0.0.1",
		SMTPPort: 1,
		From:     "runhold@example.com",
		To:       []string{"admin@example.com"},
	}, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("NewEmailChannel: %v", err)
	}

	err = channel.Send(context.Background(), &notify.Notification{Event: notify.EventPruneFailed})
	if err == nil {
		t.Fatal("Send: want error for an unreachable host, got nil")
	}
}

// TestEmailChannel_SendTimesOutWhenServerHangsAfterConnect locks in that ch.timeout bounds the
// whole SMTP conversation, not just the initial TCP dial: net/smtp has no context support, so a
// server that accepts the connection and then never speaks must still be cut off by the configured
// timeout instead of hanging until the remote end acts or the OS TCP timeout fires (minutes later).
func TestEmailChannel_SendTimesOutWhenServerHangsAfterConnect(t *testing.T) {
	t.Parallel()

	const sendTimeout = 100 * time.Millisecond

	const timeoutSlack = 2 * time.Second

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	t.Cleanup(func() { listener.Close() })

	acceptedConn := make(chan net.Conn, 1)

	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			acceptedConn <- conn
		}
	}()

	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("listener address is not TCP")
	}

	channel, err := notify.NewEmailChannel(&config.EmailChannelConfig{
		SMTPHost: "127.0.0.1",
		SMTPPort: tcpAddr.Port,
		From:     "runhold@example.com",
		To:       []string{"admin@example.com"},
	}, sendTimeout)
	if err != nil {
		t.Fatalf("NewEmailChannel: %v", err)
	}

	start := time.Now()

	err = channel.Send(context.Background(), &notify.Notification{Event: notify.EventPruneFailed})

	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Send: want error when the server accepts but never speaks SMTP, got nil")
	}

	if elapsed > timeoutSlack {
		t.Errorf("Send took %s, want it bounded by the %s configured timeout", elapsed, sendTimeout)
	}

	conn := <-acceptedConn

	conn.Close()
}

func TestEmailChannel_SendMissingPasswordFileReturnsError(t *testing.T) {
	t.Parallel()

	_, err := notify.NewEmailChannel(&config.EmailChannelConfig{
		SMTPHost:     "127.0.0.1",
		PasswordFile: filepath.Join(t.TempDir(), "missing"),
	}, time.Second)
	if err == nil {
		t.Fatal("NewEmailChannel: want error for a missing password file, got nil")
	}

	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("NewEmailChannel error = %v, want it to wrap os.ErrNotExist", err)
	}
}

func TestEmailChannel_Name(t *testing.T) {
	t.Parallel()

	channel, err := notify.NewEmailChannel(
		&config.EmailChannelConfig{SMTPHost: "127.0.0.1"},
		time.Second,
	)
	if err != nil {
		t.Fatalf("NewEmailChannel: %v", err)
	}

	if channel.Name() != "email" {
		t.Errorf("Name() = %q, want %q", channel.Name(), "email")
	}
}
