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

// Package dispatcher routes controller→agent action requests over the hub.
package dispatcher

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	defaultActionTimeout = 30 * time.Second
	resultChanSize       = 1
)

// ComposeRefreshTimeout is the dispatcher timeout for a Compose digest refresh, and the only action
// that does not use the 30-second default.
//
// It is raised well above the default rather than the operation being squeezed under it. A cold
// multi-layer pull is genuinely slow, and the dispatcher sends no cancellation — it simply stops
// waiting — so a controller deadline that fired first would record a timeout while `compose up` was
// still pulling and recreating. That is the worst available outcome: a failure reported over a
// mutation still in flight.
//
// The ladder it belongs to, innermost first:
//
//	preflight + CLI budget + postcondition wait  <  agent budget  <  this  <  IntentExpiry
//	   30 s        10 min           2 min                13 min       14 min      15 min
//
// Above the agent's own budget, so the agent — which can look at the node afterwards and say what
// happened — is what decides the operation is over. Below the intent expiry, so the sweep never
// settles an action that is still live. The inner rungs are composecli.AgentBudget and the
// constants beside it.
const ComposeRefreshTimeout = 14 * time.Minute

// Asserted at compile time rather than documented and hoped for: converting a negative constant to
// an unsigned type does not compile, so an edit that raised this past the intent expiry — which
// would let the sweep settle an action still running — fails the build.
const _ = uint64(IntentExpiry - ComposeRefreshTimeout)

// ErrAgentTimeout is returned when the agent does not reply within the action timeout.
var ErrAgentTimeout = errors.New("agent action timed out")

// ErrDispatchCanceled is returned when the caller's context ended — canceled, or its own deadline
// passed — before the agent replied.
//
// It exists because the wait ends for two unrelated reasons and one name for both blames the wrong
// party. A timeout is the agent's: it was asked and did not answer within its budget. Everything
// this sentinel covers is the caller's: a browser leaving a detail page aborts its in-flight reads
// a few milliseconds after they were sent, and a caller that gave itself less time than the action
// budget runs out of it while the agent is still well inside its own. Reporting either as an agent
// timeout puts a node fault in the log for something the node did nothing wrong in.
//
// The returned error wraps the context's own error, so a handler can still tell an abandoned
// request (context.Canceled) from one whose deadline it set itself (context.DeadlineExceeded).
var ErrDispatchCanceled = errors.New("dispatch canceled before agent replied")

// ErrTargetBusy is returned when another operation already holds the target's dispatch lease.
// Handlers turn it into 409 Conflict naming the holder.
var ErrTargetBusy = db.ErrTargetBusy

// ErrTargetQuarantined is returned when the target's last outcome was indeterminate and no
// operator has acknowledged it. The mutation may still be in flight, so dispatching again could
// run a second one concurrently with the first.
var ErrTargetQuarantined = errors.New("target is quarantined pending acknowledgement")

// ErrAuditIncomplete is returned when the mutation was performed but its outcome could not be
// recorded. The caller must not retry: the response says mutationPerformed, and the sweep settles
// the intent that is still holding the lease.
var ErrAuditIncomplete = errors.New("mutation performed but its record is incomplete")

// IncompleteRecordError carries the operation whose record did not land.
//
// The operation ID is the one field the 207 response tells a client to trust, so it travels as a
// field rather than as text inside a message: any later wrapping that appends to the message would
// silently corrupt an ID recovered by string-splitting.
type IncompleteRecordError struct {
	OperationID string
}

func (e *IncompleteRecordError) Error() string {
	return ErrAuditIncomplete.Error() + ": " + e.OperationID
}

// Unwrap lets errors.Is(err, ErrAuditIncomplete) keep working for callers that only care which
// kind of failure this is.
func (*IncompleteRecordError) Unwrap() error { return ErrAuditIncomplete }

