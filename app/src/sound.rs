//! The microphone and the loudspeaker of this PC: 16 bit samples, one channel, at the rate that
//! somebody asks for. Each system has a file of its own with the same two things in it.

#[cfg(target_os = "linux")]
#[path = "sound_linux.rs"]
mod system;
#[cfg(not(target_os = "linux"))]
#[path = "sound_other.rs"]
mod system;

pub use system::{Microphone, Speaker};
