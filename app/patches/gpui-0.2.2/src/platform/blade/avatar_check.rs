//! Not in GPUI: reads the shape of an avatar before any graphics see it. It can come from a stranger, so it
//! may only compute: it reaches no memory but its own, ends after a number of steps that is known before, and is
//! small enough for every part that compiles it. What it says is for whoever wrote the shape.

use naga::{Block, Expression, Function, Handle, Module, Statement, TypeInner, valid};
use std::collections::HashMap;

/// So many letters.
const LONG: usize = 12_000;
/// So often a loop may go round.
const ROUNDS: u32 = 32;
/// So many brackets in each other, and names and signs in one statement: compilers go into both step by step.
const DEEP: usize = 24;
const WIDE: usize = 400;
/// An array has at most so many parts.
const PARTS: u32 = 64;
/// So many steps may one look at the shape take. The shapes of Swarm take 100 to 700.
const STEPS: u64 = 4_000;

type Checked<T> = Result<T, String>;

/// A name, a number or a sign, and its line.
struct Word<'a> {
    text: &'a str,
    line: usize,
}

impl Word<'_> {
    fn is_name(&self) -> bool {
        self.text.starts_with(|c: char| c.is_ascii_alphabetic() || c == '_')
    }
}

/// The shape without its comments, if it may be drawn as part of `engine`, which has it at `mark`.
pub(super) fn check(code: &str, engine: &str, mark: &str) -> Checked<String> {
    if code.len() > LONG {
        return Err(format!("The shape is too long: {} letters, and {LONG} is the most.", code.len()));
    }
    let code = without_comments(code)?;
    let words = words(&code)?;
    if words.is_empty() {
        return Err("There is no shape in it.".into());
    }
    // One of its own would take the place of a function of WGSL everywhere, not only in the shape.
    let engine_code = without_comments(engine)?;
    let taken = self::words(&engine_code)?;
    for (kind, w) in words.iter().zip(&words[1..]) {
        if matches!(kind.text, "fn" | "const") && w.text != "shape" && taken.iter().any(|t| t.text == w.text) {
            return Err(format!("Line {} of the shape: the name `{}` is taken. Call it something else.", w.line, w.text));
        }
    }
    let loops = form(&words)?;
    if !loops.contains_key("shape") {
        return Err("It has no `fn shape(q: vec3<f32>) -> f32`.".into());
    }

    let before = engine.split(mark).next().unwrap_or_default().matches('\n').count();
    let whole = engine.replace(mark, &code);
    let at = |line: Option<u32>| match line.map(|l| l as usize) {
        Some(l) if l > before && l <= before + code.lines().count().max(1) => format!("Line {} of the shape: ", l - before),
        _ => "The shape does not fit: ".to_string(),
    };
    let module = naga::front::wgsl::parse_str(&whole).map_err(|e| format!("{}{}.", at(e.location(&whole).map(|l| l.line_number)), e.message()))?;
    let info = valid::Validator::new(valid::ValidationFlags::all() ^ valid::ValidationFlags::BINDINGS, valid::Capabilities::empty()).validate(&module).map_err(|e| {
        let mut why = e.to_string();
        let mut inner = std::error::Error::source(e.as_inner());
        while let Some(e) = inner {
            why = e.to_string();
            inner = e.source();
        }
        format!("{}{why}.", at(e.location(&whole).map(|l| l.line_number)))
    })?;

    let mut steps = HashMap::new();
    for (handle, function) in module.functions.iter() {
        let own = function.name.as_deref().and_then(|n| loops.get(n));
        if let Some(own) = own {
            reach(&module, function, &info[handle], own)?;
        }
        let mut rounds = own.map_or(&[][..], |l| l).iter().map(|l| l.rounds as u64);
        let all = block_steps(&function.body, function, &mut rounds, &steps)?;
        steps.insert(handle, all);
        if own.is_some() && all > STEPS {
            return Err(format!("It is far too slow: `{}` takes {all} steps, and {STEPS} is the most.", function.name.as_deref().unwrap_or_default()));
        }
    }
    Ok(code)
}

fn without_comments(code: &str) -> Checked<String> {
    let mut out = String::with_capacity(code.len());
    let mut rest = code.chars().peekable();
    let mut deep = 0;
    while let Some(c) = rest.next() {
        let next = rest.peek().copied();
        match c {
            '/' if next == Some('*') => {
                rest.next();
                deep += 1;
            }
            '*' if deep > 0 && next == Some('/') => {
                rest.next();
                deep -= 1;
                out.push(' ');
            }
            '\n' => out.push('\n'),
            _ if deep > 0 => {}
            '/' if next == Some('/') => while rest.next_if(|c| *c != '\n').is_some() {},
            '\r' | '\t' => out.push(' '),
            ' '..='~' => out.push(c),
            _ => return Err(format!("Line {}: {c:?} is only allowed in a comment.", out.matches('\n').count() + 1)),
        }
    }
    if deep > 0 { Err("A comment in it has no end.".into()) } else { Ok(out) }
}