// Options carries the parameters for a single dispatched action.
type Options struct {
	AgentID string
	Action  wire.ActionType
	// TargetID is the target's identity for the dispatch lease, the quarantine and the audit row.
	// It must be unique per real-world object across the whole cluster.
	TargetID string
	// WireTargetID is what the agent is asked to act on, when that differs from TargetID. Volumes
	// are the case it exists for: a volume's identity is (name, node), but the agent that owns the
	// node only needs the name — and if the lease used the bare name, two nodes each holding a
	// volume called "data" would share one lease and one quarantine, so removing one would block
	// the other and acknowledging either would unblock both. Empty means "same as TargetID".
	WireTargetID string
	TargetType   audit.TargetType
	TargetName   string
	NodeID       string
	PrevState    string
	Params       map[string]string
	// ComposeRefresh is the typed binding a Compose digest refresh carries, and is nil for every
	// other action.
	ComposeRefresh *wire.ComposeRefreshRequest
	Timeout        time.Duration // 0 uses defaultActionTimeout

	// QuarantineOnIndeterminate blocks further dispatch against this target when the outcome is
	// indeterminate. Per-action policy, not a global rule: a Compose refresh must quarantine
	// because `up` creates and recreates, while an action whose repetition is harmless need not.
	QuarantineOnIndeterminate bool

	// ReadOnly marks an action that changes nothing on the node -- the inspects, which are audited
	// (an operator reading a spec is worth recording) but must not take the dispatch lease.
	//
	// A read taking the lease would be wrong in every direction: two operators inspecting one
	// container would 409 each other, an open inspect would block a restart of its target, a
	// quarantined target could not be inspected at all -- which is exactly the diagnostic needed
	// before acknowledging one -- and an inspect that timed out would be recorded as
	// `indeterminate`, claiming a mutation may have happened when none was even attempted.
	//
	// It defaults to false so a new mutating action is guarded unless someone deliberately says
	// otherwise.
	ReadOnly bool
}

// wireTarget is what the agent acts on: WireTargetID when the caller distinguishes it from the
// leased identity, and TargetID otherwise.
func (o *Options) wireTarget() string {
	if o.WireTargetID != "" {
		return o.WireTargetID
	}

	return o.TargetID
}

// AuditPublisher is notified of each audit event this dispatcher appends.
//
// It does NOT write the event: the append happens inside the claim-append-delete transaction, so
// that exactly one event exists per operation even when a completing action races the sweep. This
// hook is only how the browser event stream learns about it — publication is part of the sequence
// the operation context owns, so it must not be skipped when the caller disconnects either.
type AuditPublisher interface {
	PublishAudit(evt *audit.Event)
}

// Runner is the one call the handler packages that dispatch a single action make (resourceremove,
// inspectdispatch). An interface rather than *Dispatcher so a handler test can answer the dispatch
// without a hub. Satisfied by *Dispatcher.
type Runner interface {
	Run(ctx context.Context, opts *Options) (wire.ActionResultPayload, error)
}

// Dispatcher sends action.request envelopes to agents via the hub and waits for results.
type Dispatcher struct {
	hub *hub.Hub
	// publisher may be nil; a dispatcher with no publisher records everything and simply
	// announces nothing.
	publisher AuditPublisher
	// queries owns the action lifecycle tables. Run refuses to dispatch without it, because an
	// unrecordable mutation must not happen.
	queries *db.Queries
}

// New creates a Dispatcher.
func New(agentHub *hub.Hub, publisher AuditPublisher, queries *db.Queries) *Dispatcher {
	return &Dispatcher{
		hub:       agentHub,
		publisher: publisher,
		queries:   queries,
	}
}

// Run dispatches an action to the target agent, records exactly one audit event for it, and
// returns the result.
//
// It is Begin and Wait, called in order: the claim that guards the target, then the part that takes
// time. Callers that must answer a client before the operation finishes call the two themselves —
// see Begin — and everything else uses this.
func (disp *Dispatcher) Run(ctx context.Context, opts *Options) (wire.ActionResultPayload, error) {
	pending, err := disp.Begin(ctx, opts)
	if err != nil {
		return wire.ActionResultPayload{}, err
	}

	return pending.Wait()
}

// PendingAction is a claimed action: its target is guarded and its audit row is spoken for, and
// what remains is the part that takes time.
//
// It exists for the one caller whose operation outlives its request. A Compose refresh can run for
// minutes, so its HTTP handler answers as soon as the action is admitted — and an answer is only
// worth anything if the guards have already run. Splitting the claim from the wait is what lets a
// blocked target be a 409 instead of an "accepted" that quietly did nothing.
type PendingAction struct {
	disp      *Dispatcher
	opts      *Options
	operation *opctx.Op
	intent    *db.ActionIntent
	startedAt time.Time
	// OperationID is the audit row this action will settle into. Known before the agent is even
	// contacted, so a caller can hand it to a client that will follow the outcome there.
	OperationID string
}

