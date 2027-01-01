//! Measures src/own.rs: sentences of README.md as Swarm's words, heard with mistakes, alone and with the
//! person's words in between.
//!
//!     cargo run --release --example own

#[allow(dead_code)] // not everything is measured
#[path = "../src/own.rs"]
mod own;

use own::persons;

const CASES: [(&str, &str, &str); 14] = [
    ("the parser wait stop which works out", "First comes the parser, which works out what each line means.", "wait stop"),
    ("the parser which works out", "First comes the parser, which works out what each line means.", ""),
    ("The par sir, which work out what each lion means", "First comes the parser, which works out what each line means.", ""),
    ("no the other one", "First comes the parser, which works out what each line means.", "no the other one"),
    ("stop", "First comes the parser, which works out what each line means.", "stop"),
    ("what each line means why don't you", "First comes the parser, which works out what each line means.", "why don't you"),
    ("hold on what each line", "First comes the parser, which works out what each line means.", "hold on"),
    ("it has three files and wait two tests", "It has 3 files and 2 tests.", "wait"),
    ("its Swarm's own", "It's Swarm’s own.", ""),
    ("the parser is wrong because it never ends", "First comes the parser, which works out what each line means.", "is wrong because it never ends"),
    ("zuerst kommt der Pasa warte mal der jede Zeile liest", "Zuerst kommt der Parser, der jede Zeile liest.", "warte mal"),
    ("首先是解析器等一下它读取每一行", "首先是解析器，它读取每一行。", "等一下"),
    ("", "Nothing was heard.", ""),
    ("hello there", "", "hello there"),
];
const PERSON: [&str; 10] =
    ["wait stop", "no", "hold on a second", "that is not what I meant", "stop", "actually can you use the other file", "okay thanks", "why did you do that", "listen why don't you try it again", "what about the tests"];

struct Chance(u64);

impl Chance {
    fn below(&mut self, n: usize) -> usize {
        self.0 ^= self.0 << 13;
        self.0 ^= self.0 >> 7;
        self.0 ^= self.0 << 17;
        (self.0 >> 20) as usize % n
    }

    /// So many words in a hundred are heard wrong: another letter, one less, two words, or nothing.
    fn mishear(&mut self, word: &str, wrong: usize) -> String {
        let mut c: Vec<char> = word.chars().collect();
        if self.below(100) < wrong {
            let at = self.below(c.len());
            match self.below(4) {
                0 => c[at] = 'e',
                1 => drop(c.remove(at)),
                2 => c.insert(at, ' '),
                _ => c.clear(),
            }
        }
        c.into_iter().collect()
    }
}

fn main() {
    let mut bad = 0;
    for (heard, said, want) in CASES {
        let got = persons(heard, said);
        if got != want {
            bad += 1;
            println!("WRONG: {heard:?} while Swarm says {said:?} gives {got:?}, not {want:?}");
        }
    }
    println!("{} of {} written cases are right\n", CASES.len() - bad, CASES.len());

    let text: Vec<&str> = include_str!("../README.md").split_whitespace().filter(|w| w.chars().any(char::is_alphanumeric) && !w.contains(['|', '`', '/'])).collect();
    println!("{:<14} {:>22} {:>22} {:>22}", "heard wrong", "Swarm's words left", "answers cut off", "person's words kept");
    for wrong in [0, 5, 10, 20, 30] {
        let mut chance = Chance(0x5eed);
        let (mut all, mut left, mut cut, mut own, mut kept) = (0, 0, 0, 0, 0);
        const TRIES: usize = 4000;
        for _ in 0..TRIES {
            let from = chance.below(text.len() - 60);
            let said = text[from..from + 60].join(" ");
            let (a, long) = (from + 15 + chance.below(20), 5 + chance.below(10));
            let heard: Vec<String> = text[a..a + long].iter().map(|w| chance.mishear(w, wrong)).collect();
            let alone = persons(&heard.join(" "), &said);
            all += long;
            left += alone.split_whitespace().count();
            cut += usize::from(!alone.is_empty());
            let person = PERSON[chance.below(PERSON.len())];
            let at = chance.below(long + 1);
            let got = persons(&[&heard[..at].join(" "), person, &heard[at..].join(" ")].join(" "), &said);
            let mut rest = got.split_whitespace();
            own += person.split(' ').count();
            kept += person.split(' ').filter(|w| rest.any(|g| g == *w)).count();
        }
        let share = |a: usize, b: usize| format!("{:.1} %", 100. * a as f64 / b as f64);
        println!("{:<14} {:>22} {:>22} {:>22}", format!("{wrong} % of words"), share(left, all), share(cut, TRIES), share(kept, own));
    }
    std::process::exit(i32::from(bad > 0));
}
