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

use runhold_protocol::go_json;
use runhold_protocol::wire::{
    COMPOSE_CAPABILITY_VERSION, ComposeCapability, ComposeProjectCapability,
    ComposeProjectInvocation, PROTOCOL_VERSION_COMPOSE_CAPABILITY,
};

use super::{
    Availability, Capability, MAX_PROJECT_NAME_BYTES, MAX_PROJECTS, MAX_REASON_BYTES, Project,
    Query, Target, holds_credential_for, project_availability, sanitize, target_availability,
};

fn report(projects: Vec<ComposeProjectCapability>) -> ComposeCapability {
    ComposeCapability {
        version: COMPOSE_CAPABILITY_VERSION,
        projects,
        capability_complete: true,
        credentials_complete: true,
        ..ComposeCapability::default()
    }
}

fn named(name: &str, eligible: bool) -> ComposeProjectCapability {
    ComposeProjectCapability {
        project_name: name.to_owned(),
        refresh_eligible: eligible,
        ..ComposeProjectCapability::default()
    }
}

fn project(name: &str, eligible: bool, reason: &str) -> Project {
    Project {
        project_name: name.to_owned(),
        refresh_eligible: eligible,
        reason: reason.to_owned(),
        invocation: None,
    }
}

fn hosts(list: &[&str]) -> Vec<String> {
    list.iter().map(|host| (*host).to_owned()).collect()
}

/// Go: `TestSanitizeRefusesAReportItCannotRead`
#[test]
fn sanitize_refuses_a_report_it_cannot_read() {
    let newer = ComposeCapability {
        version: COMPOSE_CAPABILITY_VERSION + 1,
        ..ComposeCapability::default()
    };
    let unversioned = ComposeCapability::default();
    for (name, report) in [
        ("nothing reported", None),
        ("a version this build predates", Some(&newer)),
        ("no version at all", Some(&unversioned)),
    ] {
        assert_eq!(sanitize(report), None, "{name}");
    }
}

/// Go: `TestSanitizeBoundsWhatAnAgentCanSay`
#[test]
fn sanitize_bounds_what_an_agent_can_say() {
    let oversized = report(
        (0..MAX_PROJECTS + 5)
            .map(|index| named(&format!("project-{index}"), true))
            .collect(),
    );
    let capability = sanitize(Some(&oversized)).expect("a report that only needed bounding");
    assert_eq!(capability.projects.len(), MAX_PROJECTS);
    assert!(!capability.capability_complete);
    assert!(!capability.capability_incomplete_reason.is_empty());
}

/// Go: `TestSanitizeTrimsOperatorControlledStrings`
#[test]
fn sanitize_trims_operator_controlled_strings() {
    let capability = sanitize(Some(&report(vec![ComposeProjectCapability {
        project_name: "n".repeat(MAX_PROJECT_NAME_BYTES * 2),
        reason: "r".repeat(MAX_REASON_BYTES * 2),
        ..ComposeProjectCapability::default()
    }])))
    .expect("a report that only needed trimming");
    let [only] = capability.projects.as_slice() else {
        panic!("projects = {:?}, want one", capability.projects);
    };
    assert_eq!(only.project_name.len(), MAX_PROJECT_NAME_BYTES);
    assert_eq!(only.reason.len(), MAX_REASON_BYTES);
}

/// Go: `TestSanitizeRefusesProjectsItCannotTellApart`
#[test]
fn sanitize_refuses_projects_it_cannot_tell_apart() {
    let capability = sanitize(Some(&report(vec![
        named("media", true),
        named("media", false),
        named("   ", true),
    ])))
    .expect("a report that only needed bounding");
    assert_eq!(capability.projects, vec![project("media", true, "")]);
    assert!(!capability.capability_complete);
}

/// Go: `TestSanitizeNormalizesTheAdvertisedRegistryHosts`
#[test]
fn sanitize_normalizes_the_advertised_registry_hosts() {
    let mut advertised = report(Vec::new());
    advertised.credential_hosts = hosts(&["https://index.docker.io/v1/", "docker.io", "GHCR.io"]);
    let capability = sanitize(Some(&advertised)).expect("a report that only needed normalizing");
    assert_eq!(
        capability.credential_hosts,
        hosts(&["ghcr.io", "index.docker.io"])
    );
    assert!(capability.credentials_complete);
}

/// Go: `TestSanitizeStopsTrustingAHostSetItHadToDropFrom`
#[test]
fn sanitize_stops_trusting_a_host_set_it_had_to_drop_from() {
    for (name, list) in [
        ("a blank host", ["ghcr.io", ""]),
        ("a host that is not one", ["ghcr.io", "https://"]),
    ] {
        let mut advertised = report(Vec::new());
        advertised.credential_hosts = hosts(&list);
        let capability = sanitize(Some(&advertised)).expect("the report is kept");
        assert_eq!(capability.credential_hosts, hosts(&["ghcr.io"]), "{name}");
        assert!(!capability.credentials_complete, "{name}");
    }
}

