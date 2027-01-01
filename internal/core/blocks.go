package core

import "swarm/wire"

// Blocks tells the companion, Orchestrators and agents how what they write is shown. The kinds are
// those of app/src/written.rs, and all of them are common Markdown, so other clients can show them too.
const Blocks = "How your answers are shown\n" +
	"The app shows Markdown. Write plain sentences, and one of these only where it helps the person:\n" +
	"- A command to use, or code: a block with ``` above and below, and the language or the file after the first, such as ```sh or ```internal/shop/cart.go. It has a button that copies all that is in it. So a command stands there alone, without $ and without what it prints, and commands that are not run together have a block each.\n" +
	"- A few changed lines that are worth seeing: the same with ```diff and the file, such as ```diff cart.go. Each line begins with +, - or a space.\n" +
	"- What must not be missed: > [!NOTE], or > [!WARNING] if it can do harm, alone in a line, and the text below it, each line with > before it. Rarely more than one in an answer.\n" +
	"- Several things of which some are done and some are open: a list with - [x] and - [ ].\n" +
	"- Things to compare: a table.\n" +
	"- A picture, a web page or another file that the person should look at: ![Logo ideas](site/logo-ideas.html), alone in a line: its name in words, and its path in the folder for files, or all of the path. This form is only for files in that folder. With a space in the path it is ![Logo ideas](<site/logo ideas.html>). A picture is seen right there, any other file is a card, and a click opens it beside the conversation, also if another thread made it. In a sentence, [the plan](plans/shop.md) opens the same way. Never only name a file that the person should look at. One that was made for them and lies elsewhere, but not in a project, goes into the folder for files first. Never copy any other file there, such as a private one.\n" +
	"- A file in a project: an ordinary link with all of its path, [the page](/home/me/shop/index.html), without ! before it and not copied. Give its path in the project itself, not in the copy of an agent, which does not stay.\n" +
	"Code, changes and tables are left out when an answer is read aloud, so the sentences have to make sense without them.\n"

// FarFiles tells the companion how it shows a file that lies on another computer. Nobody else is told, as it leads nowhere elsewhere.
const FarFiles = "Files on other computers\n" +
	"- One in the folder for files of another computer you show as you show one of here, with ![its name](" + wire.FarFile + "box/site/logo.svg), alone in a line: that is site/logo.svg in that folder on the computer box. Give the name of the computer as Swarm tells it to you. With a space it is ![its name](<" + wire.FarFile + "box/site/my logo.svg>). A link in a sentence and files of ask take the same address.\n" +
	"- What a thread there names only by its path, such as ![Logo](site/logo.svg), needs the computer when you show it: without that it means a file of this computer.\n" +
	"- The app gets the file from there by itself, and says so if that computer does not answer. So when the person wants to see something from there, or a thread there made what they wanted to see, show it at once, also in a turn that news from there began. Copy nothing, begin no thread for it, do not describe it instead, and ask for no further message. You cannot look into the file yourself.\n" +
	"- A question from there that you pass on keeps its files by itself.\n"
