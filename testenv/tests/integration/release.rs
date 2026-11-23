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

//! Release detection end to end (`test/integration/release_test.go`): a repository with real
//! tags on the harness registry, listed over HTTP by the controller's own registry client, and
//! projected onto what a browser reads.
//!
//! Go reads the persisted `image_release_checks` row and seeds the private case's service row
//! straight into the database. A black-box test has neither: the row is read through
//! `GET /api/images/{ref}`, whose release object is that row under its users' policies, and the
//! private case deploys a Swarm service on the reference instead (no node can pull it, which the
//! credential path does not depend on). The delivery watermark and the notification dispatches
//! Go also checks are not visible through the API; the API's own release fields stand for them
//! (finding 165).

use std::path::Path;
use std::time::Duration;

use serde::Deserialize;
use serde_json::Value;
use testenv::api::{Api, List};
use testenv::registry::Registry;
use testenv::stream::Stream;

use crate::actions::wait_services_listed;
use crate::processes::{ControllerOpts, start_agent, start_controller};
use crate::swarm::{DeployOpts, deploy_service};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster};

/// What the repository publishes (`releaseTags`): the running version, a newer patch, minor and
/// major, a prerelease a stable running tag ignores, and a floating tag that is no version.
const RELEASE_TAGS: [&str; 6] = ["1.2.3", "1.2.4", "1.3.0", "2.0.0", "1.2.5-rc1", "latest"];

/// How long the re-emission subtest waits for its event (Go's 20 s `wsCtx`).
const RE_EMISSION_WAIT: Duration = Duration::from_secs(20);

/// How long one read waits before the next sweep (Go's 250 ms).
const SWEEP_EVERY: Duration = Duration::from_millis(250);

/// The prefix of [`Stream::read_until`]'s error when nothing was picked in time.
const NOTHING_PICKED: &str = "no frame picked within";

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Releases {
    checked: i64,
    major_available: i64,
}