/// Go: `TestProjectAvailabilityNeverReadsAbsenceAsEligible`
#[test]
fn project_availability_never_reads_absence_as_eligible() {
    let complete = Capability {
        capability_complete: true,
        projects: vec![
            project("media", true, ""),
            project("blog", false, "the Compose CLI is not installed"),
        ],
        ..Capability::default()
    };
    let partial = Capability {
        capability_complete: false,
        projects: vec![project("media", true, "")],
        ..Capability::default()
    };
    let live = "session-live";
    let supporting = PROTOCOL_VERSION_COMPOSE_CAPABILITY;
    let ask = |protocol_version, capability, report_session, current_session, project_name| {
        project_availability(&Query {
            protocol_version,
            capability,
            report_session,
            current_session,
            project_name,
        })
    };
    let answer = |availability, reason: &str| (availability, reason.to_owned());
    let not_reported = answer(Availability::NotReported, "");

    // A stored protocol version is a claim only once the agent has connected.
    let got = ask(0, None, "", "", "media");
    assert_eq!(got, not_reported, "an agent that has never connected");
    let got = ask(0, Some(&complete), live, live, "media");
    assert_eq!(
        got,
        answer(Availability::Unsupported, ""),
        "an agent that predates capability reporting"
    );
    let got = ask(supporting, None, "", live, "media");
    assert_eq!(
        got, not_reported,
        "a supporting agent that has not reported yet"
    );
    let got = ask(supporting, Some(&complete), live, live, "media");
    assert_eq!(
        got,
        answer(Availability::Eligible, ""),
        "a project the agent can refresh"
    );
    let got = ask(supporting, Some(&complete), "session-old", live, "media");
    assert_eq!(
        got, not_reported,
        "a report from a session that has been replaced"
    );
    let got = ask(supporting, Some(&complete), live, "", "media");
    assert_eq!(
        got, not_reported,
        "a report on an agent with no live session"
    );
    let got = ask(supporting, Some(&complete), live, live, "blog");
    assert_eq!(
        got,
        answer(Availability::Ineligible, "the Compose CLI is not installed"),
        "a project the agent cannot refresh"
    );
    let got = ask(supporting, Some(&complete), live, live, "absent");
    assert_eq!(
        got,
        answer(
            Availability::Ineligible,
            "the agent has no Compose configuration for this project"
        ),
        "a project a complete report does not mention"
    );
    let got = ask(supporting, Some(&partial), live, live, "absent");
    assert_eq!(
        got, not_reported,
        "a project a truncated report does not mention"
    );
}

/// Go: `TestHoldsCredentialForSeparatesNotKnownToHaveFromKnownNotToHave`
#[test]
fn holds_credential_for_separates_not_known_to_have_from_known_not_to_have() {
    let complete = Capability {
        credential_hosts: hosts(&["ghcr.io"]),
        credentials_complete: true,
        ..Capability::default()
    };
    let partial = Capability {
        credential_hosts: hosts(&["ghcr.io"]),
        credentials_complete: false,
        ..Capability::default()
    };
    let cases = [
        ("nothing reported yet", None, "ghcr.io", (false, false)),
        (
            "a host the agent advertised",
            Some(&complete),
            "GHCR.io",
            (true, true),
        ),
        (
            "a host advertised in a set that was truncated",
            Some(&partial),
            "ghcr.io",
            (true, true),
        ),
        (
            "a host missing from a complete set",
            Some(&complete),
            "registry.example",
            (false, true),
        ),
        (
            "a host missing from a truncated set",
            Some(&partial),
            "registry.example",
            (false, false),
        ),
        (
            "a host that cannot be normalized",
            Some(&complete),
            "https://",
            (false, false),
        ),
    ];
    for (name, capability, host, want) in cases {
        assert_eq!(holds_credential_for(capability, host), want, "{name}");
    }
}

/// Go: `TestHoldsCredentialForRefusesToAnswerAboutARegistryNobodyNamed`
#[test]
fn holds_credential_for_refuses_to_answer_about_a_registry_nobody_named() {
    let hub = Capability {
        credential_hosts: hosts(&["index.docker.io"]),
        credentials_complete: true,
        ..Capability::default()
    };
    for host in ["", "   "] {
        assert_eq!(
            holds_credential_for(Some(&hub), host),
            (false, false),
            "{host:?}"
        );
    }
}

