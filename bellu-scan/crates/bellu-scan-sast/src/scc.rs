//! Strongly connected components of the Call_Graph and their levels.
//!
//! Iterative Tarjan (no recursion, so deep call chains cannot overflow the
//! stack). Each SCC gets a level: 0 for an SCC that calls no other SCC (a
//! leaf), otherwise 1 + the max level of the SCCs it calls. Edges inside an
//! SCC (including self-calls) do not raise the level. Analyzing levels in
//! ascending order therefore finishes every callee SCC before its callers.

use crate::callgraph::CallGraph;

/// The SCC condensation of a graph.
///
/// SCC ids are numbered by their smallest node, so SCC `0` contains node 0,
/// and the order does not depend on edge order or threads.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Condensation {
    /// Members of each SCC, sorted ascending.
    pub sccs: Vec<Vec<usize>>,
    /// True when the SCC has more than one member or a self-call.
    pub cyclic: Vec<bool>,
    /// Level of each SCC (leaves are level 0).
    pub level: Vec<usize>,
    /// SCC id of each node.
    pub scc_of: Vec<usize>,
    /// `by_level[l]` = the SCC ids of level `l`, ascending. Levels ascend, so
    /// callees come before callers.
    pub by_level: Vec<Vec<usize>>,
}

const UNSEEN: usize = usize::MAX;

/// Condenses the graph with nodes `0..n` and successors `succ(v)`.
/// Successors `>= n` are ignored.
pub(crate) fn condense<'a, F>(n: usize, succ: F) -> Condensation
where
    F: Fn(usize) -> &'a [usize],
{
    let mut index = vec![UNSEEN; n];
    let mut low = vec![0usize; n];
    let mut on_stack = vec![false; n];
    let mut stack: Vec<usize> = Vec::new();
    // Explicit DFS stack: (node, next successor position).
    let mut call: Vec<(usize, usize)> = Vec::new();
    // Tarjan SCC id of each node, in emission order (callees first).
    let mut comp = vec![UNSEEN; n];
    let mut emitted: Vec<Vec<usize>> = Vec::new();
    let mut next = 0usize;

    for root in 0..n {
        if index[root] != UNSEEN {
            continue;
        }
        index[root] = next;
        low[root] = next;
        next += 1;
        stack.push(root);
        on_stack[root] = true;
        call.push((root, 0));
        while let Some(top) = call.last_mut() {
            let (v, i) = *top;
            let s = succ(v);
            if i < s.len() {
                top.1 += 1;
                let w = s[i];
                if w >= n {
                    continue;
                }
                if index[w] == UNSEEN {
                    index[w] = next;
                    low[w] = next;
                    next += 1;
                    stack.push(w);
                    on_stack[w] = true;
                    call.push((w, 0));
                } else if on_stack[w] {
                    low[v] = low[v].min(index[w]);
                }
                continue;
            }
            call.pop();
            if let Some(&(p, _)) = call.last() {
                low[p] = low[p].min(low[v]);
            }
            if low[v] == index[v] {
                let id = emitted.len();
                let mut members = Vec::new();
                while let Some(w) = stack.pop() {
                    on_stack[w] = false;
                    comp[w] = id;
                    members.push(w);
                    if w == v {
                        break;
                    }
                }
                members.sort_unstable();
                emitted.push(members);
            }
        }
    }

    // Levels and cycle flags in emission order: every callee SCC is emitted
    // before its callers, so its level is already known.
    let mut level_e = vec![0usize; emitted.len()];
    let mut cyclic_e = vec![false; emitted.len()];
    for (c, members) in emitted.iter().enumerate() {
        let mut lvl = 0;
        let mut cyc = members.len() > 1;
        for &v in members {
            for &w in succ(v) {
                if w >= n {
                    continue;
                }
                if comp[w] == c {
                    cyc |= w == v;
                } else {
                    lvl = lvl.max(level_e[comp[w]] + 1);
                }
            }
        }
        level_e[c] = lvl;
        cyclic_e[c] = cyc;
    }

    // Renumber by smallest member.
    let mut renum = vec![UNSEEN; emitted.len()];
    let mut order = Vec::with_capacity(emitted.len());
    for &c in &comp {
        if renum[c] == UNSEEN {
            renum[c] = order.len();
            order.push(c);
        }
    }
    let scc_of: Vec<usize> = comp.iter().map(|&c| renum[c]).collect();
    let level: Vec<usize> = order.iter().map(|&c| level_e[c]).collect();
    let cyclic: Vec<bool> = order.iter().map(|&c| cyclic_e[c]).collect();
    let mut slots: Vec<Option<Vec<usize>>> = emitted.into_iter().map(Some).collect();
    let sccs: Vec<Vec<usize>> = order
        .iter()
        .map(|&c| slots[c].take().unwrap_or_default())
        .collect();
    let levels = level.iter().max().map_or(0, |m| m + 1);
    let mut by_level = vec![Vec::new(); levels];
    for (id, &l) in level.iter().enumerate() {
        by_level[l].push(id);
    }
    Condensation {
        sccs,
        cyclic,
        level,
        scc_of,
        by_level,
    }
}

