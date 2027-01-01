//! The MCP servers that the person connected on one computer: the list, how each is, and what the person does with
//! one. See "MCP servers" in docs/api.md. A value of a variable or header only passes through. The part of the settings is home/mcp.rs.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use futures::channel::oneshot;
use gpui::{Context, Task};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::providers::open_page;
use crate::signin;
use crate::state::Swarm;
use crate::swarm::{Api, SILENT};

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Server {
    pub id: String,
    pub name: String,
    /// A line of shell, or empty for one with an address.
    pub command: String,
    pub address: String,
    /// Only the names: no answer has a value.
    pub variables: Vec<String>,
    pub headers: Vec<String>,
    pub on: bool,
    pub state: String,
    pub why: String,
    pub wants_key: bool,
    /// The person can sign in there in the browser, and has to.
    pub sign_in: bool,
    pub signed_in: bool,
    pub tools: Vec<Tool>,
    pub left_out: usize,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Tool {
    pub name: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Servers {
    servers: Vec<Server>,
}

/// What the app knows of them on one computer.
#[derive(Default)]
pub struct Connected {
    /// None until Swarm was asked. Nothing is in it if that is too old for this.
    pub known: Option<Result<Option<Vec<Server>>, String>>,
    /// How often it was asked, and which time this answer is from.
    asked: (u64, u64),
    /// Which one could not be changed, and why.
    pub problem: Option<(String, String)>,
    /// Why what is in the form was not taken. Empty if it was.
    pub refused: String,
    pub signing: Option<Signing>,
}

/// The person is in the browser to sign in at one. It ends when this is dropped.
pub struct Signing {
    pub id: String,
    /// The page, once it is known.
    pub link: String,
    stop: Arc<AtomicBool>,
}

impl Signing {
    /// Whose page it is. The server names that, so the person should see it.
    pub fn host(&self) -> &str {
        let rest = self.link.split_once("://").map_or("", |(_, rest)| rest);
        rest.split(['/', '?', '#']).next().unwrap_or_default()
    }
}

impl Drop for Signing {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

impl Connected {
    pub fn list(&self) -> Option<&Vec<Server>> {
        self.known.as_ref()?.as_ref().ok()?.as_ref()
    }
}

impl Api {
    /// None from a Swarm that is too old for this.
    fn mcp(&self) -> Result<Option<Vec<Server>>, String> {
        match self.ask("GET", "/mcp", None)? {
            (404, _) => Ok(None),
            got => Api::read::<Servers>(got, "/mcp").map(|s| Some(s.servers)),
        }
    }
}

impl Swarm {
    pub fn look_at_mcp(&mut self, cx: &mut Context<Self>) {
        self.mcp.asked.0 += 1;
        let n = self.mcp.asked.0;
        self.asked(cx, |api| api.mcp(), move |s, got, _| {
            // Answers can overtake each other. What is known stays if one fails.
            if n > s.mcp.asked.1 && (got.is_ok() || s.mcp.list().is_none()) {
                (s.mcp.asked.1, s.mcp.known) = (n, Some(got));
            }
        })
        .detach();
    }

    /// A new one, or a change of the one with this ID. It is done when Swarm has answered, and `mcp.refused` says
    /// if it did not take it.
    pub fn save_mcp(&mut self, id: Option<&str>, what: Value, cx: &mut Context<Self>) -> Task<()> {
        (self.mcp.refused, self.mcp.problem) = (SILENT.into(), None); // until there is an answer
        let (method, path) = id.map_or(("POST", "/mcp".to_string()), |id| ("PATCH", format!("/mcp/{id}")));
        self.asked(cx, move |api| api.call::<Server>(method, &path, Some(what)), |s, got, cx| {
            s.mcp.refused = got.as_ref().err().cloned().unwrap_or_default();
            s.mcp_answered(got.ok(), cx);
        })
    }

    pub fn turn_mcp(&mut self, id: &str, on: bool, cx: &mut Context<Self>) {
        self.do_mcp("PATCH", id, "", json!({ "on": on }), cx);
    }

    pub fn try_mcp(&mut self, id: &str, cx: &mut Context<Self>) {
        self.do_mcp("POST", id, "/try", json!({}), cx);
    }

    /// Opens the page of a server in the browser, and brings Swarm what comes back.
    pub fn sign_in_mcp(&mut self, id: &str, cx: &mut Context<Self>) {
        if !self.is_up() {
            return;
        }
        let (stop, id) = (Arc::new(AtomicBool::new(false)), id.to_string());
        self.mcp.problem = None;
        self.mcp.signing = Some(Signing { id: id.clone(), link: String::new(), stop: stop.clone() });
        cx.notify();
        // Another one can have begun meanwhile.
        fn current<'a>(s: &'a mut Swarm, stop: &Arc<AtomicBool>) -> Option<&'a mut Signing> {
            s.mcp.signing.as_mut().filter(|x| Arc::ptr_eq(&x.stop, stop))
        }
        let (opens, opened) = oneshot::channel::<String>();
        let (of, until, this_one) = (format!("/mcp/{id}"), stop.clone(), stop.clone());
        cx.spawn(async move |this, cx| {
            let Ok(link) = opened.await else { return };
            let _ = this.update(cx, |s, cx| {
                if let Some(x) = current(s, &this_one) {
                    open_page(&link, cx);
                    x.link = link;
                    cx.notify();
                }
            });
        })
        .detach();
        self.asked(
            cx,
            move |api| {
                signin::run::<Server>(&api, &of, &until, |link| {
                    let _ = opens.send(link);
                })
            },
            move |s, got, cx| {
                let was = current(s, &stop).is_some();
                if was {
                    s.mcp.signing = None;
                }
                match got {
                    Ok(Some(now)) => s.mcp_answered(Some(now), cx),
                    Err(why) if was => s.mcp.problem = Some((id, why)),
                    _ => {}
                }
            },
        )
        .detach();
    }

    pub fn cancel_mcp_sign_in(&mut self, cx: &mut Context<Self>) {
        self.mcp.signing = None;
        cx.notify();
    }

    fn do_mcp(&mut self, method: &'static str, id: &str, then: &str, what: Value, cx: &mut Context<Self>) {
        self.mcp.problem = None;
        let (id, path) = (id.to_string(), format!("/mcp/{id}{then}"));
        self.asked(cx, move |api| api.call::<Server>(method, &path, Some(what)), move |s, got, cx| {
            s.mcp.problem = got.as_ref().err().map(|why| (id, why.clone()));
            s.mcp_answered(got.ok(), cx);
        })
        .detach();
    }

    pub fn remove_mcp(&mut self, id: &str, cx: &mut Context<Self>) {
        self.mcp.problem = None;
        self.mcp.signing.take_if(|x| x.id == id);
        let (id, path) = (id.to_string(), format!("/mcp/{id}"));
        self.asked(cx, move |api| api.call::<Value>("DELETE", &path, None), move |s, got, cx| {
            match got {
                Ok(_) => s.mcp_list().into_iter().for_each(|l| l.retain(|x| x.id != id)),
                Err(why) => s.mcp.problem = Some((id, why)),
            }
            s.mcp_answered(None, cx);
        })
        .detach();
    }

    fn mcp_list(&mut self) -> Option<&mut Vec<Server>> {
        self.mcp.known.as_mut()?.as_mut().ok()?.as_mut()
    }

    /// Shows how it is now. A list that was asked for before does not count any more.
    fn mcp_answered(&mut self, now: Option<Server>, cx: &mut Context<Self>) {
        if let (Some(now), Some(list)) = (now, self.mcp_list()) {
            match list.iter_mut().find(|x| x.id == now.id) {
                Some(old) => *old = now,
                None => list.push(now),
            }
        }
        self.mcp.asked.1 = self.mcp.asked.0;
        self.look_at_mcp(cx);
    }
}
