//! Where Swarm is: on this PC or on a server. The app keeps this itself, in a small file,
//! because it has to know it before it can ask any Swarm, and with it what is about the app
//! and not about one computer.

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::Arc;

use serde::{Deserialize, Serialize};

use crate::look::Style;
use crate::remote::Ways;
use crate::state::Look;

#[derive(Clone)]
pub struct Place {
    /// On this PC: where Swarm keeps everything, and which home folder it looks in.
    pub dir: PathBuf,
    pub home: Option<PathBuf>,
    /// The name that `ssh` knows a server by, if Swarm is there.
    pub server: Option<String>,
    /// A Swarm of its own that is gone when the app ends.
    pub trial: bool,
    /// On this PC: Swarm is started if it does not run.
    pub starts: bool,
    /// On this PC: the person has a Swarm there, so it is missed when it does not run.
    pub own: bool,
    /// Who leads to a server.
    pub ways: Option<Arc<Ways>>,
}

impl Place {
    pub fn server(name: String, ways: Option<Arc<Ways>>) -> Place {
        Place { dir: PathBuf::new(), home: None, server: Some(name), trial: false, starts: false, own: false, ways }
    }

    pub fn name(&self) -> &str {
        self.server.as_deref().unwrap_or("This PC")
    }

    /// The name of the computer alone: "you@box.example.com" is "box".
    pub fn short(&self) -> &str {
        let name = self.name();
        let host = name.rsplit('@').next().unwrap_or(name);
        let is_number = host.chars().all(|c| c.is_ascii_digit() || c == '.' || c == ':');
        if is_number { host } else { host.split('.').next().filter(|h| !h.is_empty()).unwrap_or(host) }
    }

    /// The same inside a sentence.
    pub fn computer(&self) -> &str {
        self.server.as_deref().unwrap_or("this PC")
    }
}

/// What the file has.
#[derive(Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Known {
    /// The servers that the app kept itself before Swarm had the list, and an older app still does.
    pub servers: Vec<String>,
    /// Those of them that Swarm's list was given. An older app forgets this: then they are given again, which adds none twice.
    pub given: Vec<String>,
    /// Whose companion the person last wrote to, by the same names. None if they never did.
    pub companion: Option<String>,
    /// None until something was chosen, here or in Swarm, which kept it before.
    pub look: Option<Look>,
    /// What Swarm had of it when both were last the same. None if they never were. See look.rs.
    pub look_there: Option<Style>,
    /// The sign-ins whose first message was read: the server, or nothing for this PC, and the provider.
    pub told: Vec<String>,
    /// Up to which message the person saw what the companion says, by the server, or nothing for this PC.
    pub saw: BTreeMap<String, i64>,
    /// Whether the person folded the goals, by the same names. None if they never said.
    pub goals_folded: BTreeMap<String, bool>,
    /// The character that the companion wore last, so that nobody else is there until Swarm answers. Nothing is Pip.
    pub worn: String,
    /// The first start: true from the moment a new person is seen until they got through it or skipped it, and false for good after
    /// that. None if it is not known yet. It has the name of what was its last step.
    pub companion_step: Option<bool>,
    /// The page on which they are there.
    pub step: String,
    /// They skipped it before they saw the choice between Auto and Bypass, so the page of the companion has it.
    pub safety: bool,
    /// They turned off there that the end of it is counted. It stays, also if they go through it again.
    pub uncounted: bool,
    /// What they called it there, until Swarm has it.
    pub named: String,
    /// The keys that work from any program, if the person chose others: "request" and "open". Nothing is no key.
    pub keys: BTreeMap<String, String>,
    /// The questions that went away without the person's answer, by their IDs, once they were told.
    pub gone: Vec<String>,
    /// Only while trying things out: nothing is kept.
    #[serde(skip)]
    pub trial: bool,
}

impl Known {
    fn file() -> PathBuf {
        let set = std::env::var_os("XDG_CONFIG_HOME").filter(|d| !d.is_empty()).map(PathBuf::from);
        set.unwrap_or_else(|| std::env::home_dir().unwrap_or_default().join(".config")).join("swarm-app.json")
    }

    pub fn read() -> Known {
        let known: Known = std::fs::read(Known::file()).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or_default();
        Known { look: known.look.map(Look::fits), ..known }
    }

    /// Changes it, here and in the file. Another window may have changed the file since.
    pub fn change(&mut self, change: impl Fn(&mut Known)) {
        change(self);
        if self.trial {
            return;
        }
        let old = Known::read();
        let mut new = old.clone();
        change(&mut new);
        if new == old {
            return;
        }
        let (file, text) = (Known::file(), serde_json::to_string(&new).unwrap_or_default());
        let next = file.with_extension("new");
        let _ = file.parent().map(std::fs::create_dir_all);
        let _ = std::fs::write(&next, text).and_then(|_| std::fs::rename(&next, &file));
    }
}
