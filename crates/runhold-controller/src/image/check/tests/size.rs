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

//! `size_test.go`.

use crate::db::repo::image_checks::ImageCheck;
use crate::db::testing::memory;
use crate::image::check::testing::{
    FakeRegistry, StepClock, check_rows, fetch_service, insert_service, new_engine,
};
use crate::image::registry::RemoteDigest;

/// The one row of `image_ref` (`onlyCheckRow`).
async fn only_check_row(db: &sqlx::SqlitePool, image_ref: &str) -> ImageCheck {
    let mut rows = check_rows(db, image_ref).await;
    assert_eq!(rows.len(), 1, "check rows of {image_ref}");
    rows.remove(0)
}

/// Go: `TestCheck_PersistsTheSizeTheRegistryDeclared`
/// The size rides the resolution the digest came from, into the result and the row.
#[tokio::test]
async fn check_persists_the_size_the_registry_declared() {
    let db = memory().await;
    insert_service(&db, "svc-size", "nginx:latest", "sha256:running", "").await;
    let registry = FakeRegistry::answering(RemoteDigest {
        digest: "sha256:new".to_owned(),
        size_bytes: 42_000_000,
        ..RemoteDigest::default()
    });
    let engine = new_engine(&db, registry, &StepClock::new());

    let checked = engine.check(&fetch_service(&db, "svc-size").await).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    assert_eq!(checked.result.size_bytes, 42_000_000);
    assert_eq!(
        only_check_row(&db, "nginx:latest").await.size_bytes,
        Some(42_000_000)
    );
}

/// Go: `TestCheck_UnsizedResolutionStoresNothing`
/// A resolution that could not be sized stores no size: zero is unknown, not an empty image.
#[tokio::test]
async fn check_unsized_resolution_stores_nothing() {
    let db = memory().await;
    insert_service(&db, "svc-unsized", "nginx:latest", "sha256:running", "").await;
    let registry = FakeRegistry::answering(RemoteDigest {
        digest: "sha256:new".to_owned(),
        ..RemoteDigest::default()
    });
    let engine = new_engine(&db, registry, &StepClock::new());

    let checked = engine.check(&fetch_service(&db, "svc-unsized").await).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    assert_eq!(only_check_row(&db, "nginx:latest").await.size_bytes, None);
}
