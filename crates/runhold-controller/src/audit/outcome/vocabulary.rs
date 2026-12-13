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
 *
 */
//! The outcome's closed vocabularies (`internal/audit/outcome.go`): every text an outcome can
//! hold is one of these, so the column has nowhere to put free text. The `closed_enum!` macro is
//! the parent module's.

closed_enum! {
    /// A lifecycle operation (`audit.LifecycleOp`).
    LifecycleOp {
        /// A restart.
        Restart => "restart",
        /// A stop.
        Stop => "stop",
        /// A removal.
        Remove => "remove",
    }
}

closed_enum! {
    /// How a service restart rolled (`audit.LifecycleMode`).
    LifecycleMode {
        /// Task by task, under the service's update config.
        Rolling => "rolling",
        /// All at once.
        Forced => "forced",
    }
}

closed_enum! {
    /// A container's state before a lifecycle operation (`audit.PriorState`).
    PriorState {
        /// Created, never started.
        Created => "created",
        /// Running.
        Running => "running",
        /// Paused.
        Paused => "paused",
        /// Restarting.
        Restarting => "restarting",
        /// Being removed.
        Removing => "removing",
        /// Exited.
        Exited => "exited",
        /// Dead.
        Dead => "dead",
        /// Stopped.
        Stopped => "stopped",
        /// A status word outside this list.
        Unknown => "unknown",
    }
}

closed_enum! {
    /// What a digest refresh changed (`audit.DigestChange`).
    DigestChange {
        /// The digest moved.
        Refreshed => "refreshed",
        /// It was already current.
        Unchanged => "unchanged",
        /// Some instances moved and some did not.
        Mixed => "mixed",
        /// Nothing could tell.
        Unknown => "unknown",
    }
}

closed_enum! {
    /// Where a reason was decided (`audit.ReasonPhase`).
    ReasonPhase {
        /// The preflight refused.
        Preflight => "preflight",
        /// The update policy decided.
        Policy => "policy",
        /// The target is blocked.
        Blocked => "blocked",
        /// A block was cleared.
        Cleared => "cleared",
    }
}

closed_enum! {
    /// A terminal session's lifecycle event (`audit.TerminalEvent`).
    TerminalEvent {
        /// The session started.
        Start => "start",
        /// A viewer attached.
        Attach => "attach",
        /// A viewer detached.
        Detach => "detach",
        /// An end was asked for.
        EndRequested => "end_requested",
        /// The session ended.
        End => "end",
    }
}

closed_enum! {
    /// Why a terminal session ended (`audit.EndReason`).
    EndReason {
        /// The browser went away.
        ClientDisconnected => "client_disconnected",
        /// The browser stopped reading.
        ReadDeadline => "read_deadline",
        /// The browser read too slowly.
        SlowClient => "slow_client",
        /// Another viewer took the session over.
        Superseded => "superseded",
        /// Nobody typed for too long.
        IdleTimeout => "idle_timeout",
        /// The session outlived its limit.
        LifetimeExceeded => "lifetime_exceeded",
        /// The shell did not start in time.
        StartTimeout => "start_timeout",
        /// The shell did not start.
        StartFailed => "start_failed",
        /// The controller stopped.
        ControllerShutdown => "controller_shutdown",
        /// The controller's routing queue overflowed.
        ControllerOverrun => "controller_overrun",
        /// An operator ended it.
        EndedByOperator => "ended_by_operator",
        /// The agent went away.
        AgentDisconnected => "agent_disconnected",
        /// The agent stopped the shell.
        AgentStopped => "stopped",
    }
}

closed_enum! {
    /// What became of a terminal's process (`audit.ProcessOutcome`).
    ProcessOutcome {
        /// It exited.
        Exited => "exited",
        /// It is still running.
        Running => "running",
        /// Nobody knows.
        Unknown => "unknown",
        /// It never started.
        NotStarted => "not_started",
    }
}

closed_enum! {
    /// Why an operation failed (`audit.ErrorCode`): the agent's wire codes the audit log names,
    /// then the controller's own (finding 45).
    ErrorCode {
        /// The Docker engine is unreachable.
        DockerUnavailable => "docker_unavailable",
        /// The target does not exist.
        NotFound => "not_found",
        /// The engine refused the change as a conflict.
        Conflict => "conflict",
        /// Anything else the agent reported.
        Internal => "internal",
        /// The log driver cannot read logs back.
        LogDriverUnsupported => "log_driver_unsupported",
        /// The answer was larger than a message may be.
        TooLarge => "too_large",
        /// The agent reported a timeout, or the controller's action budget ran out.
        Timeout => "timeout",
        /// The agent serves as many readers as it allows.
        TooManyStreams => "too_many_streams",
        /// No terminal shell started.
        ShellNotFound => "shell_not_found",
        /// The agent's terminal is disabled.
        TerminalDisabled => "terminal_disabled",
        /// A resource Runhold does not remove.
        RemovalUnsupported => "removal_unsupported",
        /// A service update that would change what the service declares.
        ServiceUpdateUnsupported => "service_update_unsupported",
        /// A pinned digest refresh found the service redeployed since it was checked.
        SpecChanged => "spec_changed",
        /// The caller gave up before the agent answered.
        Canceled => "canceled",
        /// The agent's session ended before it answered.
        AgentDisconnected => "agent_disconnected",
        /// The request never reached the agent.
        SendFailed => "send_failed",
        /// The sweep settled an intent nothing settled before it expired.
        Orphaned => "orphaned",
        /// A maintenance run failed.
        RunFailed => "run_failed",
        /// The agent answered with a status this build does not know.
        UnrecognizedStatus => "unrecognized_status",
        /// The agent's answer could not be read.
        MalformedPayload => "malformed_payload",
    }
}

