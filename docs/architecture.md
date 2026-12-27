# Architecture

## Layers

```
cmd/learn3     the binary
full           all features joined
features       account  post  tag  moderate  library  note  blog  path  practice
               progress  review  discuss  search  notify  group  chat
learn3         App and the contract of a feature
kernel         id  ref  errs  access  db  event  job  live  blob  doc  httpx  ui  mail
```

An import goes down. It never goes up, and it never goes from one feature to another feature. The test in `arch` reads the import graph and fails on a wrong import. This is why there is no `internal/` folder. The border is a rule that a test checks, and you can still import each part.

## A feature

A feature is one product, as posts or notes. It has up to three packages:

| Package | Holds |
| --- | --- |
| `post` | The types, the rules, the SQL and the migrations |
| `post/postapi` | The JSON handlers |
| `post/postweb` | The pages |

A feature is a Go type with the method `Name`. Everything else is an optional interface, as migrations, routes, event readers, export and erase. The app looks for these interfaces when it starts.

## How features work together

- **A small interface.** A feature declares what it needs. The package `full` gives the value.
- **An event.** A feature writes an event in the same transaction as the change. Other features read it after the commit.
- **A slot in a page.** One page has named places, and `full` fills them with parts of other features.

## Access

Each row that can be shared has an author and an audience. The audience is private, one space, or public. A space is a group, a channel or the followers of a person. All lists use one filter, from the package `access`.