// Begin claims the target and reserves the operation, without contacting the agent.
//
// Everything that can refuse the action happens here: the quarantine that blocks a target whose
// last outcome was never resolved, and the lease that blocks one whose current action is still in
// flight. Both are fast, local writes, which is why a caller can afford to do them before
// answering its own client.
//
// The returned PendingAction owns an operation context detached from ctx, and Wait must be called
// — it is what releases the lease and appends the audit event. A claim nobody waits on leaves the
// target leased until the sweep settles it.
//
//nolint:contextcheck // detaching from the caller's context is the point, not an oversight.
func (disp *Dispatcher) Begin(ctx context.Context, opts *Options) (*PendingAction, error) {
	if disp.queries == nil {
		return nil, errNoLifecycleStore
	}

	operationID := uuid.New().String()
	startedAt := time.Now().UTC()

	operation := opctx.Detach(ctx, OperationBudgetFor(opts.Timeout))

	// Quarantine and lease are both checked before dispatch. Quarantine covers a target whose
	// previous outcome was never resolved; the lease covers one whose current action is still in
	// flight. Between them there is no window in which a target is unguarded. Neither applies to a
	// read: it changes nothing, so there is nothing to serialize and nothing to be blocked from.
	if !opts.ReadOnly {
		err := disp.checkQuarantine(operation.Ctx, opts)
		if err != nil {
			operation.Cancel()

			return nil, err
		}
	}

	intent := &db.ActionIntent{
		OperationID: operationID,
		Trigger:     string(operation.Trigger),
		Actor:       operation.Actor,
		TargetType:  string(opts.TargetType),
		TargetID:    opts.TargetID,
		TargetName:  nullString(opts.TargetName),
		NodeID:      nullString(opts.NodeID),
		Action:      string(opts.Action),
		PrevState:   nullString(opts.PrevState),
		RunID:       nullString(operation.RunID),
		StartedAt:   startedAt,
	}

	if !opts.ReadOnly {
		err := disp.queries.AcquireActionIntent(operation.Ctx, intent)
		if err != nil {
			busy := disp.describeBusy(operation.Ctx, opts, err)

			operation.Cancel()

			return nil, busy
		}
	}

	return &PendingAction{
		disp:        disp,
		opts:        opts,
		operation:   operation,
		intent:      intent,
		startedAt:   startedAt,
		OperationID: operationID,
	}, nil
}

// Wait sends the action, waits for the agent, and settles the outcome.
//
// It uses the operation's own context rather than any caller's: a browser that disconnects must not
// cancel a mutation already in flight, which is the defect this whole path exists to fix.
func (pending *PendingAction) Wait() (wire.ActionResultPayload, error) {
	disp, opts := pending.disp, pending.opts

	defer pending.operation.Cancel()

	result, exchangeErr := disp.exchange(pending.operation.Ctx, &exchangeRequest{
		operationID:    pending.OperationID,
		startedAt:      pending.startedAt,
		agentID:        opts.AgentID,
		action:         opts.Action,
		targetID:       opts.wireTarget(),
		params:         opts.Params,
		composeRefresh: opts.ComposeRefresh,
		timeout:        opts.Timeout,
	})

	outcome := classifyOutcome(result, exchangeErr, opts.ReadOnly)

	settleErr := disp.settle(pending.operation, opts, pending.intent, outcome)

	recordActionMetric(opts.Action, outcome.result)

	if settleErr != nil {
		// The mutation may well have happened; only its record did not land. Say so rather than
		// reporting a plain failure the caller would reasonably retry.
		logger.L().Error("dispatcher: settling action failed",
			slog.String("operation_id", pending.OperationID),
			slog.String("err", settleErr.Error()),
		)

		return wire.ActionResultPayload{}, &IncompleteRecordError{OperationID: pending.OperationID}
	}

	if exchangeErr != nil {
		return wire.ActionResultPayload{}, wrapExchangeErr(opts.AgentID, exchangeErr)
	}

	return result, nil
}