fn words(code: &str) -> Checked<Vec<Word<'_>>> {
    let mut list = Vec::new();
    for (n, line) in code.lines().enumerate() {
        let mut rest = line.trim_start();
        while let Some(c) = rest.chars().next() {
            let part = |c: char| c.is_ascii_alphanumeric() || c == '_' || c == '.';
            let long = match c {
                '0'..='9' => rest.find(|c| !part(c)).unwrap_or(rest.len()),
                '.' if rest[1..].starts_with(|c: char| c.is_ascii_digit()) => rest.find(|c| !part(c)).unwrap_or(rest.len()),
                'a'..='z' | 'A'..='Z' | '_' => rest.find(|c| !part(c) || c == '.').unwrap_or(rest.len()),
                _ if ["++", "--", "+=", "-=", "*=", "/=", "%=", "|=", "&=", "^=", "==", "<=", ">=", "!=", "&&", "||", "->"].iter().any(|s| rest.starts_with(s)) => 2,
                _ => 1,
            };
            list.push(Word { text: &rest[..long], line: n + 1 });
            rest = rest[long..].trim_start();
        }
    }
    Ok(list)
}

struct Loop {
    counter: String,
    rounds: u32,
    /// The counter is always below this.
    end: u32,
}

/// Whether it is written as it must be. Gives the loops of each function in their order.
fn form(words: &[Word]) -> Checked<HashMap<String, Vec<Loop>>> {
    let mut functions: HashMap<String, Vec<Loop>> = HashMap::new();
    let (mut name, mut deep, mut braces, mut wide, mut signs, mut less, mut elses) = (String::new(), 0_usize, 0_usize, 0, 0, 0_usize, 0);
    let text = |i: usize| words.get(i).map_or("", |w| w.text);
    for (i, w) in words.iter().enumerate() {
        let no = |why: &str| Err(format!("Line {} of the shape: {why}", w.line));
        let begins = i == 0 || matches!(text(i - 1), ";" | "}");
        if braces == 0 && deep == 0 && begins && !matches!(w.text, "fn" | "const" | ";") {
            return no(&format!("`{}` cannot stand there. A shape has only `fn` and `const`: no bindings, no textures, nothing that stays.", w.text));
        }
        match w.text {
            "@" => return no("nothing with `@` is allowed: no bindings and no entry points."),
            "&" => return no("`&` is not allowed: there are no pointers."),
            "while" | "loop" => return no(&format!("`{}` could go on for ever. Only `for (var i = 0; i < 8; i++)` is allowed, up to {ROUNDS} rounds.", w.text)),
            "discard" | "avatar" | "override" | "ptr" | "atomic" | "begin" | "bitcast" => return no(&format!("`{}` is not for a shape.", w.text)),
            t if w.is_name() && (t.starts_with("texture") || t.starts_with("sampler") || t.starts_with("dpd") || t.starts_with("fwidth")) => return no(&format!("`{t}` is not allowed: a shape has no textures, only numbers.")),
            "fn" => {
                name = text(i + 1).to_string();
                if functions.len() >= 32 || functions.insert(name.clone(), Vec::new()).is_some() {
                    return no("there are too many functions, or two with one name.");
                }
            }
            "for" => {
                let found = one_loop(&words[i..]).ok_or_else(|| format!("Line {} of the shape: a loop has to be `for (var i = 0; i < 8; i++)`, with fixed numbers, at most {ROUNDS} rounds, and nothing else that changes `i`.", w.line))?;
                functions.entry(name.clone()).or_default().push(found);
            }
            "array" => {
                let fixed = text(i + 1) != "<" || {
                    let end = (i + 2..words.len().min(i + 12)).find(|n| text(*n) == ",");
                    end.is_some_and(|n| number(text(n + 1)).is_some_and(|n| n <= PARTS)) && text(i + 2) != "array"
                };
                if !fixed {
                    return no(&format!("an array has a fixed number of parts, at most {PARTS}, and no array in it."));
                }
            }
            "else" => elses += 1,
            _ => {}
        }
        match w.text {
            "(" | "[" | "{" => deep += 1,
            ")" | "]" | "}" => deep = deep.saturating_sub(1),
            "<" => less += 1,
            ">" => less = less.saturating_sub(1),
            _ => {}
        }
        match w.text {
            "{" => braces += 1,
            "}" => braces = braces.saturating_sub(1),
            _ => {}
        }
        signs = if matches!(w.text, "-" | "!" | "~" | "*" | "--") { signs + 1 } else { 0 };
        wide += 1;
        if matches!(w.text, ";" | "{" | "}") {
            (wide, less) = (0, 0);
        }
        if deep > DEEP || wide > WIDE || signs > 4 || less > 8 || elses > 40 {
            return no("this is too long or too deep. Make it several steps with `let`.");
        }
    }
    Ok(functions)
}

fn number(text: &str) -> Option<u32> {
    text.trim_end_matches(['i', 'u']).parse().ok()
}

