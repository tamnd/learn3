# Security

This page is for a person who reviews learn3. It says what the code must protect, how it does this, and where to look. [SECURITY.md](../SECURITY.md) says how to report a fault.

## What must hold

1. A person sees only what they may see. This includes counts, search results, notifications and the live stream.
2. Nobody can act as another person.
3. A text, a picture or a file from one person cannot run a script in the browser of another person.
4. A program with an API token can do only what its scopes allow.
5. The server sends requests to addresses that a person chose only in the cases of [Requests from the server](#requests-from-the-server), and never to its own network.

The people who run the server can read all data. Messages are not encrypted from end to end.

## Sign-in

| Part | How it works | Where |
| --- | --- | --- |
| Password | Argon2id with 19 MB and 2 rounds. At least 10 characters, and not one from the list of common passwords | `account/signin.go` |
| Session | A random token in a cookie. The database has only its hash. It ends after 60 days without use | `account/signin.go` |
| Cookie | `__Host-learn3` with `Secure`, `HttpOnly` and `SameSite=Lax`. The setting `insecure` is for a computer without HTTPS, and there the name is `learn3` | `account/accountapi` |
| Wrong tries | After 5 for one name from one address, 30 from one address or 100 for one name, there is a wait. It begins with 10 seconds, doubles, and stops at 15 minutes | `account/signin.go` |
| Passkey | The challenge works one time and for 5 minutes. The device must check the person | `account/key.go` |
| Link by mail | It works one time and for 15 minutes. The database has only its hash | `account/mail.go` |
| API token | The database has only its hash. It works only on routes that name one of its scopes | `account/token.go`, `httpx/mux.go` |

## Requests from the server

| Case | To where | Where |
| --- | --- | --- |
| Push messages | The known push services | `webpush/client.go` |
| The proof of a link | The pages on other sites that a person shows on their page here | `account/place.go` |
| A post that also goes to another network | Bluesky, or the server of Mastodon or Bluesky that the person names | `crosspost/send.go` |

All these requests use the client of the package `outside`. It opens only `https` addresses, and it looks at the IP address when it connects, after the name server answered, so a name that leads to a private address does not work. A redirect to another host is not followed. An address with a port, a password or an IP number is refused in the form. The server reads at most 2 MB of a page and waits at most 10 seconds.

The address of a push service comes from the browser of a person, so `webpush/client.go` accepts only known services. A webhook only receives messages. learn3 does not call other sites for a link in a text.

## Keys for accounts on other networks

A person can connect an account on Bluesky or Mastodon, so that a post goes there too. For Bluesky they give an app password, and a password that does not have the form of one is refused. On Mastodon they allow it on their own server, with OAuth and PKCE, and learn3 asks only for the right to read the name of the account and to write posts.

The database has each key encrypted with AES-256-GCM. The key for this is in the file `secret.key` in the data folder, and not in the database or in a backup, so a stolen backup does not open these accounts. An encrypted key belongs to one person, one network and one server, and it does not work in another row. No page shows a key again. To remove the account deletes the key and the posts that wait, and on Mastodon the key also ends there.

Only what a visitor can read goes out. The server reads the post as a visitor at the time when it sends it, and it leaves hidden parts out, as the solution of an exercise.

## Requests

`httpx` has the rules for all routes, so a feature cannot forget them. A route that changes something needs an account, unless it says `httpx.Open`. A search for `httpx.Open()` gives the complete list of these routes.

`http.CrossOriginProtection` refuses a request from another site that changes something. It does not look at `GET`, so a `GET` route must change nothing that matters. `TestReadsChangeNothing` in `full/reads_test.go` opens the `GET` routes and compares all tables before and after. The list `marks` in this file has the exceptions: what a person saw, the last use of a session or a token, the look of a moderator at a case, and the push key of the site.

A body has a limit of 1 MB, unless the route sets another one. An unknown field is an error. Each person or address has a limit of speed.

## Who sees what

Each row that a person can read has an audience, and the package `access` turns the viewer into a condition of the SQL query. A page gets only rows that the viewer may see, so it cannot count or show others. Something that is closed gives the same answer as something that does not exist. Some pages say more to a member who has too few rights.

The tests with the names `TestAudience`, `TestHidden`, `TestForumClosed`, `TestNewsClosed`, `TestPlanClosed` and `TestShelfClosed` look at this from the side of a person who may not see something. `TestStudyCircle` in `full/` takes a member out of a group and opens each page that they know.

Some addresses have a secret in them: an invite, the link to a shared note, the calendar of a person, and a webhook. Each person with the address can use it until its owner ends it or its time is over.

## Texts and files from people

A text is Markdown. The package `doc` makes the HTML and lets no HTML of the person through. `TestHostileTexts` has the attacks that we know, and `FuzzDoc` looks for others. A page has a content security policy that allows only scripts and styles from files of the site. So a fault in `doc` alone does not run a script.

Another site cannot show a page of learn3 in a frame, because a person could then press a button that they do not see. Only the pages below `/embed/` can be in a frame. The server writes them for a visitor and does not look who asks. They have no script and no form, and they set no cookie.

A picture is decoded and written again as a new file, after a check of its size. A file from a person or from a pack goes out with a policy of its own that has `sandbox`, and the browser must not guess its type.

There are more fuzz tests for the notes that a person imports, for references, for packs, for formulas, for search words, for pictures and for the rights in a group. `grep -rn "^func Fuzz"` finds all of them.

## When a person leaves

A deleted account is hidden for 14 days, and the person can come back in this time. Then each feature deletes the data of the person, all in one transaction. The tests `TestEraseMember` and `TestEraseOwner` in `full` make something of each kind, delete the account, and search all columns of all tables for the id, the name and the texts of the person. This is what stays:

- The log of events has the id of the person until it deletes the events, which is after 90 days. The names of concepts in these events can be words from a private note, and the work of the night takes them out when an event is older than one day.
- A case of the moderators has the ids, without the texts, for one year.
- A group with other members goes on. It keeps the names of its channels, meetings and paths, and a topic of a chat keeps its name while others have messages in it.
- The user name stays closed for one year as a hash, so nobody can take the place of the person.
- A backup has everything until you delete it. After a restore, the server deletes the people again who are in the file `erased.txt` next to the backups. This file has the id of each deleted account and the time, and it stays.

## What learn3 does not do

- It does not set `Strict-Transport-Security`. Set it in the proxy that has the certificate.
- The count of wrong tries and the limits of speed are in the memory of one process. They begin again after a restart, and two processes count apart.
- A backup has all data in it and is not encrypted. The file can be read only by the user who made it.
- `serve --single` has no sign-in, because it is for one person on their own computer. It listens only on an address that other computers cannot reach.
- There is no second step after the password. A person who wants more can use a passkey, but the password still works.

## Where to begin

`go run ./cmd/learn3 serve --single` starts a site for one person. For a review with more accounts, use [start.md](start.md). Begin with `httpx/mux.go` and `httpx/serve.go`, then `access`, then `account`, then `doc`. After these, the routes of each feature are in the packages with names that end with `api` and `web`, and the rules are in the package without this ending.