// settleHeadroom is what the operation gets on top of the time it may wait for the agent.
//
// The wait is not the whole operation: the outcome still has to be classified, the audit event
// appended and any quarantine written, all on this same context. Without headroom the settle would
// run on a context that expired at the very moment the wait gave up — losing the record of the one
// outcome most worth recording, since a wait that ran out is exactly the case that quarantines a
// target.
const settleHeadroom = 30 * time.Second

// OperationBudgetFor bounds a detached operation, sized from what it is allowed to wait for.
//
// The default backstop is far shorter than the longest action this dispatcher sends: a Compose
// refresh may wait 14 minutes for a cold pull, and an operation context that expired at five would
// stop waiting early, record a successful refresh as indeterminate, quarantine its target, and then
// fail to write even that because the settle would run on the same expired context. An action that
// names its own timeout gets a budget built from it; everything else keeps the default.
// It is exported because this rung sits underneath every other one, and a ladder test that could
// not see it would be checking the three documented numbers while missing the one that actually cut
// the operation short.
func OperationBudgetFor(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return 0
	}

	return timeout + settleHeadroom
}

// errNoLifecycleStore guards a Dispatcher built without the lifecycle tables. Refusing is the only
// safe answer: dispatching would perform a mutation with no intent, no lease and no audit trail.
var errNoLifecycleStore = errors.New(
	"dispatcher has no action-lifecycle store; refusing to dispatch",
)

// CallOptions carries the parameters for a read-only agent RPC.
//
// It has no audit fields on purpose: reads are not audited (data-model.md §audit_events), so a
// caller that needs an audit trail is describing a mutation and belongs on Run instead.
type CallOptions struct {
	AgentID  string
	Action   wire.ActionType
	TargetID string
	Params   map[string]string
	Timeout  time.Duration // 0 uses defaultActionTimeout
}

// Call dispatches a read-only action to the target agent and returns the result without
// recording an audit event. Use it only for actions that cannot change engine state; anything
// that mutates must go through Run so the operation lands in the audit log.
func (disp *Dispatcher) Call(
	ctx context.Context,
	opts *CallOptions,
) (wire.ActionResultPayload, error) {
	result, err := disp.exchange(ctx, &exchangeRequest{
		operationID: uuid.New().String(),
		startedAt:   time.Now().UTC(),
		agentID:     opts.AgentID,
		action:      opts.Action,
		targetID:    opts.TargetID,
		params:      opts.Params,
		timeout:     opts.Timeout,
	})
	if err != nil {
		return wire.ActionResultPayload{}, wrapExchangeErr(opts.AgentID, err)
	}

	return result, nil
}

// actionOutcome is the decided result of one exchange.
type actionOutcome struct {
	result       audit.Result
	errorDetails string
}

// classifyOutcome maps an exchange into the audited outcome vocabulary.
//
// A timeout on a mutation is `indeterminate`, not `failure`: the agent stopped answering, which
// says nothing about whether the daemon carried out the mutation. Calling that a failure would
// tell an operator the action did not happen, when Runhold does not know that.
//
// A timeout on a read is a plain failure, and the distinction is not cosmetic: `indeterminate`
// means "a mutation may have taken effect", which is never true of an inspect.
//
// A cancellation is classified the same way and recorded under its own detail. An audited action
// waits on its own detached operation context, so this is not reachable from a client hanging up —
// but if a wait ever does end that way, a mutation already sent is in exactly the state a timeout
// leaves it in, and the detail is what keeps the audit row from claiming the agent was slow.
func classifyOutcome(result wire.ActionResultPayload, err error, readOnly bool) actionOutcome {
	switch {
	case errors.Is(err, ErrAgentTimeout):
		return unansweredOutcome(readOnly, string(wire.ErrorCodeTimeout))
	case errors.Is(err, ErrDispatchCanceled):
		return unansweredOutcome(readOnly, canceledDetail)
	case err != nil:
		// The send itself failed, so nothing reached the agent and nothing was mutated.
		return actionOutcome{
			result:       audit.ResultFailure,
			errorDetails: "send to agent: " + err.Error(),
		}
	default:
		res, details := auditOutcome(result)

		return actionOutcome{result: res, errorDetails: details}
	}
}

// canceledDetail records a wait that ended because its context was canceled rather than because the
// agent ran out of time. It is not a wire.ErrorCode: no agent ever reports it, the controller
// decides it.
const canceledDetail = "canceled"

