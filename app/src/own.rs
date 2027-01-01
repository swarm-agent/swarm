//! Which of the words that were heard while Swarm speaks are the person's. What Swarm has just said or
//! is about to say is its own voice, also when it was heard slightly wrong. This is the second net, for
//! what src/echo.rs lets through. It knows only words, no sound and no window.

/// A word as it is compared, and where it is in the text.
struct Word {
    letters: Vec<char>,
    from: usize,
    to: usize,
}

/// Case, signs and apostrophes do not count. Where words have no spaces each sign is one.
fn words(text: &str) -> Vec<Word> {
    let mut all: Vec<Word> = vec![];
    let mut open = false;
    for (i, c) in text.char_indices() {
        let to = i + c.len_utf8();
        if c.is_alphanumeric() {
            let alone = matches!(c as u32, 0x0E00..=0x0EFF | 0x3040..=0x30FF | 0x3400..=0x9FFF | 0x20000..=0x3FFFF);
            match all.last_mut().filter(|_| open && !alone) {
                Some(w) => (w.to, _) = (to, w.letters.extend(c.to_lowercase())),
                None => all.push(Word { letters: c.to_lowercase().collect(), from: i, to }),
            }
            open = !alone;
        } else if !matches!(c, '\'' | '’') {
            open = false;
        }
    }
    all
}

/// How many letters have to change to make one of the other.
fn apart(a: &[char], b: &[char]) -> usize {
    let mut row: Vec<usize> = (0..=b.len()).collect();
    for (i, x) in a.iter().enumerate() {
        let mut before = std::mem::replace(&mut row[0], i + 1);
        for (j, y) in b.iter().enumerate() {
            let here = (before + usize::from(x != y)).min(row[j] + 1).min(row[j + 1] + 1);
            before = std::mem::replace(&mut row[j + 1], here);
        }
    }
    row[b.len()]
}

/// The same word, or nearly: one letter in three may be wrong, and none in a word of three.
fn same(a: &Word, b: &Word) -> bool {
    a.letters == b.letters || {
        let most = a.letters.len().max(b.letters.len());
        most > 3 && a.letters.len().abs_diff(b.letters.len()) * 3 <= most && apart(&a.letters, &b.letters) * 3 <= most
    }
}

/// Whether one word can be the other, heard badly.
pub fn sounds_like(a: &str, b: &str) -> bool {
    let (a, b): (Vec<char>, Vec<char>) = (a.chars().filter(|c| c.is_alphanumeric()).collect(), b.chars().filter(|c| c.is_alphanumeric()).collect());
    apart(&a, &b) * 2 <= a.len().max(b.len())
}

/// What of `heard` the person said, while Swarm said `said`: the part of its text from some seconds
/// before what the loudspeaker plays now to some seconds after it. Empty if all of it was Swarm.
pub fn persons(heard: &str, said: &str) -> String {
    let (h, s) = (words(heard), words(said));
    // The best way to lay one beside the other. A word that follows the one before in both counts more.
    let wide = s.len() + 1;
    let mut best = vec![0u32; (h.len() + 1) * wide];
    let mut runs = best.clone(); // the same, if these two words are the same
    for i in 1..=h.len() {
        for j in 1..=s.len() {
            let at = i * wide + j;
            if same(&h[i - 1], &s[j - 1]) {
                let before = at - wide - 1;
                runs[at] = (best[before] + 2).max(if runs[before] > 0 { runs[before] + 3 } else { 0 });
            }
            best[at] = runs[at].max(best[at - 1]).max(best[at - wide]);
        }
    }
    let mut beside = vec![None; h.len()];
    let (mut i, mut j, mut run) = (h.len(), s.len(), false);
    while i > 0 && j > 0 {
        let at = i * wide + j;
        if runs[at] > 0 && (run || runs[at] == best[at]) {
            beside[i - 1] = Some(j - 1);
            run = runs[at - wide - 1] > 0 && runs[at] == runs[at - wide - 1] + 3;
            (i, j) = (i - 1, j - 1);
        } else if best[at] == best[at - wide] {
            i -= 1;
        } else {
            j -= 1;
        }
    }
    // One word alone among others that Swarm did not say is the person's: "no, the other one".
    let alone: Vec<usize> = (0..h.len())
        .filter(|&i| beside[i].is_some() && h.len() > 2 && (i == 0 || beside[i - 1].is_none()) && beside.get(i + 1).is_none_or(Option::is_none))
        .filter(|&i| {
            let near = |to: Option<&Option<usize>>| to.is_some_and(Option::is_some);
            // Between two words that Swarm said, with only one wrong word on the way, it is Swarm's.
            !(i > 1 && near(beside.get(i - 2)) || near(beside.get(i + 2)))
        })
        .collect();
    alone.into_iter().for_each(|i| beside[i] = None);

    let mut out: Vec<&str> = vec![];
    let mut i = 0;
    while i < h.len() {
        if beside[i].is_some() {
            i += 1;
            continue;
        }
        let end = (i..h.len()).find(|k| beside[*k].is_some()).unwrap_or(h.len());
        // Swarm's words that were not heard there. If they sound like these, they are these.
        let before = i.checked_sub(1).and_then(|k| beside[k]);
        let after = beside.get(end).copied().flatten();
        let missing = match (before, after) {
            (Some(a), Some(b)) => &s[a + 1..b],
            (Some(a), None) => &s[a + 1..(a + 1 + end - i).min(s.len())],
            (None, Some(b)) => &s[b.saturating_sub(end - i)..b],
            (None, None) => &[],
        };
        let own = |heard: &[Word]| {
            let (a, b): (Vec<char>, Vec<char>) = (heard.iter().flat_map(|w| w.letters.clone()).collect(), missing.iter().flat_map(|w| w.letters.clone()).collect());
            // "3" is heard as "three".
            let number = heard.len() <= 2 && missing.len() == 1 && b.iter().any(|c| c.is_ascii_digit());
            number || !b.is_empty() && apart(&a, &b) * 2 <= a.len().max(b.len())
        };
        // The person's words can follow a wrong one at once, or come before it.
        let gap = &h[i..end];
        let cut = (0..gap.len()).flat_map(|n| [(0, gap.len() - n), (n, gap.len())]).find(|(a, b)| own(&gap[*a..*b]));
        let left = match cut {
            Some((0, b)) => &gap[b..],
            Some((a, _)) => &gap[..a],
            None => gap,
        };
        if let (Some(a), Some(b)) = (left.first(), left.last()) {
            out.push(&heard[a.from..b.to]);
        }
        i = end;
    }
    out.join(" ")
}
