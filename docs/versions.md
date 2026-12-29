# What stays the same

A version has three numbers, as 1.4.2. This page says what you can build on, and what can change with each number. The promises start with version 1.0.0. Until then a minor version can change a name, and [CHANGELOG.md](../CHANGELOG.md) says so.

| The number that goes up | What it means |
| --- | --- |
| The last one, 1.4.2 to 1.4.3 | Faults are repaired. |
| The middle one, 1.4 to 1.5 | There are new things. What you had still works. |
| The first one, 1 to 2 | Something that you use can be gone. We do not plan this. |

## Your data

You can go from each older version to a newer one in one step with `learn3 migrate`. The way back is a backup. A backup of an old version can come back with a newer program.

## The API

This is for each route below `/api/v1`.

- A route stays, with its method, its scope and its members.
- A member of an answer keeps its name and its type. A member that the OpenAPI document calls required is always there.
- An answer can get new members, and a list of words such as the kinds of a notification can get new words. Your program must ignore what it does not know.
- A request can get new members that you can leave out. The server refuses a member that it does not know, so a wrong name does not stay unseen.
- The rights of a role are a number, with one bit for each right. A bit keeps its meaning, and a new right gets a new bit.
- The texts of errors can change. Use the status and the field `type`, not the title.
- Most lists give `next` when there is more. Send it back as `before` to get the next part. A few routes count pages and take the number `page`.

The document is at `/api/v1/openapi.json` on each site. The pages for people are not an API. Their addresses stay, because people share them, but the HTML can change with each version.

## The Go packages

- An exported name stays, with its type. A function does not get a new parameter.
- A struct can get new fields, so write the names of the fields when you make one: `note.Options{Now: clock}`.
- An interface that you give to learn3 does not get a new method. An interface that learn3 gives to you can get one.
- The packages below `cmd` and `examples`, and the packages with a name that ends in `test`, are not part of this promise.
- The tables in the database are not part of it. Use the services, or read the archive of a person.

learn3 uses the newest Go. A minor version of learn3 can ask for a newer version of Go.

## The program

The commands, their flags and the names of the settings stay. The text that a command prints is for people and can change.

A pack has the number of its format. A new version reads all older formats.

## How we keep these promises

The names of the Go packages are in `arch/testdata/names.txt`, and the API is in `full/testdata/api.txt`. A test compares both with the code, so a change of a name is a line in the pull request that a person has to accept. Another test fills a site with each older version, updates it, and compares the answers of the API.

A fault in security can be a reason to break a promise. Then the change is as small as possible, and the list of changes says it first.
