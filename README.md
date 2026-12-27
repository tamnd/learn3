# learn3

learn3 is a platform for people who learn a subject by themselves and with others. It joins posts, notes, a blog, groups, chat and questions with the text that people learn from. The first subject is mathematics, with the content of [Math 3.0](https://math3.tamnd.com).

Everything that a person writes can point to a concept, a theorem or an exercise. The page of a theorem then shows your notes on it, the questions of others about it, and the articles that explain it.

**State:** early work. The [milestones](https://github.com/tamnd/learn3/issues?q=label%3Amilestone) show what is done and what comes next.

## Design

- One Go module. Each feature is a package that you can import by itself. There is no `internal/` folder.
- One binary with all features and one data folder.
- SQLite is the default database. Postgres is an option.
- Pages are HTML from the server. There is no Node and no front end build.
- Each feature can export and erase the data of a person.

[docs/architecture.md](docs/architecture.md) has the packages and the rules between them.

## Build

You need Go 1.27.

```sh
go test ./...
```

## Licence

The code has the MIT licence. Content packs have their own licences. The text of Math 3.0 is under CC BY-NC-SA 4.0.
