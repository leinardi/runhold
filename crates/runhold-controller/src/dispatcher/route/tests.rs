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
use std::collections::BTreeSet;

use super::*;

const MANAGER: &str = "agent-manager";
const WORKER: &str = "agent-worker";

/// The real hub is what the controller passes in, so its method set is the router's contract.
const _: fn(Hub) -> Router<Hub> = Router::new;

/// A fixed view of who is connected, who holds confirmed authority, and who only claims the
/// leadership; a confirmed holder is also a claimant (`fakePresence`).
#[derive(Debug, Clone, Default)]
struct Fake {
    connected: BTreeSet<&'static str>,
    authority: Option<&'static str>,
    claimant: Option<&'static str>,
}

impl Presence for Fake {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        self.connected
            .contains(agent_id)
            .then(|| format!("session-{agent_id}"))
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        self.authority.map(str::to_owned)
    }

    fn cluster_leader_claim_agent_id(&self) -> Option<String> {
        self.claimant
            .map(str::to_owned)
            .or_else(|| self.cluster_authority_agent_id())
    }
}

/// A confirmed manager and a worker, both connected (`bothOnline`).
fn both_online() -> Fake {
    Fake {
        connected: [MANAGER, WORKER].into(),
        authority: Some(MANAGER),
        claimant: None,
    }
}

/// A manager that claims the leadership the hub has not confirmed yet (`claimantOnly`).
fn claimant_only() -> Fake {
    Fake {
        connected: [MANAGER, WORKER].into(),
        authority: None,
        claimant: Some(MANAGER),
    }
}

/// Go: `TestRouter_Network_SwarmScopeIgnoresTheLastReporter`
#[test]
fn network_swarm_scope_ignores_the_last_reporter() {
    assert_eq!(
        Router::new(both_online()).network(SCOPE_SWARM, WORKER),
        Ok(MANAGER.to_owned())
    );
}

/// Go: `TestRouter_Network_LocalScopeUsesTheOwner`
#[test]
fn network_local_scope_uses_the_owner() {
    assert_eq!(
        Router::new(both_online()).network(SCOPE_LOCAL, WORKER),
        Ok(WORKER.to_owned())
    );
}

/// Go: `TestRouter_Network_UnroutableScope`
#[test]
fn network_unroutable_scope() {
    let router = Router::new(both_online());
    for scope in ["global", "", "something-new"] {
        assert_eq!(
            router.network(scope, WORKER),
            Err(RouteError::UnroutableScope(scope.to_owned())),
            "{scope:?}"
        );
    }
    assert_eq!(
        RouteError::UnroutableScope("global".to_owned()).to_string(),
        r#"resource scope is not routable: network scope "global""#
    );
}

/// Go: `TestRouter_Volume_AlwaysTheOwningAgent`
#[test]
fn volume_always_the_owning_agent() {
    assert_eq!(
        Router::new(both_online()).volume(WORKER),
        Ok(WORKER.to_owned())
    );
}

/// Go: `TestRouter_OwnerMustBeKnownAndConnected`
#[test]
fn owner_must_be_known_and_connected() {
    assert_eq!(
        Router::new(both_online()).volume(""),
        Err(RouteError::OwnerUnknown)
    );
    // The object exists on that node only: an offline owner is "not now", never "elsewhere".
    let router = Router::new(Fake {
        connected: [MANAGER].into(),
        authority: Some(MANAGER),
        claimant: None,
    });
    let offline = router.volume(WORKER);
    assert_eq!(offline, Err(RouteError::OwnerOffline(WORKER.to_owned())));
    assert_eq!(
        offline.unwrap_err().to_string(),
        "the agent that owns this resource is not connected: agent agent-worker"
    );
    assert!(
        router.network(SCOPE_LOCAL, WORKER).is_err(),
        "never the manager instead"
    );
}

/// Go: `TestRouter_SwarmObject_RequiresConfirmedAuthority`
#[test]
fn swarm_object_requires_confirmed_authority() {
    assert_eq!(
        Router::new(both_online()).swarm_object(),
        Ok(MANAGER.to_owned())
    );
    // No authority holder: connected agents are not the question.
    let router = Router::new(Fake {
        connected: [MANAGER, WORKER].into(),
        ..Fake::default()
    });
    assert_eq!(router.swarm_object(), Err(RouteError::NoConfirmedManager));
    assert_eq!(
        router.network(SCOPE_SWARM, WORKER),
        Err(RouteError::NoConfirmedManager)
    );
    // A holder whose session has gone is no target.
    let router = Router::new(Fake {
        connected: [WORKER].into(),
        authority: Some(MANAGER),
        claimant: None,
    });
    assert_eq!(router.swarm_object(), Err(RouteError::NoConfirmedManager));
}

/// Go: `TestRouter_SwarmReader_UsesTheLeaderClaimant`
#[test]
fn swarm_reader_uses_the_leader_claimant() {
    assert_eq!(
        Router::new(claimant_only()).swarm_reader(),
        Ok(MANAGER.to_owned()),
        "an unconfirmed claimant"
    );
    assert_eq!(
        Router::new(both_online()).swarm_reader(),
        Ok(MANAGER.to_owned()),
        "a confirmed holder"
    );
    let no_holder = Router::new(Fake {
        connected: [MANAGER, WORKER].into(),
        ..Fake::default()
    });
    assert_eq!(no_holder.swarm_reader(), Err(RouteError::NoManager));
    let disconnected = Router::new(Fake {
        connected: [WORKER].into(),
        authority: None,
        claimant: Some(MANAGER),
    });
    assert_eq!(disconnected.swarm_reader(), Err(RouteError::NoManager));
}

/// Go: `TestRouter_NetworkReader`
#[test]
fn network_reader() {
    let router = Router::new(claimant_only());
    assert_eq!(
        router.network_reader(SCOPE_LOCAL, WORKER),
        Ok(WORKER.to_owned())
    );
    assert_eq!(
        router.network_reader(SCOPE_SWARM, WORKER),
        Ok(MANAGER.to_owned()),
        "the claimant, not the last reporter"
    );
    for scope in ["global", ""] {
        assert_eq!(
            router.network_reader(scope, WORKER),
            Err(RouteError::UnroutableScope(scope.to_owned()))
        );
    }
}

/// Go: `TestRouter_Removals_RefuseAnUnconfirmedClaimant`
#[test]
fn removals_refuse_an_unconfirmed_claimant() {
    let router = Router::new(claimant_only());
    assert_eq!(router.swarm_object(), Err(RouteError::NoConfirmedManager));
    assert_eq!(
        router.network(SCOPE_SWARM, WORKER),
        Err(RouteError::NoConfirmedManager)
    );
}