// unansweredOutcome classifies a wait that ended with no answer from the agent. A mutation is
// indeterminate — it may have been carried out — while a read, which changed nothing, is a plain
// failure.
func unansweredOutcome(readOnly bool, details string) actionOutcome {
	result := audit.ResultIndeterminate
	if readOnly {
		result = audit.ResultFailure
	}

	return actionOutcome{result: result, errorDetails: details}
}

// settle records the outcome through the claim-append-delete primitive, adding a quarantine when
// the outcome is indeterminate and this action's policy calls for one.
//
// A read has no intent to claim, so it simply appends its event: there is no lease to release, and
// no second writer (the sweep only ever settles intents) that the claim would have to guard
// against.
func (disp *Dispatcher) settle(
	operation *opctx.Op,
	opts *Options,
	intent *db.ActionIntent,
	outcome actionOutcome,
) error {
	now := time.Now().UTC()

	params := &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID:  intent.OperationID,
			RunID:        intent.RunID,
			Trigger:      intent.Trigger,
			Actor:        intent.Actor,
			TargetType:   intent.TargetType,
			TargetID:     intent.TargetID,
			TargetName:   intent.TargetName,
			NodeID:       intent.NodeID,
			Action:       intent.Action,
			PrevState:    intent.PrevState,
			Result:       string(outcome.result),
			ErrorDetails: nullString(outcome.errorDetails),
			StartedAt:    intent.StartedAt,
			EndedAt:      sqlNullNow(now),
		},
	}

	if outcome.result == audit.ResultIndeterminate && opts.QuarantineOnIndeterminate {
		params.Quarantine = &db.ActionQuarantine{
			TargetType:  intent.TargetType,
			TargetID:    intent.TargetID,
			OperationID: intent.OperationID,
			Reason:      quarantineReasonIndeterminate,
			CreatedAt:   now,
		}
	}

	if opts.ReadOnly {
		err := disp.queries.InsertAuditEvent(operation.Ctx, &params.Audit)
		if err != nil {
			// Logged, never returned: Run turns a settle error into "performed, record incomplete",
			// and every word of that is false for a read. Nothing was mutated, so there is nothing
			// a client must avoid retrying, and no intent exists for the sweep to settle later.
			// Returning it would also throw away the inspect payload the caller asked for.
			logger.L().Error("dispatcher: recording a read failed",
				slog.String("operation_id", intent.OperationID),
				slog.String("action", intent.Action),
				slog.String("err", err.Error()),
			)

			return nil
		}

		disp.publish(intent, opts, outcome, now)

		return nil
	}

	claimed, err := disp.queries.SettleAction(operation.Ctx, params)
	if err != nil {
		return err //nolint:wrapcheck // already contextualized by SettleAction
	}

	if !claimed {
		// The sweep settled this operation first. Its audit event stands; ours would be a second
		// event for one operation, which is precisely what the claim guard prevents. Nothing is
		// published either — the event that exists is not the one we just built.
		logger.L().Warn("dispatcher: intent already settled, outcome not recorded",
			slog.String("operation_id", intent.OperationID),
		)

		return nil
	}

	disp.publish(intent, opts, outcome, now)

	return nil
}

// publish announces the appended event on the browser stream. Only ever called after a successful
// claim, so what it announces is exactly what was written.
func (disp *Dispatcher) publish(
	intent *db.ActionIntent,
	opts *Options,
	outcome actionOutcome,
	endedAt time.Time,
) {
	if disp.publisher == nil {
		return
	}

	disp.publisher.PublishAudit(&audit.Event{
		OperationID:  intent.OperationID,
		RunID:        intent.RunID.String,
		Trigger:      audit.Trigger(intent.Trigger),
		Actor:        intent.Actor,
		TargetType:   opts.TargetType,
		TargetID:     intent.TargetID,
		TargetName:   intent.TargetName.String,
		NodeID:       intent.NodeID.String,
		Action:       intent.Action,
		PrevState:    intent.PrevState.String,
		Result:       outcome.result,
		ErrorDetails: outcome.errorDetails,
		StartedAt:    intent.StartedAt,
		EndedAt:      endedAt,
	})
}

// quarantineReasonIndeterminate is the reason code stored on a quarantine created by an
// indeterminate outcome.
const quarantineReasonIndeterminate = "indeterminate_outcome"

