//! Cooperative per-thread deadline (design: SAST_Engine "Parsing").
//!
//! Nothing here interrupts running code. Callers poll [`expired`]: the parse
//! progress callback does, and later tasks poll between rules and at each
//! function in the taint pass.

use std::cell::Cell;
use std::time::{Duration, Instant};

thread_local! {
    static DEADLINE: Cell<Option<Instant>> = const { Cell::new(None) };
}

/// Sets (or clears) the deadline of the current thread.
pub fn set_deadline(deadline: Option<Instant>) {
    DEADLINE.with(|d| d.set(deadline));
}

/// True once the current thread's deadline has passed. No deadline: never.
pub fn expired() -> bool {
    DEADLINE.with(|d| d.get().is_some_and(|t| Instant::now() >= t))
}

/// Time left before the deadline; `None` when no deadline is set.
pub fn remaining() -> Option<Duration> {
    DEADLINE.with(|d| d.get().map(|t| t.saturating_duration_since(Instant::now())))
}

/// Sets a deadline `budget` from now and restores the previous one on drop,
/// so scopes nest and a panic cannot leak a stale deadline.
#[must_use = "the deadline is cleared when the guard drops"]
pub struct DeadlineGuard {
    previous: Option<Instant>,
}

impl DeadlineGuard {
    pub fn new(budget: Duration) -> Self {
        let previous = DEADLINE.with(Cell::get);
        let now = Instant::now();
        let new = now
            .checked_add(budget)
            .unwrap_or(now + Duration::from_secs(86_400));
        // A nested scope never extends an outer deadline.
        set_deadline(Some(previous.map_or(new, |p| p.min(new))));
        DeadlineGuard { previous }
    }
}

impl Drop for DeadlineGuard {
    fn drop(&mut self) {
        set_deadline(self.previous);
    }
}
