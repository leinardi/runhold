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
//! The controller's registry client against a real registry (M5 phase 7): an authenticated
//! `registry:2` on the manager, reached from the host on the node's bridge address. There is no
//! Go test of its own: Go's client is go-containerregistry's, whose suite covers it; this one
//! checks the Rust client's ping, Basic challenge, manifest and tag reads and error classes
//! against the registry the Compose suites push to.

use std::path::Path;

use runhold_controller::config::{Registry, RegistryAuth};
use runhold_controller::image::registry::{Client, CredentialStore, Kind};
use runhold_protocol::{image, platform};
use testenv::config::ENV_IDS;
use testenv::registry::{PRIVATE_PASSWORD, PRIVATE_PORT, PRIVATE_USER};

use crate::compose_fixture::{COMPOSE_APP_IMAGE, REGISTRY_HOST, push_as, start_private_registry};
use crate::docker::pull_image;
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// The tags pushed, in the order a registry lists them.
const TAGS: [&str; 2] = ["1", "2"];

/// A client holding `password` for `host`, from files as an operator configures them.
fn client_for(test: &TestHandle, host: &str, password: &str) -> Result<Client, Fatal> {
    let dir = test.temp_dir()?;
    let write = |name: &str, content: &str| -> Result<std::path::PathBuf, Fatal> {
        let path = Path::new(&dir).join(name);
        std::fs::write(&path, content).or_fatal(test)?;
        Ok(path)
    };
    let store = CredentialStore::new(&[Registry {
        host: host.to_owned(),
        auth: RegistryAuth {
            kind: "file".to_owned(),
            username_file: write("user", PRIVATE_USER)?,
            password_file: write("pass", password)?,
            ..RegistryAuth::default()
        },
    }])
    .map_err(|error| test.fatal(format!("the credential store refused the files: {error}")))?;
    Client::builder(Some(store))
        .build()
        .map_err(|error| test.fatal(format!("build the client: {error}")))
}

/// The registry client reads a private registry with its credential, and classifies a missing
/// or a wrong one.
pub async fn private_registry_client(test: TestHandle) -> TestResult {
    start_private_registry(&test).await?;
    pull_image(&test, swarm(), COMPOSE_APP_IMAGE).await?;
    let repository = ENV_IDS.resource_name(&cluster().spec.env_id, "client");
    for tag in TAGS {
        push_as(
            &test,
            COMPOSE_APP_IMAGE,
            &format!("{REGISTRY_HOST}/{repository}:{tag}"),
        )
        .await?;
    }
    let host = format!("{}:{PRIVATE_PORT}", cluster().manager.bridge_ip);
    let reference = image::parse(&format!("{host}/{repository}:1"))
        .map_err(|error| test.fatal(format!("parse the reference: {error}")))?;
    let platform = platform::normalize("linux", std::env::consts::ARCH);

    test.run(
        "with_the_credential_the_digest_and_tags_are_read",
        async |sub| {
            let client = client_for(&sub, &host, PRIVATE_PASSWORD)?;
            let resolved = client
                .resolve_digest(&reference, &platform)
                .await
                .map_err(|error| sub.fatal(format!("resolve the digest: {error}")))?;
            if !resolved.digest.starts_with("sha256:") || resolved.digest.len() != 71 {
                sub.error(format!("not a sha256 digest: {:?}", resolved.digest));
            }
            if resolved.anonymous {
                sub.error("a resolution with a matched credential reads as anonymous");
            }
            if resolved.size_bytes <= 0 {
                sub.error(format!(
                    "the image size was not established: {}",
                    resolved.size_bytes
                ));
            }
            let mut tags = client
                .list_tags(&reference)
                .await
                .map_err(|error| sub.fatal(format!("list the tags: {error}")))?;
            tags.sort();
            if tags != TAGS {
                sub.error(format!("want the tags {TAGS:?}, got {tags:?}"));
            }
            Ok(())
        },
    )
    .await;

    test.run("without_one_the_missing_credential_is_named", async |sub| {
        let client = Client::builder(None)
            .build()
            .map_err(|error| sub.fatal(format!("build the client: {error}")))?;
        let error = client
            .list_tags(&reference)
            .await
            .err()
            .ok_or_else(|| sub.fatal("an anonymous listing of a private registry succeeded"))?;
        if error.kind() != Kind::NoCredential || !error.to_string().contains(&host) {
            sub.error(format!(
                "want a missing credential naming {host}, got {error}"
            ));
        }
        Ok(())
    })
    .await;

    test.run("a_wrong_password_is_an_auth_failure", async |sub| {
        let client = client_for(&sub, &host, "not-the-password")?;
        let error = client
            .resolve_digest(&reference, &platform)
            .await
            .err()
            .ok_or_else(|| sub.fatal("a wrong password resolved a digest"))?;
        if error.kind() != Kind::AuthFailed {
            sub.error(format!(
                "want an auth failure, got {:?}: {error}",
                error.kind()
            ));
        }
        if error.to_string().contains("not-the-password") {
            sub.error("the error text carries the password");
        }
        Ok(())
    })
    .await;
    Ok(())
}
