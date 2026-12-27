# How to contribute

## Before you start

Open an issue for a change that is larger than a small fix. Say what you want to do and why.

## Rules for the code

1. A feature package does not import another feature package. It imports the kernel only. The test in `arch` checks this.
2. A feature that stores data of people must export and erase that data.
3. Each change has a test. Tests use a real database, not a mock.
4. All tests pass on SQLite and on Postgres.
5. Go files are formatted with `gofmt -s`.

## Run the tests

```sh
go vet ./...
go test ./...
```

Set `LEARN3_TEST_POSTGRES` to a database address to run the same tests on Postgres. The tests make their own schemas and remove them at the end.

```sh
docker run -d --name learn3-pg -e POSTGRES_PASSWORD=learn3 -p 127.0.0.1:5433:5432 postgres:18-alpine
LEARN3_TEST_POSTGRES='postgres://postgres:learn3@127.0.0.1:5433/postgres?sslmode=disable' go test ./...
```

## Rules for text

Write plain English with short sentences. Use the active voice. Put one paragraph on one line, and do not break a line in the middle of a sentence. Do not use the em dash or the en dash.

## Pull requests

One pull request does one thing. The title says what changes, as "Add mute to profiles". The body says why, and how you tested it. We squash each pull request to one commit.