// checkQuarantine refuses dispatch against a target whose previous outcome was never resolved.
func (disp *Dispatcher) checkQuarantine(ctx context.Context, opts *Options) error {
	quarantine, err := disp.queries.GetActionQuarantine(
		ctx, string(opts.TargetType), opts.TargetID,
	)
	if errors.Is(err, db.ErrNoQuarantine) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("check quarantine: %w", err)
	}

	return fmt.Errorf("%w: operation %s (%s)",
		ErrTargetQuarantined, quarantine.OperationID, quarantine.Reason)
}

// describeBusy turns a lease-acquisition failure into an error naming the operation that holds it,
// so a 409 tells the caller what to wait for rather than only that it lost.
func (disp *Dispatcher) describeBusy(ctx context.Context, opts *Options, err error) error {
	if !errors.Is(err, db.ErrTargetBusy) {
		return fmt.Errorf("acquire dispatch lease: %w", err)
	}

	holder, getErr := disp.queries.GetActionIntentByTarget(
		ctx, string(opts.TargetType), opts.TargetID,
	)
	if getErr != nil {
		// The holder settled between the failed insert and this read. Report busy anyway: the
		// caller's own attempt did not dispatch, and retrying is its decision.
		return ErrTargetBusy
	}

	return fmt.Errorf("%w: operation %s (%s) started %s",
		ErrTargetBusy, holder.OperationID, holder.Action,
		holder.StartedAt.Format(time.RFC3339))
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func sqlNullNow(now time.Time) sql.NullTime {
	return sql.NullTime{Time: now, Valid: true}
}

// recordActionMetric counts the dispatched actions that have a canonical metric
// (metrics.md §7.8). Only successful dispatches are counted — a failed restart did not restart
// anything, and the audit event already carries the failure.
func recordActionMetric(action wire.ActionType, result audit.Result) {
	if result != audit.ResultSuccess {
		return
	}

	switch action { //nolint:exhaustive // only the actions with a canonical metric are counted
	case wire.ActionServiceRestart:
		metrics.RecordServiceRestart()
	case wire.ActionServiceRemove:
		metrics.RecordServiceRemoval()
	}
}

// exchangeRequest describes one request/response round trip with an agent.
type exchangeRequest struct {
	operationID    string
	startedAt      time.Time
	agentID        string
	action         wire.ActionType
	targetID       string
	params         map[string]string
	composeRefresh *wire.ComposeRefreshRequest
	timeout        time.Duration
}

// exchange sends the action envelope and waits for the correlated result. It records nothing:
// auditing is the caller's decision, since reads and mutations differ there.
//
// The returned error is ErrAgentTimeout, ErrDispatchCanceled or the raw hub send error, left
// unwrapped so callers can attribute the failure before wrapping it for their own return.
func (disp *Dispatcher) exchange(
	ctx context.Context,
	exc *exchangeRequest,
) (wire.ActionResultPayload, error) {
	timeout := exc.timeout
	if timeout <= 0 {
		timeout = defaultActionTimeout
	}

	req := &wire.ActionRequestPayload{
		OperationID:    exc.operationID,
		Action:         exc.action,
		TargetID:       exc.targetID,
		Params:         exc.params,
		ComposeRefresh: exc.composeRefresh,
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("marshal action request: %w", err)
	}

	// The envelope ID doubles as the correlation key for the pending-result channel.
	envelopeID := exc.operationID
	env := &wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      envelopeID,
		TS:      exc.startedAt,
		Payload: payload,
	}

	resultCh := make(chan wire.ActionResultPayload, resultChanSize)
	disp.hub.RegisterPending(envelopeID, resultCh)

	defer disp.hub.UnregisterPending(envelopeID)

	logger.L().Debug("dispatcher: sending action",
		slog.String("operation_id", exc.operationID),
		slog.String("agent_id", exc.agentID),
		slog.String("action", string(exc.action)),
		slog.String("target_id", exc.targetID),
	)

	err = disp.hub.Send(exc.agentID, env)
	if err != nil {
		return wire.ActionResultPayload{}, err //nolint:wrapcheck // Run needs the bare error to build its audit detail; both callers wrap
	}

	// The action budget is its own timer rather than a context derived from the caller's, so that
	// each way of ending the wait arrives on a channel of its own. A single derived context
	// collapses them into one wakeup that has to be attributed afterwards by reading ctx.Err() —
	// which answers a question asked a moment too late: a caller that goes away just after the
	// budget expired would turn a genuine agent timeout into a cancellation, and a caller whose own
	// deadline expired reports no cancellation at all, so the agent gets blamed for the caller's
	// clock.
	budget := time.NewTimer(timeout)
	defer budget.Stop()

	select {
	case result := <-resultCh:
		logger.L().Debug("dispatcher: received result",
			slog.String("operation_id", exc.operationID),
			slog.String("status", string(result.Status)),
		)

		return result, nil

	case <-budget.C:
		return wire.ActionResultPayload{}, ErrAgentTimeout

	case <-ctx.Done():
		return wire.ActionResultPayload{}, unansweredErr(timerFired(budget), ctx.Err())
	}
}