closed_enum! {
    /// Why something was refused, skipped or decided (`audit.ReasonSlug`).
    ReasonSlug {
        /// The binding no longer matches.
        BindingMismatch => "binding-mismatch",
        /// The Compose CLI is unavailable.
        CliUnavailable => "compose-cli-unavailable",
        /// No registry credential.
        NoCredential => "no-registry-credential",
        /// The project's shape is not supported.
        ProjectUnsupported => "project-shape-unsupported",
        /// The project's files are unreadable.
        FilesUnreadable => "project-files-unreadable",
        /// The path identity is unproven.
        PathIdentityUnproven => "path-identity-unproven",
        /// No instances.
        NoInstances => "no-instances",
        /// The project is not configured.
        ProjectNotConfigured => "project-not-configured",
        /// No target service.
        NoTargetService => "no-target-service",
        /// A one-off container.
        OneOff => "one-off-container",
        /// The container numbering is ambiguous.
        AmbiguousInstances => "ambiguous-container-numbering",
        /// Not every instance is running.
        NotAllRunning => "instances-not-all-running",
        /// The image digest is unreadable.
        DigestUnreadable => "image-digest-unreadable",
        /// A resource's identity cannot be proven.
        ResourceIdentityUnprovable => "resource-identity-unprovable",
        /// The instances changed.
        InstancesChanged => "instances-changed",
        /// The instances run different images.
        MixedImages => "instances-run-different-images",
        /// The image reference does not match.
        ImageMismatch => "image-reference-mismatch",
        /// The service is not declared.
        ServiceNotDeclared => "service-not-declared",
        /// The config hash drifted.
        ConfigHashDrift => "config-hash-drift",
        /// A declared resource is missing.
        DeclaredResourceMissing => "declared-resource-missing",
        /// The Compose CLI failed.
        CliFailed => "compose-cli-failed",
        /// A refresh is already in flight.
        RefreshInFlight => "refresh-in-flight",
        /// The daemon endpoint is not supported.
        DaemonEndpointUnsupported => "daemon-endpoint-unsupported",
        /// The target holds a Runhold process; no refresh may replace it.
        SelfRefresh => "self-refresh",
        /// A refresh of Runhold's own agents did not prove itself, so the Runhold services after
        /// it wait for the next run.
        SelfGateUnproven => "self-gate-unproven",
        /// The image is current.
        Current => "current",
        /// An update is available.
        UpdateAvailable => "update-available",
        /// The image is pinned.
        Pinned => "pinned",
        /// The image is pinned to a version.
        SemverPinned => "semver-pinned",
        /// The policy only monitors.
        Monitor => "monitor",
        /// The registry refused the credential.
        AuthFailed => "auth-failed",
        /// The registry forbade the read.
        Forbidden => "forbidden",
        /// The registry failed.
        RegistryError => "registry-error",
        /// The manifest does not match.
        ManifestMismatch => "manifest-mismatch",
        /// A major release is available.
        MajorAvailable => "major-available",
        /// No credential is set.
        NoCredentialSet => "no-credential",
        /// The agent is offline.
        AgentOffline => "agent-offline",
        /// The target is quarantined.
        Quarantined => "quarantined",
        /// The policy blocked it.
        PolicyBlocked => "policy-blocked",
        /// The target is busy.
        TargetBusy => "target-busy",
        /// A dry run.
        DryRun => "dry-run",
        /// The protect labels were overridden.
        ProtectOverridden => "protect-labels-overridden",
        /// The target is protected.
        Protected => "protected",
        /// The instance is stopped.
        InstanceStopped => "instance-stopped",
        /// No single platform.
        NoSinglePlatform => "no-single-platform",
        /// The agent lacks the capability.
        AgentIneligible => "agent-capability-ineligible",
        /// The job is locked.
        JobLocked => "job-locked",
        /// No image check exists.
        NoImageCheck => "no-image-check",
        /// The image state is unknown.
        UnknownImageState => "unknown-image-state",
        /// The running digest could not be read, so nothing was compared.
        RunningDigestUnknown => "running-digest-unknown",
        /// The image was built or loaded locally; no registry holds it.
        LocalImage => "local-image",
        /// The registry refused authentication.
        RegistryAuthFailure => "registry-auth-failed",
    }
}
