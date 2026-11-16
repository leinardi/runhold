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

use std::path::{Path, PathBuf};

use super::{TlsError, Trust, trust};
use crate::config::Tls;
use crate::test_support::SelfSigned;

fn tls(ca_file: &Path, skip_verify: bool) -> Tls {
    Tls {
        ca_file: ca_file.to_owned(),
        skip_verify,
    }
}

/// A file holding `content`, kept while the directory lives.
#[expect(
    clippy::disallowed_methods,
    reason = "a test writes the CA file it reads"
)]
pub(crate) fn file(dir: &tempfile::TempDir, content: &str) -> PathBuf {
    let path = dir.path().join("ca.pem");
    std::fs::write(&path, content).expect("write");
    path
}

/// Go: `TestBuildTLSConfig_NoCA_NoSkipVerify`
#[test]
fn build_tls_config_no_ca_no_skip_verify() {
    let found = trust(&tls(Path::new(""), false)).expect("valid");
    assert!(matches!(found, Trust::System), "{found:?}");
}

/// Without a CA file, `skip_verify` accepts any certificate.
#[test]
fn build_tls_config_skip_verify_without_ca() {
    let found = trust(&tls(Path::new(""), true)).expect("valid");
    assert!(matches!(found, Trust::AnyCertificate), "{found:?}");
}

/// Go: `TestBuildTLSConfig_ValidCA`
#[test]
fn build_tls_config_valid_ca() {
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, &SelfSigned::new().pem);
    let found = trust(&tls(&path, false)).expect("valid");
    let Trust::CaFile(anchors) = found else {
        panic!("{found:?} does not trust the CA file");
    };
    assert_eq!(anchors.roots.len(), 1);
}

/// Go: `TestBuildTLSConfig_InvalidCAPath`
#[test]
fn build_tls_config_invalid_ca_path() {
    let error = trust(&tls(Path::new("/nonexistent/path/ca.pem"), false)).expect_err("refused");
    assert!(matches!(error, TlsError::ReadCaFile { .. }), "{error:?}");
    assert!(
        error
            .to_string()
            .starts_with("read TLS CA file \"/nonexistent/path/ca.pem\": "),
        "{error}"
    );
}

/// Go: `TestBuildTLSConfig_MalformedPEM`
#[test]
fn build_tls_config_malformed_pem() {
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, "not valid PEM data\n");
    let error = trust(&tls(&path, false)).expect_err("refused");
    assert_eq!(
        error.to_string(),
        format!("TLS CA file {path:?}: no valid PEM certificates found")
    );
}

/// Go: `TestBuildTLSConfig_SkipVerifyAndCA`: the CA file takes precedence.
#[test]
fn build_tls_config_skip_verify_and_ca() {
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, &SelfSigned::new().pem);
    let found = trust(&tls(&path, true)).expect("valid");
    assert!(matches!(found, Trust::CaFile(_)), "{found:?}");
}
