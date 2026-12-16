//! Engine selection and ordering (Requirements 1.1, 1.2; design "Run
//! phases" 3).

use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;

use bellu_scan_finding::Engine as EngineName;

use crate::engine::Engine;

/// Which of the registered Engines run, and in what order.
#[derive(Debug, Default, PartialEq, Eq)]
pub(crate) struct Plan {
    /// The selected names: one `engines[]` entry each.
    pub reported: BTreeSet<EngineName>,
    /// Indices into the registered Engines, dependencies first. Includes
    /// Engines added only because another one requires them.
    pub order: Vec<usize>,
    /// Registered Engines that cannot run, with the reason.
    pub blocked: BTreeMap<usize, String>,
}

struct Walk<'a> {
    engines: &'a [Arc<dyn Engine>],
    by_name: BTreeMap<EngineName, usize>,
    run: BTreeSet<usize>,
    blocked: BTreeMap<usize, String>,
    visiting: BTreeSet<usize>,
}

impl Walk<'_> {
    /// Adds Engine `i` and what it requires; returns whether it can run.
    fn visit(&mut self, i: usize) -> bool {
        if self.run.contains(&i) {
            return true;
        }
        if self.blocked.contains_key(&i) {
            return false;
        }
        if !self.visiting.insert(i) {
            self.blocked
                .insert(i, "dependency cycle between engines".to_owned());
            return false;
        }
        let mut reason = None;
        for r in self.engines[i].requires() {
            match self.by_name.get(r).copied() {
                None => {
                    reason = Some(format!("requires engine {r}, which is not available"));
                }
                Some(j) if !self.visit(j) => {
                    reason = Some(format!("requires engine {r}, which cannot run"));
                }
                Some(_) => {}
            }
            if reason.is_some() {
                break;
            }
        }
        self.visiting.remove(&i);
        match reason {
            None => {
                self.run.insert(i);
                true
            }
            Some(r) => {
                self.blocked.insert(i, r);
                false
            }
        }
    }
}

/// Builds the run list for the selected names. Required Engines are added
/// silently; an Engine whose requirement is missing is blocked.
pub(crate) fn plan(engines: &[Arc<dyn Engine>], selected: &BTreeSet<EngineName>) -> Plan {
    let mut w = Walk {
        engines,
        by_name: engines
            .iter()
            .enumerate()
            .map(|(i, e)| (e.name(), i))
            .collect(),
        run: BTreeSet::new(),
        blocked: BTreeMap::new(),
        visiting: BTreeSet::new(),
    };
    for (i, e) in engines.iter().enumerate() {
        if selected.contains(&e.selection_name()) {
            w.visit(i);
        }
    }
    // Dependencies first; ties by Engine name so the order is stable.
    let mut order = Vec::with_capacity(w.run.len());
    let mut left: Vec<usize> = w.run.iter().copied().collect();
    left.sort_by_key(|&i| (engines[i].name(), i));
    while !left.is_empty() {
        let ready = left.iter().position(|&i| {
            engines[i].requires().iter().all(|r| {
                w.by_name
                    .get(r)
                    .is_none_or(|j| !w.run.contains(j) || order.contains(j))
            })
        });
        order.push(left.remove(ready.unwrap_or(0)));
    }
    Plan {
        reported: selected.clone(),
        order,
        blocked: w.blocked,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::{Budget, EngineError, Interest, PrepareError, ScanContext, Sink};
    use bellu_scan_walker::{FileInput, FileMeta};

    pub(crate) struct Stub {
        pub name: EngineName,
        pub under: EngineName,
        pub requires: &'static [EngineName],
    }

    impl Stub {
        pub(crate) fn boxed(name: EngineName, requires: &'static [EngineName]) -> Arc<dyn Engine> {
            Arc::new(Stub {
                name,
                under: name,
                requires,
            })
        }
    }

    impl Engine for Stub {
        fn name(&self) -> EngineName {
            self.name
        }
        fn selection_name(&self) -> EngineName {
            self.under
        }
        fn version(&self) -> &'static str {
            "0"
        }
        fn requires(&self) -> &'static [EngineName] {
            self.requires
        }
        fn wants(&self, _: &FileMeta) -> Interest {
            Interest::Skip
        }
        fn prepare(&self, _: &ScanContext) -> Result<(), PrepareError> {
            Ok(())
        }
        fn scan_file(
            &self,
            _: &ScanContext,
            _: &FileInput,
            _: &Budget,
            _: &mut dyn Sink,
        ) -> Result<(), EngineError> {
            Ok(())
        }
    }

    use EngineName::{Code, License, Sbom, Secrets, Vuln};

    fn names(engines: &[Arc<dyn Engine>], p: &Plan) -> Vec<EngineName> {
        p.order.iter().map(|&i| engines[i].name()).collect()
    }

    #[test]
    fn requirements_are_added_and_ordered_first() {
        let engines = vec![
            Stub::boxed(Vuln, &[Sbom]),
            Stub::boxed(Sbom, &[]),
            Stub::boxed(Secrets, &[]),
        ];
        let p = plan(&engines, &[Vuln].into_iter().collect());
        assert_eq!(names(&engines, &p), [Sbom, Vuln]);
        assert_eq!(p.reported, [Vuln].into_iter().collect());
    }

    #[test]
    fn only_selected_engines_run() {
        let engines = vec![Stub::boxed(Secrets, &[]), Stub::boxed(Code, &[])];
        let p = plan(&engines, &[Code].into_iter().collect());
        assert_eq!(names(&engines, &p), [Code]);
    }

    #[test]
    fn license_runs_under_sbom_after_it() {
        let lic: Arc<dyn Engine> = Arc::new(Stub {
            name: License,
            under: Sbom,
            requires: &[Sbom],
        });
        let engines = vec![lic, Stub::boxed(Sbom, &[])];
        let p = plan(&engines, &[Sbom].into_iter().collect());
        assert_eq!(names(&engines, &p), [Sbom, License]);
    }

    #[test]
    fn missing_requirement_blocks_the_dependent() {
        let engines = vec![Stub::boxed(Vuln, &[Sbom])];
        let p = plan(&engines, &[Vuln].into_iter().collect());
        assert!(p.order.is_empty());
        assert!(p.blocked[&0].contains("sbom"));
    }

    #[test]
    fn a_cycle_blocks_instead_of_looping() {
        let engines = vec![Stub::boxed(Sbom, &[Vuln]), Stub::boxed(Vuln, &[Sbom])];
        let p = plan(&engines, &[Sbom, Vuln].into_iter().collect());
        assert!(p.order.is_empty());
        assert_eq!(p.blocked.len(), 2);
    }
}
