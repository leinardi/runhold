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

//! An operating system and architecture spelled the way image indexes do
//! (`internal/platformname`).

/// The kernel's names for an architecture (`uname -m`, which Docker reports for a node and an
/// engine) with the OCI name and the variant the kernel name implies.
const ARCH_ALIASES: [(&str, &str, &str); 6] = [
    ("x86_64", "amd64", ""),
    ("aarch64", "arm64", ""),
    ("armv7l", "arm", "v7"),
    ("armv6l", "arm", "v6"),
    ("i386", "386", ""),
    ("i686", "386", ""),
];

/// An operating system, architecture and variant in OCI spelling.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Platform {
    /// The operating system, as given.
    pub os: String,
    /// The OCI architecture.
    pub arch: String,
    /// The variant, or empty.
    pub variant: String,
}

/// The OCI spelling of `os` and `arch` (`platformname.Normalize`). `arch` may carry its variant
/// (`arm/v7`); a value already in OCI spelling comes back unchanged, and an architecture it does
/// not know is passed through.
#[must_use]
pub fn normalize(os: &str, arch: &str) -> Platform {
    let (name, variant) = arch.split_once('/').unwrap_or((arch, ""));
    let (name, variant) = ARCH_ALIASES
        .iter()
        .find(|(kernel, _, _)| *kernel == name)
        .map_or((name, variant), |(_, oci, implied)| {
            (
                *oci,
                if variant.is_empty() {
                    *implied
                } else {
                    variant
                },
            )
        });
    Platform {
        os: os.to_owned(),
        arch: name.to_owned(),
        variant: variant.to_owned(),
    }
}

/// [`normalize`]'s architecture with its variant, `arm/v7` or `amd64` (`platformname.Arch`).
#[must_use]
pub fn arch(os: &str, arch: &str) -> String {
    let platform = normalize(os, arch);
    if platform.variant.is_empty() {
        platform.arch
    } else {
        format!("{}/{}", platform.arch, platform.variant)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `TestNormalize`
    #[test]
    fn normalize_cases() {
        let cases = [
            ("x86_64", "amd64", ""),
            ("aarch64", "arm64", ""),
            ("armv7l", "arm", "v7"),
            ("armv6l", "arm", "v6"),
            ("i386", "386", ""),
            ("i686", "386", ""),
            ("amd64", "amd64", ""),
            ("arm64", "arm64", ""),
            ("arm/v7", "arm", "v7"),
            ("arm64/v8", "arm64", "v8"),
            ("riscv64", "riscv64", ""),
            ("s390x", "s390x", ""),
            ("", "", ""),
        ];
        for (input, want_arch, want_variant) in cases {
            let platform = normalize("linux", input);
            assert_eq!(
                (
                    platform.os.as_str(),
                    platform.arch.as_str(),
                    platform.variant.as_str()
                ),
                ("linux", want_arch, want_variant),
                "{input:?}"
            );
            let once = arch("linux", input);
            assert_eq!(
                arch("linux", &once),
                once,
                "arch is not idempotent for {input:?}"
            );
        }
    }

    /// Go: `TestArch`
    #[test]
    fn arch_cases() {
        for (input, want) in [
            ("x86_64", "amd64"),
            ("armv7l", "arm/v7"),
            ("arm/v6", "arm/v6"),
            ("aarch64", "arm64"),
        ] {
            assert_eq!(arch("linux", input), want, "{input:?}");
        }
    }
}
