//! When all is there of what somebody said who has let go of the key. The microphone can be late by as much as `LATEST`, nobody
//! says by how much, and it changes. So it stays on until their voice is over, and what is known of how late it is
//! makes that shorter or longer. It knows no device and no window.

use std::time::{Duration, Instant};

use crate::echo::LATEST;

/// The end of the last word is often still on its way, also from a quick microphone.
const LEAST: Duration = Duration::from_millis(250);
/// A noisy room, or nobody who says a word, does not hold it for longer.
pub const MOST: Duration = LEAST.saturating_add(Duration::from_millis(LATEST as u64));
/// The voice is over after so long without one: a short pause in a sentence is no end.
const OVER: Duration = Duration::from_millis(600);
/// The same where all that was said has surely come: then this is only the end of a word.
const ENDS: Duration = Duration::from_millis(250);
/// If Swarm's voice is still to come out of the microphone when the key is pressed, it does so before that.
const SOON: Duration = Duration::from_millis(300);

#[derive(Clone, Copy)]
pub struct Tail {
    pub let_go: Instant,
    /// They speak after this, so the microphone is no later than their first voice comes.
    pub pressed: Instant,
    /// If that voice can be Swarm's, how long it was silent then: theirs comes at least so long after the last of it.
    pub echoes: Option<Duration>,
    /// How late it was when Swarm last heard itself in it.
    pub late: Option<Duration>,
}

impl Tail {
    /// `first` is when the first voice came, and `quiet` how much sound without one came since the last.
    pub fn is_over(&self, first: Option<Instant>, quiet: Duration, now: Instant) -> bool {
        let since = now.saturating_duration_since(self.let_go);
        let Some(first) = first.filter(|_| since < MOST) else { return since >= MOST };
        let first = first.saturating_duration_since(self.pressed);
        // Swarm's end would go on at once, unless it was cut off in one of its pauses.
        let own = self.echoes.filter(|silent| silent.is_zero() || first < SOON);
        let all = own.is_none() && since >= first;
        since >= LEAST && if all { quiet >= ENDS } else { quiet >= OVER + own.unwrap_or_default() && since >= self.late.unwrap_or_default() }
    }
}