#[derive(Debug, Deserialize)]
struct Summary {
    releases: Releases,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Candidate {
    tag: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Release {
    status: String,
    running_tag: String,
    latest_patch: String,
    latest_minor: String,
    latest_major: String,
    candidates: Vec<Candidate>,
    failure_class: String,
    policy_source: String,
}

#[derive(Debug, Deserialize)]
struct ImageRow {
    release: Option<Release>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ServiceItem {
    service_id: String,
    update_state: Option<String>,
    release: Option<Release>,
}

/// `reference` as a client puts it in a path: every `/` and `:` escaped, as the console's
/// `encodeURIComponent` does.
fn escaped(reference: &str) -> String {
    reference.replace('/', "%2F").replace(':', "%3A")
}

/// `POST /api/images/check` with no body: a full sweep, which must answer 200.
async fn sweep(test: &TestHandle, api: &Api) -> Result<Value, Fatal> {
    api.post_json(test.ctx(), "/api/images/check", None, &[], 200)
        .await
        .or_fatal(test)
}

/// The release object of `reference`'s row on the Images tab.
async fn image_release(test: &TestHandle, api: &Api, reference: &str) -> Result<Release, Fatal> {
    let row: ImageRow = api
        .get_json(test.ctx(), &format!("/api/images/{}", escaped(reference)))
        .await
        .or_fatal(test)?;
    row.release
        .ok_or_else(|| test.fatal(format!("the row of {reference} carries no release object")))
}

/// Go: `TestRelease_Detection`.
pub async fn detection(test: TestHandle) -> TestResult {
    let registry = Registry::start().await.or_fatal(&test)?;
    for tag in RELEASE_TAGS {
        registry
            .push("test/app", tag, &format!("content={tag}\n"))
            .or_fatal(&test)?;
    }
    let running_ref = registry.reference("test/app", "1.2.3");
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let bare = DeployOpts {
        bare: true,
        ..DeployOpts::default()
    };
    let service_id = deploy_service(&test, "v07-release", &running_ref, &bare).await?;
    start_agent(&test, &api, &cluster().manager).await?;
    wait_services_listed(&test, &api, &[&service_id]).await?;

    test.run("full_sweep_detects_the_newer_major", async |sub| {
        full_sweep_detects(&sub, &api, &running_ref, &service_id).await
    })
    .await;
    // Nothing delivers the detection with no route configured, so the next pass publishes it
    // again: publishing proves only that the bus took it.
    test.run(
        "undelivered_detection_is_re_emitted_and_never_marked",
        async |sub| re_emitted(&sub, &api, &running_ref).await,
    )
    .await;
    Ok(())
}

/// The full sweep finds the newer major, and the Images tab and the service both say so.
async fn full_sweep_detects(
    sub: &TestHandle,
    api: &Api,
    running_ref: &str,
    service_id: &str,
) -> TestResult {
    let summary: Summary = serde_json::from_value(sweep(sub, api).await?)
        .map_err(|error| sub.fatal(format!("decode the summary: {error}")))?;
    if summary.releases.checked <= 0 {
        sub.error("the sweep checked no references");
    }
    if summary.releases.major_available != 1 {
        sub.error(format!(
            "majorAvailable {}, want 1",
            summary.releases.major_available
        ));
    }
    let release = image_release(sub, api, running_ref).await?;
    for (field, got, want) in [
        ("status", release.status.as_str(), "major-available"),
        ("latestMajor", release.latest_major.as_str(), "2.0.0"),
        ("latestMinor", release.latest_minor.as_str(), "1.3.0"),
        ("latestPatch", release.latest_patch.as_str(), "1.2.4"),
    ] {
        if got != want {
            sub.error(format!("release {field} {got:?}, want {want:?}"));
        }
    }
    // A prerelease is no candidate for a stable running tag, and a floating tag is no
    // version at all.
    for tag in ["1.2.5-rc1", "latest"] {
        if release
            .candidates
            .iter()
            .any(|candidate| candidate.tag == tag)
        {
            sub.error(format!("{tag} is listed as a candidate"));
        }
    }
    let services: List<ServiceItem> = api
        .get_json(sub.ctx(), "/api/services")
        .await
        .or_fatal(sub)?;
    let item = services
        .items
        .iter()
        .find(|item| item.service_id == service_id)
        .ok_or_else(|| sub.fatal(format!("service {service_id} missing from /api/services")))?;
    let release = item
        .release
        .as_ref()
        .ok_or_else(|| sub.fatal("the service carries no release object"))?;
    for (field, got, want) in [
        ("status", release.status.as_str(), "major-available"),
        ("runningTag", release.running_tag.as_str(), "1.2.3"),
        ("latestPatch", release.latest_patch.as_str(), "1.2.4"),
        ("latestMajor", release.latest_major.as_str(), "2.0.0"),
        ("policySource", release.policy_source.as_str(), "default"),
    ] {
        if got != want {
            sub.error(format!("service release {field} {got:?}, want {want:?}"));
        }
    }
    // Current on its own reference, so a newer major is the one thing worth saying.
    if item.update_state.as_deref() != Some("major-available") {
        sub.error(format!(
            "updateState {:?}, want major-available",
            item.update_state
        ));
    }
    Ok(())
}

/// The detection is published again while nothing has delivered it.
async fn re_emitted(sub: &TestHandle, api: &Api, running_ref: &str) -> TestResult {
    let ctx = sub.ctx().with_timeout(RE_EMISSION_WAIT);
    let mut stream = Stream::events(&ctx, api).await.or_fatal(sub)?;
    // Swept again inside the wait: the stream subscribes after its upgrade, so a publish
    // in that window reaches nobody.
    loop {
        sweep(sub, api).await?;
        let picked = stream
            .read_until(&ctx, SWEEP_EVERY, |frame| {
                (frame["type"] == "release.detected"
                    && frame["payload"].as_array().is_some_and(|entries| {
                        entries.iter().any(|entry| entry["imageRef"] == running_ref)
                    }))
                .then_some(())
            })
            .await;
        match picked {
            Ok(()) => break,
            Err(error) if error.starts_with(NOTHING_PICKED) => {}
            Err(error) => {
                return Err(sub.fatal(format!("no release.detected for {running_ref}: {error}")));
            }
        }
    }
    // Still detected, nothing marked delivered: the answer has not moved.
    let release = image_release(sub, api, running_ref).await?;
    if release.status != "major-available" {
        sub.error(format!(
            "release status {:?} after re-emission",
            release.status
        ));
    }
    stream.close().await;
    Ok(())
}

/// The `registries` section naming `host` with a credential read from files in `dir`, as an
/// operator configures one (Go sets the same credential through `type: env`).
fn registries_config(
    dir: &Path,
    host: &str,
    user: &str,
    password: &str,
) -> std::io::Result<String> {
    let user_file = dir.join("user");
    let password_file = dir.join("password");
    std::fs::write(&user_file, user)?;
    std::fs::write(&password_file, password)?;
    Ok(format!(
        "registries:\n  - host: \"{host}\"\n    auth:\n      type: file\n      username_file: \"{}\"\n      password_file: \"{}\"\n",
        user_file.display(),
        password_file.display()
    ))
}

/// A controller with `extra_config`, the agent on the manager, and `service_id` listed.
async fn listing_controller(
    test: &TestHandle,
    extra_config: String,
    service_id: &str,
) -> Result<Api, Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            extra_config,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(test, &api, &cluster().manager).await?;
    wait_services_listed(test, &api, &[service_id]).await?;
    Ok(api)
}

/// Go: `TestRelease_PrivateRegistry`.
pub async fn private_registry(test: TestHandle) -> TestResult {
    const USER: &str = "runhold-release";
    const PASSWORD: &str = "correct-horse-battery-staple";
    // One store, two doors: pushes go in through the open one, and everything the controller
    // does goes through the one that demands the credential.
    let registry = Registry::start().await.or_fatal(&test)?;
    for tag in ["1.2.3", "2.0.0"] {
        registry
            .push("test/private", tag, &format!("content={tag}\n"))
            .or_fatal(&test)?;
    }
    let door = registry
        .basic_auth_door(USER, PASSWORD)
        .await
        .or_fatal(&test)?;
    let running_ref = format!("{}/test/private:1.2.3", door.host());
    let bare = DeployOpts {
        bare: true,
        ..DeployOpts::default()
    };
    let service_id = deploy_service(&test, "v07-private", &running_ref, &bare).await?;

    test.run("with_a_credential_the_tags_are_listed", async |sub| {
        let dir = sub.temp_dir()?;
        let config =
            registries_config(Path::new(&dir), &door.host(), USER, PASSWORD).or_fatal(&sub)?;
        let api = listing_controller(&sub, config, &service_id).await?;
        sweep(&sub, &api).await?;
        let release = image_release(&sub, &api, &running_ref).await?;
        if release.status != "major-available" || release.latest_major != "2.0.0" {
            sub.error(format!(
                "release {:?} latestMajor {:?}, want major-available and 2.0.0",
                release.status, release.latest_major
            ));
        }
        Ok(())
    })
    .await;

    test.run(
        "without_one_the_listing_fails_rather_than_reporting_none",
        async |sub| {
            let api = listing_controller(&sub, String::new(), &service_id).await?;
            sweep(&sub, &api).await?;
            let release = image_release(&sub, &api, &running_ref).await?;
            // check-failed, not none: Runhold could not find out, a different claim from
            // "nothing newer is published".
            if release.status != "check-failed" || release.failure_class != "no_credential" {
                sub.error(format!(
                    "release {:?} failureClass {:?}, want check-failed and no_credential",
                    release.status, release.failure_class
                ));
            }
            Ok(())
        },
    )
    .await;
    Ok(())
}
