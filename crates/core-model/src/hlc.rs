use serde::{Deserialize, Serialize};
use std::cmp::Ordering;
use std::sync::Mutex;

use crate::now_ms;

/// Hybrid Logical Clock (HLC) timestamp for deterministic Last-Write-Wins (LWW)
/// conflict resolution across devices without relying on perfectly synchronized wall clocks.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct HlcTimestamp {
    pub physical_ms: i64,
    pub logical: u32,
    pub node_id: String,
}

impl HlcTimestamp {
    pub fn new(physical_ms: i64, logical: u32, node_id: impl Into<String>) -> Self {
        Self {
            physical_ms,
            logical,
            node_id: node_id.into(),
        }
    }

    pub fn zero(node_id: impl Into<String>) -> Self {
        Self::new(0, 0, node_id)
    }
}

impl Ord for HlcTimestamp {
    fn cmp(&self, other: &Self) -> Ordering {
        self.physical_ms
            .cmp(&other.physical_ms)
            .then_with(|| self.logical.cmp(&other.logical))
            .then_with(|| self.node_id.cmp(&other.node_id))
    }
}

impl PartialOrd for HlcTimestamp {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

/// Thread-safe HLC generator bound to a local device node ID.
#[derive(Debug)]
pub struct HlcClock {
    node_id: String,
    state: Mutex<(i64, u32)>,
}

impl HlcClock {
    pub fn new(node_id: impl Into<String>) -> Self {
        Self {
            node_id: node_id.into(),
            state: Mutex::new((0, 0)),
        }
    }

    pub fn node_id(&self) -> &str {
        &self.node_id
    }

    /// Produce a strictly monotonically increasing HLC timestamp for a local event.
    pub fn tick(&self) -> HlcTimestamp {
        self.tick_with_physical(now_ms())
    }

    pub fn tick_with_physical(&self, wall_ms: i64) -> HlcTimestamp {
        let mut guard = self.state.lock().expect("hlc mutex poisoned");
        let (last_ms, last_logical) = *guard;
        let next = if wall_ms > last_ms {
            (wall_ms, 0)
        } else {
            (last_ms, last_logical.saturating_add(1))
        };
        *guard = next;
        HlcTimestamp::new(next.0, next.1, self.node_id.clone())
    }

    /// Merge a remote timestamp into the local clock to preserve causal ordering.
    pub fn observe(&self, remote: &HlcTimestamp) -> HlcTimestamp {
        self.observe_with_physical(remote, now_ms())
    }

    pub fn observe_with_physical(&self, remote: &HlcTimestamp, wall_ms: i64) -> HlcTimestamp {
        let mut guard = self.state.lock().expect("hlc mutex poisoned");
        let (last_ms, last_logical) = *guard;
        let max_ms = wall_ms.max(last_ms).max(remote.physical_ms);
        let next_logical = if max_ms == last_ms && max_ms == remote.physical_ms {
            last_logical.max(remote.logical).saturating_add(1)
        } else if max_ms == last_ms {
            last_logical.saturating_add(1)
        } else if max_ms == remote.physical_ms {
            remote.logical.saturating_add(1)
        } else {
            0
        };
        *guard = (max_ms, next_logical);
        HlcTimestamp::new(max_ms, next_logical, self.node_id.clone())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hlc_is_strictly_monotonic_even_when_wall_clock_stalls() {
        let clock = HlcClock::new("device-a");
        let t1 = clock.tick_with_physical(1_000);
        let t2 = clock.tick_with_physical(1_000);
        let t3 = clock.tick_with_physical(900);
        assert!(t1 < t2);
        assert!(t2 < t3);
        assert_eq!(t3.physical_ms, 1_000);
        assert_eq!(t3.logical, 2);
    }

    #[test]
    fn hlc_observe_advances_past_remote_clock() {
        let clock_a = HlcClock::new("device-a");
        let remote = HlcTimestamp::new(5_000, 3, "device-b");
        let merged = clock_a.observe_with_physical(&remote, 1_000);
        assert!(merged > remote);
        assert_eq!(merged.physical_ms, 5_000);
        assert_eq!(merged.logical, 4);
    }
}
