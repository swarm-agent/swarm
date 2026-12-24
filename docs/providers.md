# Adding a provider

A provider connects Swarm to one AI service or program. Everything Swarm needs
from it is in [`internal/provider/provider.go`](../internal/provider/provider.go);
nothing else in Swarm knows which providers exist.

1. Make a package `internal/provider/NAME` with a type that has `Status` and
   `Open`, and a chat that has `Step` and `Close`.
2. Add one line to `daemon` in `cmd/swarm/main.go` and one to `bench/provider`.
3. Give `Status` a `Name`, one sentence `About` it, and, when it is not ready, a `Fix`: the
   app shows them to somebody who has never used it. The recommended models come from
   swarm-models with the prices.
4. Run `go run ./bench/provider NAME/MODEL` until everything is `ok`. It makes
   about 15 short calls to the real model.

## What a step is

One step is one time the model writes. It ends when the model wants tools or has
finished. Swarm saves each step as one unit, runs the tools, and gives their
results as the news of the next step.

- **A plain API** sends the history and the news with each step, and streams the
  answer.
- **A program with its own loop**, like Claude Code, stays open between steps. It
  waits for its tools while Swarm saves and runs them.

## Promises

- `Step` gives text to `Out` the moment it arrives.
- If the provider has to make a step again after text was given, it calls
  `Out.Restart` first.
- When the context ends, `Step` returns within a second.
- Every call has an ID that is unique in the conversation, and valid JSON as input.
- Tokens are counted also when `Step` returns an error: they were paid for.
- `Setup.History` is enough to continue, also without `State`: Swarm may have been
  killed, or the person may have changed to this provider in the middle.
- `State` is the provider's own. Swarm saves it and gives it back unchanged, only
  to the same provider. Keep signed thinking and conversation IDs there.
- Errors are a `provider.Error` whose kind says what can be done. Trying again
  inside a step is the provider's job, because only it knows the service.
- `Reply.Seller` says whose prices count, and `Reply.Paid` whether a plan covers the step.
  If a step asked the service more than once, `Reply.Requests` has each of them, because
  a long request can cost more for each token.
- `Reply.Model` is the model that answered, as the service names it, or empty if it
  does not say. A name that is asked for can stand for another model.
- Keys and sign-ins never go into errors, `State` or logs.

## Prices

Models and prices are kept in one place, the swarm-models repository. Swarm has a small copy of
what it needs, `internal/prices/list.json`, so that it runs without that repository. Never change
the copy by hand: change swarm-models, generate it, then run `go run ./internal/prices/update`,
which reads the folder next to this one and says what is new. `checked` is the day the seller was
last read.

Only the normal price counts, not the one for batches, for more speed or for a region. A
model that is not in the list has no cost until it is; its steps get one at the next start.

## Not there yet

Claude Code takes care of these itself. A plain API will need them, and the first
one that does should add them for all:

- a kind of error for a conversation that no longer fits, and how much a model holds;
- saying that an answer was cut at the length limit, or refused;
- images and files in messages and results.

An error of the kind `Limit` or `Busy` is no failure: the core closes the conversation, waits
until `Until`, or a little longer each time, and makes the same step again. A provider only
has to say which kind it is.

## Claude Code

- It runs on the person's own sign-in. `Paid` is `plan` for a sign-in with a subscription,
  and `money` for one that pays for each token, or once the plan is used up and the
  account goes on for money.
- It adds two things to every prompt that cannot be turned off: the email address
  of the account, and a note that names `~/.swarm/claude` as the working folder. The
  system prompt has to name the folder an agent really works in.
- One waiting program takes about 140 MB, about 35 MB of it its own. Swarm keeps
  one open only while an agent works.
- When Swarm is killed, Linux ends the programs at once. On a Mac they finish their
  answer first.
