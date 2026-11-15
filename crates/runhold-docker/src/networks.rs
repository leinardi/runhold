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

//! Networks (`internal/dockerclient/networks.go`).

use std::collections::BTreeMap;

use serde::Deserialize;
use serde_json::{Map, Value};

use crate::client::{Client, rfc3339};
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};
use crate::netip;

/// One network's facts (`NetworkInfo`).
#[derive(Clone, Debug, Default, PartialEq)]
pub struct NetworkInfo {
    /// The network's ID.
    pub network_id: String,
    /// Its name.
    pub name: String,
    /// Its driver.
    pub driver: String,
    /// `local`, `swarm` or `global`.
    pub scope: String,
    /// `{"driver": …, "configs": [{"subnet": …, "gateway": …}]}`.
    pub ipam: Map<String, Value>,
    /// The labels; `None` when the engine sent none.
    pub labels: Option<BTreeMap<String, String>>,
    /// Whether it is internal.
    pub internal: bool,
    /// Whether standalone containers may attach.
    pub attachable: bool,
    /// Whether it is the routing mesh.
    pub ingress: bool,
    /// When this was read, RFC 3339 UTC.
    pub collected_at: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Summary {
    #[serde(rename = "Id")]
    id: String,
    name: String,
    driver: String,
    scope: String,
    #[serde(rename = "IPAM")]
    ipam: Ipam,
    labels: Option<BTreeMap<String, String>>,
    internal: bool,
    attachable: bool,
    ingress: bool,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Ipam {
    driver: String,
    config: Option<Vec<IpamConfig>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct IpamConfig {
    subnet: String,
    gateway: String,
}

impl Client {
    /// Every network the engine sees (`ListNetworks`).
    ///
    /// # Errors
    ///
    /// When the list fails (`network list: …`), or holds an address Go would refuse.
    pub async fn list_networks(&self, cx: &CallContext) -> Result<Vec<NetworkInfo>, Error> {
        let networks = self
            .get::<Option<Vec<Summary>>>(cx, "network list", "/networks", "")
            .await?
            .unwrap_or_default();
        let now = rfc3339(self.now());
        networks
            .into_iter()
            .map(|summary| network_info_from_summary(summary, &now))
            .collect()
    }
}

fn network_info_from_summary(summary: Summary, collected_at: &str) -> Result<NetworkInfo, Error> {
    Ok(NetworkInfo {
        ipam: build_ipam_map(&summary.ipam)?,
        network_id: summary.id,
        name: summary.name,
        driver: summary.driver,
        scope: summary.scope,
        labels: summary.labels,
        internal: summary.internal,
        attachable: summary.attachable,
        ingress: summary.ingress,
        collected_at: collected_at.to_owned(),
    })
}

/// The IPAM block as the inventory carries it (`buildIPAMMap`): an unset subnet or gateway stays
/// empty, as the daemon sent it.
fn build_ipam_map(ipam: &Ipam) -> Result<Map<String, Value>, Error> {
    let refused =
        |message: String| Error::new(ErrorKind::Other, format!("network list: {message}"));
    let mut configs = Vec::new();
    for config in ipam.config.as_deref().unwrap_or_default() {
        let subnet = netip::prefix(&config.subnet).map_err(refused)?;
        let gateway = netip::addr(&config.gateway).map_err(refused)?;
        let mut entry = Map::new();
        entry.insert(
            "subnet".to_owned(),
            Value::String(subnet.unwrap_or_default()),
        );
        entry.insert(
            "gateway".to_owned(),
            Value::String(gateway.unwrap_or_default()),
        );
        configs.push(Value::Object(entry));
    }
    let mut map = Map::new();
    map.insert("driver".to_owned(), Value::String(ipam.driver.clone()));
    map.insert("configs".to_owned(), Value::Array(configs));
    Ok(map)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `TestZeroAddresses_StayEmpty_IPAM`
    #[test]
    fn zero_addresses_stay_empty_ipam() {
        let ipam = Ipam {
            driver: "default".to_owned(),
            config: Some(vec![
                IpamConfig::default(),
                IpamConfig {
                    subnet: "10.20.0.0/16".to_owned(),
                    gateway: String::new(),
                },
                IpamConfig {
                    subnet: "fd00::/64".to_owned(),
                    gateway: "fd00::1".to_owned(),
                },
            ]),
        };
        assert_eq!(
            Value::Object(build_ipam_map(&ipam).unwrap()),
            serde_json::json!({
                "driver": "default",
                "configs": [
                    {"subnet": "", "gateway": ""},
                    {"subnet": "10.20.0.0/16", "gateway": ""},
                    {"subnet": "fd00::/64", "gateway": "fd00::1"},
                ],
            })
        );
    }

    /// Go: `TestComputedPin_NetworkIPAM`
    #[tokio::test]
    async fn computed_pin_network_ipam() {
        use docker_client::test_util::Reply;

        let engine = crate::test_support::Engine::start(&[(
            "/networks",
            Reply::ok(include_str!("../testdata/pin-networks.json")),
        )]);
        let got: BTreeMap<String, Value> = engine
            .client()
            .list_networks(&engine.cx())
            .await
            .unwrap()
            .into_iter()
            .map(|network| (network.network_id, Value::Object(network.ipam)))
            .collect();
        let none = serde_json::json!({"driver": "default", "configs": []});
        let one = |subnet: &str, gateway: &str| serde_json::json!({"driver": "default", "configs": [{"subnet": subnet, "gateway": gateway}]});
        let want = BTreeMap::from([
            ("n-bridge".to_owned(), one("172.17.0.0/16", "172.17.0.1")),
            ("n-free".to_owned(), one("172.20.0.0/16", "172.20.0.1")),
            ("n-busy".to_owned(), one("172.21.0.0/16", "")),
            ("n-prot".to_owned(), none.clone()),
            (
                "n-swarm".to_owned(),
                serde_json::json!({"driver": "default", "configs": [
                    {"subnet": "10.0.1.0/24", "gateway": "10.0.1.1"},
                    {"subnet": "fd00:1::/64", "gateway": "fd00:1::1"},
                ]}),
            ),
            ("n-new".to_owned(), none.clone()),
            ("n-cfg".to_owned(), none),
        ]);
        assert_eq!(got, want);
    }
}
