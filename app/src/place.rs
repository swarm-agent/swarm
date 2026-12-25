//! Where Swarm is: on this PC or on a server. The app keeps this itself, in a small file,
//! because it has to know it before it can ask any Swarm.

use std::path::PathBuf;

use serde::{Deserialize, Serialize};

#[derive(Clone)]
pub struct Place {
    /// On this PC: where Swarm keeps everything, and which home folder it looks in.
    pub dir: PathBuf,
    pub home: Option<PathBuf>,
    /// The name that `ssh` knows a server by, if Swarm is there.
    pub server: Option<String>,
    /// A Swarm of its own that is gone when the app ends.
    pub trial: bool,
}

impl Place {
    pub fn name(&self) -> &str {
        self.server.as_deref().unwrap_or("This PC")
    }

    /// The same inside a sentence.
    pub fn computer(&self) -> &str {
        self.server.as_deref().unwrap_or("this computer")
    }
}

/// What the file has: where the person was, and the servers that answered once.
#[derive(Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Known {
    pub server: Option<String>,
    pub servers: Vec<String>,
}

impl Known {
    fn file() -> PathBuf {
        let set = std::env::var_os("XDG_CONFIG_HOME").filter(|d| !d.is_empty()).map(PathBuf::from);
        set.unwrap_or_else(|| std::env::home_dir().unwrap_or_default().join(".config")).join("swarm-app.json")
    }

    pub fn read() -> Known {
        std::fs::read(Known::file()).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or_default()
    }

    /// The person is there now. If it cannot be kept, the app starts on this PC the next time.
    pub fn keep(&mut self, server: Option<&str>) {
        let mut new = self.clone();
        new.server = server.map(str::to_string);
        new.servers.extend(server.filter(|s| !self.servers.iter().any(|k| k == s)).map(str::to_string));
        if new == *self {
            return;
        }
        *self = new;
        let (file, text) = (Known::file(), serde_json::to_string(self).unwrap_or_default());
        let next = file.with_extension("new");
        let _ = file.parent().map(std::fs::create_dir_all);
        let _ = std::fs::write(&next, text).and_then(|_| std::fs::rename(&next, &file));
    }
}
