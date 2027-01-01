//! What the words alone say about the end of a turn. A sentence that stops after "because" is not over,
//! however it sounded. It knows English and German. About a turn in another language it says nothing, so
//! that the sound decides there. A full stop counts for nothing, because services that hear put one at every pause.

/// After these a sentence goes on, or nearly always: so much less sure it is then.
const OPEN: f32 = -6.;
/// After these it often goes on, but it can also be over: "What is that for?" The sound knows it better.
const HALF: f32 = -0.7;
/// "When the tests are green", and nothing after it.
pub const FIRST: f32 = -3.;
/// This is all of a turn.
const WHOLE: f32 = 4.;

struct Language {
    /// Words that are in most sentences, to know the language by. The ones below count too.
    common: &'static str,
    open: &'static str,
    half: &'static str,
    /// More than one word. The turn ends with it.
    phrases: &'static [&'static str],
    /// A sentence that begins with one of them has two parts, with a comma between them.
    first: &'static str,
    /// But not if one of these comes next: "When does it end?"
    asks: &'static str,
}

const ENGLISH: Language = Language {
    common: "i you he she it we they me him us them this that these those what which who how when where why not no yes do does did don't doesn't didn't have has had \
        be been am i'm it's that's let's there here all any some one now then again just like want need make take go get put look show tell run start open close please \
        because so too very more out up down still only than new use work works test tests file files good right",
    open: "the a an and or but because if whether my your our their its every um uh uhm umm er erm than unless although whereas and/or \
        i'm we're they're you're i'd i'll we'll you'll gonna wanna",
    half: "to of for with from in on at by about into like as is are was were be will would could should can may might must that which who when where while so then \
        maybe also this these those some any has have i we they he she let's very really just not",
    phrases: &[
        "what is", "what are", "what was", "where is", "where are", "who is", "how is", "how are", "why is", "why are", "when is",
        "why don't you", "why don't we", "why not", "how about", "how about we", "how about you", "what about", "could you", "can you", "would you", "will you", "can we", "could we", "should we",
        "i want you to", "i want to", "i would like to", "i'd like to", "we need to", "you need to", "i need to", "i was going to", "be better to", "trying to", "i think", "i think we should", "i think you should", "we should", "you should",
        "could you maybe", "can you maybe", "we could", "so that", "such as", "for example", "as well as", "instead of", "because of", "a lot of", "kind of", "sort of", "out of the", "the thing is", "the problem is", "this idea is",
        "tell me that", "agent that", "the one that", "make sure that", "make sure", "in order to", "as soon as", "i mean", "you know", "i guess",
    ],
    first: "if when whenever while once unless although after before until",
    asks: "do does did is are was were will would can could should has have had not",
};

const GERMAN: Language = Language {
    common: "ich du er sie es wir ihr mich mir dich dir uns das ist sind war hat habe haben bitte mal kannst können kann soll sollte will möchte mach mache nicht nein ja auch noch \
        schon jetzt hier da was wie wo wer warum wann welche dann nur so gut gestern heute",
    open: "der die den dem des ein eine einen einem einer eines und oder aber weil dass ob wenn obwohl sondern damit denn mein meine meinen dein deine deinen unser unsere jede jeden jeder \
        äh ähm öh hm zum zur vom beim im ins",
    // Not "ist" or "an": the verb and what belongs to it stand at the end in German.
    half: "das für von in bei über unter durch ohne gegen als wie wir ich du vielleicht noch also sehr",
    phrases: &["warum machst du nicht", "wie wäre es", "wie wär's", "kannst du", "könntest du", "kannst du bitte", "ich glaube", "ich denke", "ich möchte", "wir sollten", "wir könnten", "vielleicht noch das", "zum beispiel", "so dass", "das heißt", "ich meine"],
    first: "wenn falls sobald während bevor nachdem solange obwohl",
    asks: "",
};

/// Each of them is a whole turn, in many languages the same.
const TURNS: &[&str] = &[
    "yes", "yeah", "yep", "no", "nope", "ok", "okay", "stop", "wait", "continue", "go on", "go ahead", "thanks", "thank you", "exactly", "right", "correct", "sure", "of course", "why", "why not", "how", "what", "when", "where", "who", "never mind", "do it",
    "please do", "perfect", "great", "good", "cancel", "ja", "nein", "genau", "danke", "weiter", "mach weiter", "warum", "warum nicht", "richtig", "gut", "halt", "abbrechen", "passt",
];

/// How much more sure the words make it that the turn is over, or less if it is below 0. It is on the scale
/// where 0 is one to one and each 0.7 doubles that. None if they say nothing.
pub fn ends(turn: &str) -> Option<f32> {
    let turn = turn.to_lowercase().replace('’', "'");
    let comma = turn.trim_end().ends_with([',', ';', ':']);
    let words: Vec<&str> = turn.split(|c: char| !c.is_alphanumeric() && c != '\'' && c != '/').filter(|w| !w.is_empty()).collect();
    let last = words.last()?;
    if TURNS.contains(&words.join(" ").as_str()) {
        return Some(WHOLE);
    }
    // A comma says little: who hears puts it where a voice stays up.
    let comma = comma.then_some(HALF);
    let Some(l) = language(&words) else { return comma };
    let ends_with = |p: &&str| {
        let p: Vec<&str> = p.split(' ').collect();
        words.ends_with(&p)
    };
    if has(l.open, last) || l.phrases.iter().any(|p| ends_with(p)) {
        return Some(OPEN);
    }
    if begun(&turn, l) {
        return Some(FIRST);
    }
    has(l.half, last).then_some(HALF).or(comma)
}

/// Whether the last sentence has only the first of its two parts.
fn begun(turn: &str, l: &Language) -> bool {
    let sentence = turn.trim_end_matches(|c: char| !c.is_alphanumeric()).rsplit(['.', '?', '!']).next().unwrap_or_default();
    let mut words = sentence.split_whitespace();
    words.next().is_some_and(|w| has(l.first, w)) && words.next().is_some_and(|w| !has(l.asks, w)) && !sentence.contains(',')
}

fn has(list: &str, word: &str) -> bool {
    list.split_whitespace().any(|w| w == word)
}

/// The language that at least every third word belongs to, and more of them than to the other.
fn language(words: &[&str]) -> Option<&'static Language> {
    let count = |l: &Language| words.iter().filter(|w| [l.common, l.open, l.half].iter().any(|list| has(list, w))).count();
    let (english, german) = (count(&ENGLISH), count(&GERMAN));
    let (l, most) = if english > german { (&ENGLISH, english) } else { (&GERMAN, german) };
    (english != german && most * 3 >= words.len()).then_some(l)
}
