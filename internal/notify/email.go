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

package notify

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

const emailChannelName = "email"

// EmailChannel delivers notifications as plain-text email over SMTP with opportunistic STARTTLS
// (notifications.md "Notification Channels"). Auth is skipped when no password is configured,
// matching relays that only require network-level trust.
type EmailChannel struct {
	host     string
	port     int
	from     string
	to       []string
	password string
	timeout  time.Duration
}

// NewEmailChannel builds an EmailChannel from config, reading the SMTP password from
// cfg.PasswordFile when set (notifications.md "Security": secrets via Docker secrets, never
// inline).
func NewEmailChannel(cfg *config.EmailChannelConfig, timeout time.Duration) (*EmailChannel, error) {
	password, err := readSecretFile(cfg.PasswordFile)
	if err != nil {
		return nil, fmt.Errorf("email channel: %w", err)
	}

	return &EmailChannel{
		host:     cfg.SMTPHost,
		port:     cfg.SMTPPort,
		from:     cfg.From,
		to:       cfg.To,
		password: password,
		timeout:  channelTimeout(timeout),
	}, nil
}

// Name implements Channel.
func (*EmailChannel) Name() string { return emailChannelName }

// Send implements Channel. It dials the configured SMTP host, upgrades to TLS via STARTTLS when
// the server advertises it, authenticates when a password is configured, and sends note as a
// plain-text message to every configured recipient.
func (ch *EmailChannel) Send(ctx context.Context, note *Notification) error {
	sendCtx, cancel := context.WithTimeout(ctx, ch.timeout)
	defer cancel()

	addr := net.JoinHostPort(ch.host, strconv.Itoa(ch.port))

	dialer := net.Dialer{}

	conn, err := dialer.DialContext(sendCtx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial smtp %s: %w", addr, err)
	}

	// net/smtp has no context-aware API: every call below (greeting read, EHLO, STARTTLS, AUTH,
	// MAIL/RCPT/DATA, QUIT) blocks on conn's Read/Write with no deadline of its own. Closing conn
	// when sendCtx ends is what makes those calls respect ch.timeout (and ctx cancellation)
	// instead of hanging until the remote end acts or the OS TCP timeout fires.
	stopTimeout := context.AfterFunc(sendCtx, func() { conn.Close() })
	defer stopTimeout()

	client, err := smtp.NewClient(conn, ch.host)
	if err != nil {
		conn.Close()

		return fmt.Errorf("smtp client %s: %w", addr, err)
	}
	defer client.Close()

	err = ch.startTLS(client)
	if err != nil {
		return err
	}

	err = ch.authenticate(client)
	if err != nil {
		return err
	}

	return ch.deliver(client, note)
}

// startTLS upgrades the connection when the server advertises STARTTLS. Servers reachable only
// over a trusted private network (e.g. same Docker network as an internal relay) may not offer it,
// so its absence is not an error.
func (ch *EmailChannel) startTLS(client *smtp.Client) error {
	ok, _ := client.Extension("STARTTLS")
	if !ok {
		return nil
	}

	err := client.StartTLS(&tls.Config{ServerName: ch.host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return fmt.Errorf("smtp starttls %s: %w", ch.host, err)
	}

	return nil
}

func (ch *EmailChannel) authenticate(client *smtp.Client) error {
	if ch.password == "" {
		return nil
	}

	err := client.Auth(smtp.PlainAuth("", ch.from, ch.password, ch.host))
	if err != nil {
		return fmt.Errorf("smtp auth %s: %w", ch.host, err)
	}

	return nil
}

func (ch *EmailChannel) deliver(client *smtp.Client, note *Notification) error {
	err := client.Mail(ch.from)
	if err != nil {
		return fmt.Errorf("smtp mail from %s: %w", ch.from, err)
	}

	for _, rcpt := range ch.to {
		err = client.Rcpt(rcpt)
		if err != nil {
			return fmt.Errorf("smtp rcpt to %s: %w", rcpt, err)
		}
	}

	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}

	_, err = writer.Write([]byte(ch.message(note)))
	if err != nil {
		writer.Close()

		return fmt.Errorf("smtp write body: %w", err)
	}

	err = writer.Close()
	if err != nil {
		return fmt.Errorf("smtp close body: %w", err)
	}

	err = client.Quit()
	if err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}

	return nil
}

// message renders note as an RFC 5322 plain-text message.
func (ch *EmailChannel) message(note *Notification) string {
	var body strings.Builder

	fmt.Fprintf(&body, "From: %s\r\n", ch.from)
	fmt.Fprintf(&body, "To: %s\r\n", strings.Join(ch.to, ", "))
	fmt.Fprintf(&body, "Subject: runhold: %s\r\n", note.Event)
	body.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	body.WriteString("\r\n")
	body.WriteString(notificationBody(note))
	body.WriteString("\r\n")

	return body.String()
}
