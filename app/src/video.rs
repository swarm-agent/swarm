//! A video from a file, beside a chat. The Chrome of this PC plays it in a page of our own, `video.html`, and gets it from Swarm in
//! pieces while it plays. So nothing here knows what is in a video.

use std::sync::{Arc, Mutex, PoisonError};

use crate::files::Version;
use crate::page::{self, Site};
use crate::swarm::Api;

const PLAYER: &str = include_str!("video.html");

/// One version of it.
#[derive(Clone)]
pub struct Video {
    api: Api,
    id: String,
    version: Version,
    /// Why the last piece did not arrive.
    failed: Arc<Mutex<String>>,
}

impl Video {
    pub fn new(api: Api, id: &str, version: &Version) -> Video {
        Video { api, id: id.into(), version: version.clone(), failed: Default::default() }
    }

    pub fn is(&self, other: &Video) -> bool {
        Arc::ptr_eq(&self.failed, &other.failed)
    }

    /// For the view: the player, the video, and `why` with what went wrong.
    pub fn site(&self) -> Site {
        let (path, v, failed) = (format!("video-{}", self.version.hash), self.clone(), self.failed.clone());
        let player = PLAYER.replace("VIDEO", &path);
        let files = move |path: &str| {
            Ok(match path {
                "index.html" => Some(player.clone().into_bytes()),
                "why" => Some(failed.lock().unwrap_or_else(PoisonError::into_inner).clone().into_bytes()),
                _ => None,
            })
        };
        let piece = move |from, size| {
            let got = v.api.piece(&v.id, &v.version, from, size);
            *v.failed.lock().unwrap_or_else(PoisonError::into_inner) = got.as_ref().err().cloned().unwrap_or_default();
            got
        };
        Site { id: self.id.clone(), start: "index.html".into(), files: Arc::new(files), video: Some(page::Video { path, size: self.version.size, piece: Arc::new(piece) }) }
    }
}
