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

A change must not lose the data of an older version. `TestUpgrade` makes a site with the program of an older release, fills it through the API, updates it, and asks the same questions again. The new program can add members to an answer, but it must keep the old ones. Each new feature that stores something gets a line in `deeds` and a line in `questions`. The script gets the last release of each minor version and needs `gh`.

```sh
.github/old.sh /tmp/learn3-old
LEARN3_OLD=/tmp/learn3-old go test -v -run TestUpgrade ./cmd/learn3
```

The folder `browser` has tests that use Chrome. They do the ten main tasks as a person does them, and they open one page of each kind. On each page they look for accessibility faults with axe-core, in light and dark colours and in the width of a phone, and they look for broken links and for errors in the console. The folder is a module of its own, so run the tests there. The first run gets axe-core from the npm registry.

```sh
cd browser
go test ./...
```

Other programs use the names of the Go packages and of the API. Two files list them, and a test fails when the code is not the same as the list. When your change is right, write the lists again and look at the lines that changed. [docs/versions.md](docs/versions.md) says which changes we can make.

```sh
go test ./arch ./full -run TestNames -update
```

## Rules for text

Write plain English with short sentences. Use the active voice. Put one paragraph on one line, and do not break a line in the middle of a sentence. Do not use the em dash or the en dash.

## Pull requests

One pull request does one thing. The title says what changes, as "Add mute to profiles". The body says why, and how you tested it. We squash each pull request to one commit.
