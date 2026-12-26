//! Sound on a system that nobody has written it for yet. It has what sound_linux.rs has.

const NOT_YET: &str = "The app cannot use sound on this system yet.";

pub struct Microphone(());

impl Microphone {
    pub fn open(_: u32) -> Result<Microphone, String> {
        Err(NOT_YET.into())
    }

    pub fn read(&mut self, _: &mut [i16]) -> Result<usize, String> {
        Err(NOT_YET.into())
    }
}

pub struct Speaker(());

impl Speaker {
    pub fn open(_: u32) -> Result<Speaker, String> {
        Err(NOT_YET.into())
    }

    pub fn write(&mut self, _: &[i16]) -> Result<(), String> {
        Err(NOT_YET.into())
    }

    pub fn begin(&mut self) {}

    pub fn waits(&self) -> u64 {
        0
    }

    pub fn finish(&mut self) {}
}
