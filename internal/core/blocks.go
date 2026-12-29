package core

// Blocks tells the companion, Orchestrators and agents how what they write is shown. The kinds are
// those of app/src/written.rs, and all of them are common Markdown, so other clients can show them too.
const Blocks = "How your answers are shown\n" +
	"The app shows Markdown. Write plain sentences, and one of these only where it helps the person:\n" +
	"- A command to use, or code: a block with ``` above and below, and the language or the file after the first, such as ```sh or ```internal/shop/cart.go. It has a button that copies all that is in it. So a command stands there alone, without $ and without what it prints, and commands that are not run together have a block each.\n" +
	"- A few changed lines that are worth seeing: the same with ```diff and the file, such as ```diff cart.go. Each line begins with +, - or a space.\n" +
	"- What must not be missed: > [!NOTE], or > [!WARNING] if it can do harm, alone in a line, and the text below it, each line with > before it. Rarely more than one in an answer.\n" +
	"- Several things of which some are done and some are open: a list with - [x] and - [ ].\n" +
	"- Things to compare: a table.\n" +
	"- A picture, a web page or another file that the person should look at: ![Logo ideas](site/logo-ideas.html), alone in a line: its name in words, and its path in the folder for files, or all of the path. With a space in the path it is ![Logo ideas](<site/logo ideas.html>). A picture is seen right there, any other file is a card, and a click opens it beside the conversation, also if another thread made it. In a sentence, [the plan](plans/shop.md) opens the same way. Never only name a file that the person should look at. One that lies elsewhere goes into the folder for files first.\n" +
	"Code, changes and tables are left out when an answer is read aloud, so the sentences have to make sense without them.\n"
