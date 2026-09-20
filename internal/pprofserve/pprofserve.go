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

// Package pprofserve is the profiling listener both binaries share, for measuring where a
// controller or an agent spends its time.
//
// Nothing here is linked into a release build: only the pprof-tagged files under cmd/ import this
// package, so a binary built without that tag has no listener at all. See
// docs/engineering/health-audit.md for the build and capture recipe.
//
// That is a statement about the listener, not about the pprof handlers. The controller already
// links net/http/pprof through go-chi's middleware package, whose init registers those handlers on
// http.DefaultServeMux — which the controller never serves. It is also why Start builds its own
// mux: publishing onto the default one would put the endpoints wherever that mux is reachable,
// which is a decision this package does not get to make for its importers.
//
// The listener is deliberately not wired through internal/config: it is a debugging tool, not a
// product surface, and a key in the config schema would be a documented, supported way to expose
// process memory over the network. An environment variable that only a specially built binary
// reads is the smaller promise.
package pprofserve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/leinardi/runhold/internal/logger"
)

// AddrEnv names the environment variable that turns the listener on. Unset means no listener.
const AddrEnv = "RUNHOLD_PPROF_ADDR"

const (
	// readHeaderTimeout bounds a client that opens a connection and then sends nothing.
	readHeaderTimeout = 10 * time.Second
	// shutdownTimeout bounds the wait for in-flight profile requests when the process is stopping.
	// A CPU profile can legitimately run for minutes, and a debugging listener must not be what
	// keeps a controller from exiting, so the wait is short and the request is dropped.
	shutdownTimeout = 5 * time.Second
	maxPort         = 65535
)

// ErrHostRequired and the sentinels beside it are why an address is refused. The listener speaks
// unauthenticated process internals — heap contents, goroutine stacks, command line — so every
// address that is not provably local is refused rather than adjusted, an omitted host included:
// an empty host binds every interface.
var (
	ErrHostRequired    = errors.New("host must be named explicitly")
	ErrHostNotIP       = errors.New("host must be a literal IP address, not a name")
	ErrHostNotLoopback = errors.New("host must be a loopback address")
	ErrPortInvalid     = errors.New("port must be a number between 1 and 65535")
)

// ValidateAddr reports whether addr may be listened on, and fails closed on everything else.
//
// A hostname is refused rather than resolved: "localhost" is whatever the host's resolver says it
// is, so accepting names would make the loopback guarantee depend on /etc/hosts. The empty host of
// ":6060" is refused for the same reason it is convenient — it binds every interface.
func ValidateAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("pprof address %q: %w", addr, err)
	}

	if host == "" {
		return fmt.Errorf("pprof address %q: %w", addr, ErrHostRequired)
	}

	hostIP, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("pprof address %q: %w", addr, ErrHostNotIP)
	}

	if !hostIP.IsLoopback() {
		return fmt.Errorf("pprof address %q: %w", addr, ErrHostNotLoopback)
	}

	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > maxPort {
		return fmt.Errorf("pprof address %q: %w", addr, ErrPortInvalid)
	}

	return nil
}

// StartFromEnv starts the listener on the address in AddrEnv, and does nothing when it is unset.
func StartFromEnv(ctx context.Context) error {
	addr := os.Getenv(AddrEnv)
	if addr == "" {
		return nil
	}

	return Start(ctx, addr)
}

// Start validates addr, binds it, and serves the pprof endpoints until ctx is done.
//
// Binding happens here rather than inside the serving goroutine so that a refused or already-taken
// address is an error the caller returns from startup, where the operator sees it. An init() could
// only panic or log, and a listener that silently failed to start is the worst outcome: the
// measurement it was built for would be attributed to a process nobody could profile.
//
// The handlers are registered explicitly on this mux rather than by serving http.DefaultServeMux,
// which is shared process-wide and which, in the controller, a dependency has already registered
// pprof onto.
func Start(ctx context.Context, addr string) error {
	err := ValidateAddr(addr)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	var listenCfg net.ListenConfig

	listener, err := listenCfg.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on pprof address %q: %w", addr, err)
	}

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: readHeaderTimeout}

	go func() {
		serveErr := srv.Serve(listener)
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			logger.L().Error("pprof listener stopped", slog.String("error", serveErr.Error()))
		}
	}()

	// The drain runs on ctx stripped of its cancellation: the context that ended is exactly the one
	// that told us to stop, so draining on it would cancel the drain before it began.
	go func() {
		<-ctx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()

		shutdownErr := srv.Shutdown(shutdownCtx)
		if shutdownErr != nil {
			logger.L().Warn("pprof listener shutdown", slog.String("error", shutdownErr.Error()))
		}
	}()

	// Warn, not Info: a process serving its own memory over a socket should say so at a level the
	// operator is reading.
	logger.L().Warn("pprof listener enabled", slog.String("addr", listener.Addr().String()))

	return nil
}