/// Go: `TestTargetAvailabilityKeepsACredentialFactOffAProjectsCapability`
#[test]
fn target_availability_keeps_a_credential_fact_off_a_projects_capability() {
    let eligible = |list: &[&str], complete: bool| Capability {
        projects: vec![project("media", true, "")],
        capability_complete: true,
        credential_hosts: hosts(list),
        credentials_complete: complete,
        ..Capability::default()
    };
    let ineligible = Capability {
        projects: vec![project(
            "media",
            false,
            "the Compose CLI is not installed on this agent",
        )],
        capability_complete: true,
        credentials_complete: true,
        ..Capability::default()
    };
    let target = |host: &str, anonymous: bool| Target {
        registry_host: host.to_owned(),
        anonymously_resolved: anonymous,
    };
    let cases = [
        (
            "an image the controller resolved anonymously",
            eligible(&[], true),
            target("docker.io", true),
            Availability::Eligible,
            "",
        ),
        (
            "a private image on a registry the agent holds a credential for",
            eligible(&["ghcr.io"], true),
            target("ghcr.io", false),
            Availability::Eligible,
            "",
        ),
        (
            "a private image on a registry the agent holds nothing for",
            eligible(&["ghcr.io"], true),
            target("https://registry.example/", false),
            Availability::Ineligible,
            "the agent holds no registry credential for registry.example",
        ),
        (
            "a registry missing from a set that is not authoritative",
            eligible(&["ghcr.io"], false),
            target("registry.example", false),
            Availability::NotReported,
            "",
        ),
        (
            "a project that is ineligible in its own right",
            ineligible,
            target("registry.example", false),
            Availability::Ineligible,
            "the Compose CLI is not installed on this agent",
        ),
        (
            "a target whose registry was never determined",
            eligible(&["index.docker.io"], true),
            Target::default(),
            Availability::NotReported,
            "",
        ),
    ];
    for (name, capability, target, want, want_reason) in cases {
        let got = target_availability(
            &Query {
                protocol_version: PROTOCOL_VERSION_COMPOSE_CAPABILITY,
                capability: Some(&capability),
                report_session: "session-live",
                current_session: "session-live",
                project_name: "media",
            },
            &target,
        );
        assert_eq!(got, (want, want_reason.to_owned()), "{name}");
    }
}

/// What the hub stores is Go's `json.Marshal` of the sanitized capability, byte for byte (a
/// portgen run of `internal/composecap`).
#[test]
fn a_sanitized_capability_encodes_as_go_marshals_it() {
    let mut reported = report(vec![
        ComposeProjectCapability {
            project_name: " media ".to_owned(),
            refresh_eligible: true,
            reason: String::new(),
            invocation: Some(ComposeProjectInvocation {
                plugin: "/usr/libexec/docker/cli-plugins/docker-compose".to_owned(),
                working_dir: "/srv/media".to_owned(),
                config_files: hosts(&["compose.yaml"]),
                env_files: Vec::new(),
                profiles: hosts(&["a<b"]),
            }),
        },
        ComposeProjectCapability {
            project_name: "blog".to_owned(),
            refresh_eligible: false,
            reason: "no CLI & no luck".to_owned(),
            invocation: Some(ComposeProjectInvocation::default()),
        },
    ]);
    reported.cli_version = "2.29.1".to_owned();
    reported.credential_hosts = hosts(&["docker.io", "GHCR.io", ""]);
    let capability = sanitize(Some(&reported)).unwrap();
    let encoded = go_json::to_string(&capability).unwrap();
    assert_eq!(encoded, GO_ENCODED);
    let empty = sanitize(Some(&report(Vec::new()))).unwrap();
    assert_eq!(go_json::to_string(&empty).unwrap(), GO_ENCODED_EMPTY);
}

const GO_ENCODED: &str = concat!(
    r#"{"cliVersion":"2.29.1","projects":[{"projectName":"media","refreshEligible":true"#,
    r#","invocation":{"plugin":"/usr/libexec/docker/cli-plugins/docker-compose","workin"#,
    r#"gDir":"/srv/media","configFiles":["compose.yaml"],"profiles":["a\u003cb"]}},{"project"#,
    r#"Name":"blog","refreshEligible":false,"reason":"no CLI \u0026 no luck"}],"capabilityCo"#,
    r#"mplete":true,"credentialHosts":["ghcr.io","index.docker.io"],"credentialsComplet"#,
    r#"e":false,"credentialsIncompleteReason":"the agent reported a registry host that "#,
    r#"could not be normalized"}"#,
);
const GO_ENCODED_EMPTY: &str = r#"{"capabilityComplete":true,"credentialsComplete":true}"#;