// timerFired reports whether the timer has already expired, without waiting for it.
func timerFired(timer *time.Timer) bool {
	select {
	case <-timer.C:
		return true
	default:
		return false
	}
}

// unansweredErr names the reason a wait ended with no reply from the agent.
//
// The two reasons are independent events and can both be true at the moment the wait wakes up, at
// which point the select that observed them picks between them at random. Deciding it here makes
// the answer a rule rather than a coin toss.
//
// An expired budget wins: the agent was given its whole budget and did not answer, and that stays
// true whether or not anyone was still waiting for the answer. A caller going away only decides the
// outcome when the agent still had time left — and then both ways a context can end are the
// caller's, not the agent's, since an aborted fetch and an expired caller deadline alike say
// nothing about whether the node was slow.
func unansweredErr(budgetExpired bool, ctxErr error) error {
	if budgetExpired {
		return ErrAgentTimeout
	}

	return fmt.Errorf("%w: %w", ErrDispatchCanceled, ctxErr)
}

// wrapExchangeErr gives exchange's bare errors the caller-facing message, leaving the two decided
// outcomes — ErrAgentTimeout and ErrDispatchCanceled — unwrapped so handlers can keep matching them
// with errors.Is. Wrapping a cancellation in "send action to agent" would be doubly wrong: the send
// succeeded, and the agent is not what went away.
func wrapExchangeErr(agentID string, err error) error {
	if errors.Is(err, ErrAgentTimeout) || errors.Is(err, ErrDispatchCanceled) {
		return err
	}

	return fmt.Errorf("send action to agent %q: %w", agentID, err)
}

// auditOutcome maps an agent's action status onto the audit result and error detail.
//
// An action that reports a terminal state of its own is read from that state instead of from the
// status, because the status cannot carry the distinction: `partial` is both "some instances
// refreshed and some did not" — audited `partial` — and "the agent could not tell what happened" —
// audited `indeterminate`, which is what quarantines the target. Collapsing the two would either
// let an unknown outcome be retried straight into an in-flight daemon operation, or quarantine a
// workload whose state Runhold can see perfectly well.
func auditOutcome(result wire.ActionResultPayload) (outcome audit.Result, errorDetails string) {
	if result.ComposeRefresh != nil {
		return composeAuditResult(result.ComposeRefresh)
	}

	switch result.Status {
	case wire.ActionStatusFailure:
		if result.Error != nil {
			return audit.ResultFailure, result.Error.Message
		}

		return audit.ResultFailure, ""
	case wire.ActionStatusPartial:
		return audit.ResultPartial, ""
	case wire.ActionStatusSuccess:
		return audit.ResultSuccess, ""
	}

	return audit.ResultSuccess, ""
}

// composeAuditResult reads the audit result out of a Compose refresh's own terminal state.
//
// The mapping lives in composecli, beside the postcondition check that produced the
// determination, so the agent's verdict and the controller's record cannot drift apart. A
// determination this build cannot interpret is `indeterminate` rather than a failure: a result it
// cannot read is a result it does not have, and the honest record of that is the one value that
// says so.
func composeAuditResult(
	result *wire.ComposeRefreshResult,
) (outcome audit.Result, errorDetails string) {
	// The refusal reason when the operation never ran, the cause otherwise: both are closed
	// vocabularies the agent derived from validated values, never text the Compose CLI produced.
	details := result.Cause
	if result.Refusal != "" {
		details = result.Refusal
	}

	state, known := composecli.TerminalStateOfResult(result)
	if !known {
		return audit.ResultIndeterminate, details
	}

	return audit.Result(state.Audit), details
}