/// Condenses an adjacency list.
#[cfg(test)]
pub(crate) fn condense_adj(adj: &[Vec<usize>]) -> Condensation {
    condense(adj.len(), |v| adj[v].as_slice())
}

/// Condenses the Call_Graph.
pub(crate) fn condense_graph(g: &CallGraph) -> Condensation {
    condense(g.nodes().len(), |v| g.callees(v))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn empty() {
        let c = condense_adj(&[]);
        assert_eq!(c, Condensation::default());
    }

    #[test]
    fn chain() {
        // 0 -> 1 -> 2
        let c = condense_adj(&[vec![1], vec![2], vec![]]);
        assert_eq!(c.sccs, vec![vec![0], vec![1], vec![2]]);
        assert_eq!(c.cyclic, vec![false; 3]);
        assert_eq!(c.level, vec![2, 1, 0]);
        assert_eq!(c.by_level, vec![vec![2], vec![1], vec![0]]);
        assert_eq!(c.scc_of, vec![0, 1, 2]);
    }

    #[test]
    fn self_loop() {
        // 0 -> 0, 0 -> 1
        let c = condense_adj(&[vec![0, 1], vec![]]);
        assert_eq!(c.sccs, vec![vec![0], vec![1]]);
        assert_eq!(c.cyclic, vec![true, false]);
        assert_eq!(c.level, vec![1, 0]);
        assert_eq!(c.by_level, vec![vec![1], vec![0]]);
    }

    #[test]
    fn two_node_cycle() {
        // 2 -> 0 <-> 1 -> 3
        let c = condense_adj(&[vec![1], vec![0, 3], vec![0], vec![]]);
        assert_eq!(c.sccs, vec![vec![0, 1], vec![2], vec![3]]);
        assert_eq!(c.cyclic, vec![true, false, false]);
        assert_eq!(c.scc_of, vec![0, 0, 1, 2]);
        assert_eq!(c.level, vec![1, 2, 0]);
        assert_eq!(c.by_level, vec![vec![2], vec![0], vec![1]]);
    }

    #[test]
    fn diamond() {
        // 0 -> 1, 0 -> 2, 1 -> 3, 2 -> 3
        let c = condense_adj(&[vec![1, 2], vec![3], vec![3], vec![]]);
        assert_eq!(c.sccs.len(), 4);
        assert_eq!(c.cyclic, vec![false; 4]);
        assert_eq!(c.level, vec![2, 1, 1, 0]);
        assert_eq!(c.by_level, vec![vec![3], vec![1, 2], vec![0]]);
    }

    #[test]
    fn edge_order_does_not_matter() {
        let a = condense_adj(&[vec![1, 2], vec![3], vec![3, 1], vec![2]]);
        let b = condense_adj(&[vec![2, 1], vec![3], vec![1, 3], vec![2]]);
        assert_eq!(a, b);
        assert_eq!(a.sccs, vec![vec![0], vec![1, 2, 3]]);
        assert_eq!(a.cyclic, vec![false, true]);
        assert_eq!(a.by_level, vec![vec![1], vec![0]]);
    }

    #[test]
    fn call_graph() {
        // Two opaque files, one node each: file 0 calls file 1.
        let mut g = CallGraph::new(&[None, None]);
        g.set_callees(0, vec![vec![1]]);
        let c = condense_graph(&g);
        assert_eq!(c.sccs, vec![vec![0], vec![1]]);
        assert_eq!(c.by_level, vec![vec![1], vec![0]]);
    }

    #[test]
    fn deep_chain_no_stack_overflow() {
        const N: usize = 200_000;
        let adj: Vec<Vec<usize>> = (0..N)
            .map(|v| if v + 1 < N { vec![v + 1] } else { vec![] })
            .collect();
        let c = condense_adj(&adj);
        assert_eq!(c.sccs.len(), N);
        assert_eq!(c.level[0], N - 1);
        assert_eq!(c.level[N - 1], 0);
        assert_eq!(c.by_level.len(), N);
        assert!(c.cyclic.iter().all(|&x| !x));
    }

    #[test]
    fn deep_cycle_no_stack_overflow() {
        const N: usize = 200_000;
        let adj: Vec<Vec<usize>> = (0..N).map(|v| vec![(v + 1) % N]).collect();
        let c = condense_adj(&adj);
        assert_eq!(c.sccs.len(), 1);
        assert_eq!(c.sccs[0].len(), N);
        assert_eq!(c.cyclic, vec![true]);
        assert_eq!(c.by_level, vec![vec![0]]);
    }
}
