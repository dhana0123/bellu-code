//! Alias grouping (Req 15.11, design "Vuln_Engine").
//!
//! Records that share any identifier (`id` or an alias, directly or through
//! other records) form one group. Same idea as a common alias-grouping approach: a
//! disjoint set where a record joins the group of any earlier record that
//! claimed one of its identifiers. A record that lists many CVEs merges them
//! into one group; this over-merge is accepted.
use std::collections::{BTreeSet, HashMap};

use crate::record::Record;

/// One alias group of a single package.
#[derive(Debug)]
pub struct Group<'a> {
    /// Display id: the CVE if present, else the lowest ecosystem-specific id,
    /// else a GHSA id.
    pub id: String,
    /// Every other identifier of the group, sorted.
    pub aliases: Vec<String>,
    /// The records of the group in input order.
    pub members: Vec<&'a Record>,
}

struct Dsu(Vec<usize>);

impl Dsu {
    fn find(&mut self, mut n: usize) -> usize {
        while self.0[n] != n {
            self.0[n] = self.0[self.0[n]];
            n = self.0[n];
        }
        n
    }
    /// The smaller index becomes the leader, so a group's leader is its
    /// earliest record.
    fn union(&mut self, a: usize, b: usize) {
        let (a, b) = (self.find(a), self.find(b));
        if a != b {
            self.0[a.max(b)] = a.min(b);
        }
    }
}

/// Sort rank of an id: CVE, then ecosystem-specific, then GHSA.
fn rank(id: &str) -> u8 {
    let prefix = id.split('-').next().unwrap_or("");
    match prefix.to_ascii_uppercase().as_str() {
        "CVE" => 0,
        "GHSA" => 2,
        _ => 1,
    }
}

fn id_order(a: &String, b: &String) -> std::cmp::Ordering {
    rank(a).cmp(&rank(b)).then_with(|| a.cmp(b))
}

/// Groups `records` by shared identifiers. Groups come in the order of their
/// first record.
pub fn group_records<'a>(records: &[&'a Record]) -> Vec<Group<'a>> {
    let mut dsu = Dsu((0..records.len()).collect());
    let mut claimed: HashMap<&str, usize> = HashMap::new();
    for (i, r) in records.iter().enumerate() {
        let ids = std::iter::once(&r.osv.id).chain(&r.osv.aliases);
        for id in ids.filter(|s| !s.is_empty()) {
            match claimed.get(id.as_str()) {
                Some(&first) => dsu.union(i, first),
                None => {
                    claimed.insert(id.as_str(), i);
                }
            }
        }
    }
    let mut order: Vec<usize> = Vec::new();
    let mut by_leader: HashMap<usize, Vec<&'a Record>> = HashMap::new();
    for (i, r) in records.iter().enumerate() {
        let leader = dsu.find(i);
        let entry = by_leader.entry(leader).or_default();
        if entry.is_empty() {
            order.push(leader);
        }
        entry.push(r);
    }
    order
        .into_iter()
        .filter_map(|leader| {
            let members = by_leader.remove(&leader)?;
            let mut ids: BTreeSet<String> = BTreeSet::new();
            for m in &members {
                ids.insert(m.osv.id.clone());
                ids.extend(m.osv.aliases.iter().cloned());
            }
            ids.retain(|s| !s.is_empty());
            let mut sorted: Vec<String> = ids.into_iter().collect();
            sorted.sort_by(id_order);
            let id = sorted.first()?.clone();
            sorted.retain(|s| *s != id);
            sorted.sort();
            Some(Group {
                id,
                aliases: sorted,
                members,
            })
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn rec(id: &str, aliases: &[&str]) -> Record {
        let mut r = Record::default();
        r.osv.id = id.to_owned();
        r.osv.aliases = aliases.iter().map(|s| (*s).to_owned()).collect();
        r
    }

    fn ids(groups: &[Group<'_>]) -> Vec<String> {
        groups.iter().map(|g| g.id.clone()).collect()
    }

    #[test]
    fn shared_cve_joins_ghsa_and_osv_ids() {
        let a = rec("GHSA-aaaa-bbbb-cccc", &["CVE-2024-1"]);
        let b = rec("PYSEC-2024-9", &["CVE-2024-1"]);
        let g = group_records(&[&a, &b]);
        assert_eq!(g.len(), 1);
        assert_eq!(g[0].id, "CVE-2024-1");
        assert_eq!(g[0].aliases, ["GHSA-aaaa-bbbb-cccc", "PYSEC-2024-9"]);
        assert_eq!(g[0].members.len(), 2);
    }

    #[test]
    fn grouping_is_transitive_and_order_independent() {
        let a = rec("A-1", &["X"]);
        let b = rec("B-1", &["Y"]);
        let c = rec("C-1", &["X", "Y"]);
        let one = group_records(&[&a, &b, &c]);
        let two = group_records(&[&c, &b, &a]);
        assert_eq!(one.len(), 1);
        assert_eq!(two.len(), 1);
        assert_eq!(one[0].id, two[0].id);
        assert_eq!(one[0].aliases, two[0].aliases);
    }

    #[test]
    fn display_id_prefers_cve_then_ecosystem_then_ghsa() {
        let a = rec("GHSA-1111-2222-3333", &["RUSTSEC-2024-0001"]);
        assert_eq!(group_records(&[&a])[0].id, "RUSTSEC-2024-0001");
        let b = rec("GHSA-1111-2222-3333", &[]);
        assert_eq!(group_records(&[&b])[0].id, "GHSA-1111-2222-3333");
        let c = rec(
            "GHSA-1111-2222-3333",
            &["CVE-2023-5", "CVE-2023-4", "GO-2023-1"],
        );
        let g = group_records(&[&c]);
        assert_eq!(g[0].id, "CVE-2023-4");
        assert_eq!(
            g[0].aliases,
            ["CVE-2023-5", "GHSA-1111-2222-3333", "GO-2023-1"]
        );
    }

    #[test]
    fn unrelated_records_stay_apart_in_input_order() {
        let a = rec("GHSA-1", &["CVE-1"]);
        let b = rec("GHSA-2", &["CVE-2"]);
        let g = group_records(&[&a, &b]);
        assert_eq!(ids(&g), ["CVE-1", "CVE-2"]);
    }

    #[test]
    fn empty_ids_do_not_bridge_groups() {
        let a = rec("A-1", &[""]);
        let b = rec("B-1", &[""]);
        assert_eq!(group_records(&[&a, &b]).len(), 2);
    }
}
