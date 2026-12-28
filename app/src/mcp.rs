//! The MCP servers that the person connected on one computer: the list, how each is, and what the person does with
//! one. See "MCP servers" in docs/api.md. A value of a variable or header only passes through. The part of the settings is home/mcp.rs.

use gpui::{Context, Task};
use serde::Deserialize;
use serde_json::{Value, json};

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
