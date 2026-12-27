//! Sound on Linux, with ALSA, which PipeWire and PulseAudio answer to as well. Its library is
//! loaded when somebody first wants sound: the app builds without its headers and starts on a
//! computer that does not have it.

use std::ffi::{CStr, c_char, c_int, c_long, c_uint, c_ulong, c_void};
use std::sync::OnceLock;

const LIBRARY: &CStr = c"libasound.so.2";
/// The one that the person chose in their desktop.
const DEVICE: &CStr = c"default";

// From alsa/pcm.h.
const PLAYBACK: c_int = 0;
const CAPTURE: c_int = 1;
const NONBLOCK: c_int = 1;
const S16_LE: c_int = 2;
const INTERLEAVED: c_int = 3;
/// How much sound the device holds, in microseconds: the loudspeaker little, because it has to be quiet soon when
/// somebody talks over it.
const HEARS: c_uint = 200_000;
const PLAYS: c_uint = 100_000;

type Pcm = *mut c_void;

struct Alsa {
    open: unsafe extern "C" fn(*mut Pcm, *const c_char, c_int, c_int) -> c_int,
    nonblock: unsafe extern "C" fn(Pcm, c_int) -> c_int,
    set_params: unsafe extern "C" fn(Pcm, c_int, c_int, c_uint, c_uint, c_int, c_uint) -> c_int,
    start: unsafe extern "C" fn(Pcm) -> c_int,
    readi: unsafe extern "C" fn(Pcm, *mut c_void, c_ulong) -> c_long,
    writei: unsafe extern "C" fn(Pcm, *const c_void, c_ulong) -> c_long,
    recover: unsafe extern "C" fn(Pcm, c_int, c_int) -> c_int,
    delay: unsafe extern "C" fn(Pcm, *mut c_long) -> c_int,
    drain: unsafe extern "C" fn(Pcm) -> c_int,
    drop: unsafe extern "C" fn(Pcm) -> c_int,
    close: unsafe extern "C" fn(Pcm) -> c_int,
}

fn alsa() -> Result<&'static Alsa, String> {
    static ALSA: OnceLock<Option<Alsa>> = OnceLock::new();
    ALSA.get_or_init(|| unsafe {
        let library = libc::dlopen(LIBRARY.as_ptr(), libc::RTLD_NOW);
        if library.is_null() {
            return None;
        }
        // The type of each one is that of its field.
        macro_rules! find {
            ($name:literal) => {{
                let at = libc::dlsym(library, $name.as_ptr());
                if at.is_null() {
                    return None;
                }
                std::mem::transmute(at)
            }};
        }
        Some(Alsa {
            open: find!(c"snd_pcm_open"),
            nonblock: find!(c"snd_pcm_nonblock"),
            set_params: find!(c"snd_pcm_set_params"),
            start: find!(c"snd_pcm_start"),
            readi: find!(c"snd_pcm_readi"),
            writei: find!(c"snd_pcm_writei"),
            recover: find!(c"snd_pcm_recover"),
            delay: find!(c"snd_pcm_delay"),
            drain: find!(c"snd_pcm_drain"),
            drop: find!(c"snd_pcm_drop"),
            close: find!(c"snd_pcm_close"),
        })
    })
    .as_ref()
    .ok_or("This PC has no sound: the library libasound.so.2 is not there.".into())
}

struct Device {
    alsa: &'static Alsa,
    pcm: Pcm,
}

// ALSA lets any thread use it, one at a time.
unsafe impl Send for Device {}

impl Device {
    fn open(way: c_int, rate: u32, holds: c_uint, missing: &str) -> Result<Device, String> {
        let alsa = alsa()?;
        let mut pcm = std::ptr::null_mut();
        // Without waiting: another program can have it for hours.
        if unsafe { (alsa.open)(&mut pcm, DEVICE.as_ptr(), way, NONBLOCK) } < 0 {
            return Err(missing.into());
        }
        let d = Device { alsa, pcm };
        let good = unsafe { (alsa.nonblock)(pcm, 0) >= 0 && (alsa.set_params)(pcm, S16_LE, INTERLEAVED, 1, rate, 1, holds) >= 0 };
        if good { Ok(d) } else { Err(missing.into()) }
    }

    /// Goes on after sound was lost because the app was late, or the computer slept.
    fn recover(&self, why: c_long) -> bool {
        unsafe { (self.alsa.recover)(self.pcm, why as c_int, 1) >= 0 }
    }
}

impl Drop for Device {
    fn drop(&mut self) {
        unsafe {
            (self.alsa.drop)(self.pcm);
            (self.alsa.close)(self.pcm);
        }
    }
}

/// It is on until this is dropped.
pub struct Microphone(Device);

impl Microphone {
    pub fn open(rate: u32) -> Result<Microphone, String> {
        let d = Device::open(CAPTURE, rate, HEARS, "No microphone was found on this PC, or another program has it.")?;
        unsafe { (d.alsa.start)(d.pcm) };
        Ok(Microphone(d))
    }

    /// Waits for sound, and says how many samples there are.
    pub fn read(&mut self, into: &mut [i16]) -> Result<usize, String> {
        let d = &self.0;
        for _ in 0..3 {
            let n = unsafe { (d.alsa.readi)(d.pcm, into.as_mut_ptr().cast(), into.len() as c_ulong) };
            if n >= 0 {
                return Ok(n as usize);
            }
            if !d.recover(n) {
                break;
            }
            unsafe { (d.alsa.start)(d.pcm) };
        }
        Err("The microphone does not answer any more.".into())
    }
}

/// What waits in it when this is dropped is not played.
pub struct Speaker(Device);

impl Speaker {
    pub fn open(rate: u32) -> Result<Speaker, String> {
        Device::open(PLAYBACK, rate, PLAYS, "No loudspeaker was found on this PC, or another program has it.").map(Speaker)
    }

    /// Waits until there is room for all of it.
    pub fn write(&mut self, mut sound: &[i16]) -> Result<(), String> {
        let d = &self.0;
        let mut failed = 0;
        while !sound.is_empty() {
            let n = unsafe { (d.alsa.writei)(d.pcm, sound.as_ptr().cast(), sound.len() as c_ulong) };
            if n >= 0 {
                (sound, failed) = (&sound[n as usize..], 0);
            } else if failed == 3 || !d.recover(n) {
                return Err("The loudspeaker does not answer any more.".into());
            } else {
                failed += 1;
            }
        }
        Ok(())
    }

    /// Plays what is there now, and does not wait until the device is full. If it runs out then, it
    /// goes on when it is full.
    pub fn begin(&mut self) {
        unsafe { (self.0.alsa.start)(self.0.pcm) };
    }

    /// So many samples were written and are not heard yet.
    pub fn waits(&self) -> u64 {
        let mut n = 0;
        let good = unsafe { (self.0.alsa.delay)(self.0.pcm, &mut n) >= 0 };
        if good { n.max(0) as u64 } else { 0 }
    }

    /// Waits until everything is played.
    pub fn finish(&mut self) {
        unsafe { (self.0.alsa.drain)(self.0.pcm) };
    }
}