/// Only if it surely ends.
fn one_loop(words: &[Word]) -> Option<Loop> {
    let text = |i: usize| words.get(i).map_or("", |w| w.text);
    let mut at = 0;
    let mut next = |want: &str| {
        at += 1;
        (want.is_empty() || text(at) == want).then(|| text(at))
    };
    next("(")?;
    next("var")?;
    let counter = next("")?;
    if next("").is_some_and(|t| t == ":") {
        next("").filter(|t| matches!(*t, "i32" | "u32"))?;
        next("=")?;
    }
    let from = number(next("")?)?;
    next(";")?;
    next(counter)?;
    let compare = next("").filter(|t| matches!(*t, "<" | "<="))?;
    let end = number(next("")?)?.checked_add(u32::from(compare == "<="))?;
    next(";")?;
    next(counter)?;
    let by = match next("")? {
        "++" => 1,
        "+=" => number(next("")?).filter(|n| *n > 0)?,
        _ => return None,
    };
    next(")")?;
    next("{")?;
    let rounds = end.saturating_sub(from).div_ceil(by);
    let mut deep = 1;
    while deep > 0 {
        at += 1;
        match text(at) {
            "" => return None,
            "{" => deep += 1,
            "}" => deep -= 1,
            t if t == counter => {
                let changes = matches!(text(at + 1), "=" | "++" | "--" | "+=" | "-=" | "*=" | "/=" | "%=" | "|=" | "&=" | "^=") || matches!((text(at + 1), text(at + 2)), ("<" | ">", "<" | ">" | "<=" | ">="));
                if changes || matches!(text(at - 1), "var" | "let" | "const") {
                    return None;
                }
            }
            _ => {}
        }
    }
    (rounds <= ROUNDS && end <= 1000).then(|| Loop { counter: counter.to_string(), rounds, end })
}

/// Whether it stays inside its arrays: the graphics do not look at that.
fn reach(module: &Module, function: &Function, info: &valid::FunctionInfo, loops: &[Loop]) -> Checked<()> {
    if function.local_variables.len() > 100 {
        return Err("The shape has too many variables.".into());
    }
    for (_, e) in function.expressions.iter() {
        let Expression::Access { base, index } = e else { continue };
        let mut of = info[*base].ty.inner_with(&module.types);
        if let TypeInner::Pointer { base, .. } = of {
            of = &module.types[*base].inner;
        }
        let parts = match of {
            TypeInner::Vector { size, .. } | TypeInner::ValuePointer { size: Some(size), .. } => *size as u32,
            TypeInner::Matrix { columns, .. } => *columns as u32,
            TypeInner::Array { size: naga::ArraySize::Constant(n), .. } => n.get(),
            _ => 0,
        };
        let counter = match function.expressions[*index] {
            Expression::Load { pointer } => match function.expressions[pointer] {
                Expression::LocalVariable(v) => function.local_variables[v].name.as_deref(),
                _ => None,
            },
            _ => None,
        };
        // Two loops can have the same name for it, and another variable must not have it.
        let same = |l: &&Loop| Some(l.counter.as_str()) == counter;
        let named = function.local_variables.iter().filter(|(_, v)| v.name.as_deref() == counter).count();
        let most = loops.iter().filter(same).map(|l| l.end).max();
        if !most.is_some_and(|n| n <= parts) || named != loops.iter().filter(same).count() {
            return Err("In `a[i]`, i has to be a fixed number or the counter of a loop that ends before the array does.".into());
        }
    }
    Ok(())
}

/// How many steps it takes at most.
fn block_steps(block: &Block, function: &Function, rounds: &mut dyn Iterator<Item = u64>, known: &HashMap<Handle<Function>, u64>) -> Checked<u64> {
    let mut all = 0_u64;
    for s in block.iter() {
        let more = match s {
            Statement::Emit(range) => range.clone().map(|e| if matches!(function.expressions[e], Expression::Math { .. }) { 3 } else { 1 }).sum(),
            Statement::Block(b) => block_steps(b, function, rounds, known)?,
            Statement::If { accept, reject, .. } => block_steps(accept, function, rounds, known)?.saturating_add(block_steps(reject, function, rounds, known)?),
            Statement::Switch { cases, .. } => {
                let mut sum = 0_u64;
                for c in cases {
                    sum = sum.saturating_add(block_steps(&c.body, function, rounds, known)?);
                }
                sum
            }
            Statement::Loop { body, continuing, .. } => {
                let n = rounds.next().unwrap_or(1); // those without a number are Swarm's
                let once = block_steps(body, function, rounds, known)?.saturating_add(block_steps(continuing, function, rounds, known)?);
                once.saturating_mul(n + 1)
            }
            Statement::Call { function, .. } => known.get(function).copied().unwrap_or(u64::MAX).saturating_add(1),
            Statement::Break | Statement::Continue | Statement::Return { .. } | Statement::Store { .. } => 1,
            _ => return Err("The shape does something that is not only computing.".into()),
        };
        all = all.saturating_add(more);
    }
    Ok(all)
}
