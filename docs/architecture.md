# Architecture

## Layers

```
cmd/learn3     the binary
full           all features joined
features       account  post  tag  moderate  library  note  blog  path  practice
               want  progress  rhythm  review  discuss  search  notify  group  chat
               direct  shelf  meet  share  room  crosspost
learn3         App and the contract of a feature
kernel         id  ref  errs  access  db  event  job  pace  once  live  blob  doc  archive  httpx
               day  cover  poster  ui  mail  outside  webpush
```

An import goes down. It never goes up, and it never goes from one feature to another feature. The test in `arch` reads the import graph and fails on a wrong import. This is why there is no `internal/` folder. The border is a rule that a test checks, and you can still import each part.

## A feature

A feature is one product, as posts or notes. It has up to three packages:

| Package | Holds |
| --- | --- |
| `post` | The types, the rules, the SQL and the migrations |
| `post/postapi` | The JSON handlers |
| `post/postweb` | The pages |

A feature is a Go type with the method `Name`. Everything else is an optional interface, and the app looks for these interfaces when it starts:

| Interface | Methods | For |
| --- | --- | --- |
| `Migrator` | `Migrations` | Tables |
| `Keeper` | `Export`, `Erase` | The data of a person. A feature with tables must have it, and without it the app does not start |
| `Router` | `Routes` | JSON routes and pages |
| `Subscriber` | `Subscribe` | Events that it wants to read |
| `Worker` | `Jobs` | Work on a schedule |
| `Resolver` | `Kinds`, `Resolve` | The title and the address of its things, for texts that point to them |

[examples/questions](../examples/questions) is a small feature with a table, two routes, an event, export and erase. It is a good start for a feature of your own.

`learn3.New` joins features into an app. The app gives you an `http.Handler`, and it does not listen on a port or read a file. So you can put it into a server that you already have, with the sign-in that you already have.

## How features work together

- **A small interface.** A feature declares what it needs. The package `full` gives the value.
- **An event.** A feature writes an event in the same transaction as the change. Other features read it after the commit.
- **A slot in a page.** One page has named places, and `full` fills them with parts of other features.

## Pages

The server writes HTML, and each page works without a script. The package `ui` has the frame of a page, the style, the fonts and the words. A package with pages gives `ui.Web` a folder with three parts: `pages` for the templates, `words` for one TOML file per language, and `assets` for styles, scripts and pictures.

A package says where its pages are with a `ui.Link`. The main bar has the areas of the site, as Today, Learn, Notes, People and Progress. Links with the same `Group` make one entry in the bar, and the page of each of them has all of them at the top as tabs. A link with `Top` is an icon at the top right. A link with `New` is in the menu of the button "New". A program that does not use a feature does not have its links, so the bar is always right.

The package `cover` draws the front of a book as an SVG from its subject and its name, and it keeps no data. The same name always gives the same picture, and the address of the picture has all that it needs, so a browser keeps it. `ui.Cover` with the template `cover` puts the title on it, and the template function `tiles` draws one small square for each section.

The package `poster` draws the picture that another network shows next to a link: the colour and the figure of the cover with the title in large words. The type of the data of a page has the method `Shows` when the page is about one thing, and the shell then writes the tags for the preview through the option `Preview` of `ui`. They are only on the pages of a visitor, because the programs of the networks read a page as visitors. The picture is also made for a visitor at each request, so a thing that is private or deleted has none. The letters come from Inter and Noto Sans Math, which are free fonts with their licences in `poster/fonts`. A title in letters that they do not have, as Arabic, is not in the picture.

A page whose data has the method `Shows` also has the button for the sheet for sharing, when the option `Share` of `ui` has its address. The sheet is the page `/share?of=post:03n659arw0000` of `share/shareweb`, and its script opens it above the page. The package `share` has the other networks as plain data: a name and an address with `{text}` and `{url}`. So a new network is one line there and one drawing in `share/shareweb/assets/networks.svg`. The drawings of the networks come from Simple Icons, which are free under CC0.

A card about the learning of one person is different, because its words come from private things. `share.Service` keeps the card as a copy in the table `share_link`, with the hash of the secret that is in the address `/s/...`. The form sends only which card the person wants and what it must show. `shareweb.Cards.Learned` makes the words each time from the study of this person, so nobody can make a card about a chapter that they did not read. The name and the face come from the account when somebody opens the card. A report about a card gives the moderators its text and its id, and not the secret.

`crosspost` sends posts to Bluesky and Mastodon. The form of a new post writes only a line into the table `crosspost_post`, and a job sends the lines each minute, so a slow server does not hold up the person. The package knows nothing about posts: `full` gives it a function that reads a thing as a visitor and returns its text and its picture. The id of the line is the key of the post on Bluesky and the `Idempotency-Key` on Mastodon, so a second try after a lost answer does not make a second post.

The variables at the start of `ui/assets/learn3.css` are the whole theme: the colours, the fonts and the widths. A page is grey, and what a person reads or uses is in white areas on it (the class `area`). A page that has no area is one white sheet. No thing has a line around it, only a thing that floats has a shadow, and green always means that a person learned something. Tests in the package `arch` check these rules, the contrast of the colours in the light and in the dark theme, and the size of the style sheets.

The program does not start when a template names a word or a file that does not exist, or when a word is missing in one language. `uitest.Words` finds the words that nothing uses, and the error messages in the code that have no text in a language. `uitest.Browser` opens the pages in a test, sends their forms as a browser without JavaScript does, and checks the labels and headings of each page.

The template `editor` of `ui` is a field for a text with formulas. With a script, it shows below the field how the text will look, and it gets this from the route of `doc/docapi`. Without a script it is an ordinary field. The template `card` shows the title and the address of a thing that a text points to.

A page can load only files of its own address, and it can have no script and no style inside. The policy in the answer says this to the browser. A file has a hash in its address, so a browser keeps it for a year.

The colours and the fonts are variables at the top of `ui/assets/learn3.css`. To put the pages into another site, set them, or give `ui.Options` a template of your own as the shell.

## Access

Each row that can be shared has an author and an audience. The audience is private, one space, or public. A space is a group, a channel or the followers of a person. All lists use one filter, from the package `access`.

## Database

A feature writes plain SQL that SQLite and Postgres both accept. The package `db` changes the parameters and the types for each database, and it has one test helper that runs a test on both.

```go
notes, err := tx.All[Note]("SELECT id, title FROM note_note WHERE author = ? ORDER BY id DESC LIMIT 50", author)
```

`Read` gives a transaction that sees one state. `Write` gives a serializable transaction, so it can read, decide and write. The database can ask for a second try, and then the function runs again. An effect outside the database goes into `tx.After`.

A function in `Read` or `Write` never starts another transaction, also not through the service of another feature. Each transaction holds a connection, and there are only some of them. When all connections are with callers that wait for a second one, the program stands still. So a service first finishes its transaction, and then asks the others. The databases of `dbtest` give an error when a function does not follow this rule, so the tests find it.

A page often asks several services for one answer. `Snapshot` gives them a context with one read transaction. Each `Read` with this context uses it, so all of them see the same state and need one connection. A `Write` in it is an error, because the reads would not see its change.

The handler of the app does something similar for each `GET` request, with `Share`. All services that make one page read in one transaction, and it ends when the first bytes of the answer go out, so a slow client or an open stream does not keep a connection. A `Write` is allowed here: it ends the transaction, and the next `Read` starts a new one and sees the change. The transaction also keeps small answers, because several services ask the same question for one page, as "is this person in this group". The state in a transaction does not change, so the answer cannot be old.

`Exec` runs one statement that writes, without a transaction around it. It is for a statement that has its whole condition in itself. The readers of events save their places with it, so on Postgres they never stop the transactions of people.

On Postgres two transactions of `Write` can stop each other when they touch the same page of an index, also when they have nothing in common. The database then stops one of them, and `Write` runs it again. After three such tries the transaction runs alone in its process and the others wait for it.

`WriteLocked` is for a function that runs very often at the same time, as the one that saves a message in a channel. Its transactions stop each other only when they change or hold the same row. So the function must hold each row that decides if it can write, with a query that ends with `{{hold}}`. The message holds the row with the audience of its channel, so it cannot get into a channel that closes at this moment. On SQLite, `WriteLocked` is the same as `Write`.

The migrations of a feature are SQL files in its package. A file that ran must not change later, and `Migrate` checks its hash.

## Events and jobs

Features do not call each other when something happens. `event.Append` writes an event in the same transaction as the change, so there is no event without its change and no change without its event. Each reader has a name and a place in the list of events. It gets the events one at a time and in order. After a quiet time a reader starts at once. On a busy site it waits 100 milliseconds between two looks, so it takes several events with one question to the database.

```go
bus.On("tag", []string{"note.created", "note.changed"}, func(ctx context.Context, e event.Event) error {
	return tags.Index(ctx, e.Object, e.About)
})
```

A reader can get the same event twice after a crash, so its work must be safe to repeat. After an error it tries again with longer pauses. After 20 errors it puts the event on a list for the host and goes on. An event has no text of a person in it, only references.

`job` runs work on a schedule, as cleaning old sessions each night. The time of the next run is a row in the database, so a restart does not lose a run. With more processes on one database, each run happens in one of them.

## Live signals

An open page hears that something changed, as a new notification. The package `live` sends a signal, and the signal says only what changed and where. The page then asks for the new things with a normal request.

```go
err := live.Send(tx, live.Signal{Person: person, Kind: "notify"})
```

This has three results. The request checks the rights, so a signal gives nobody a text that they cannot read. A lost signal does no harm, because the next request brings everything that is new. And the server keeps no old signals for a browser that comes back.

A signal is for one person or for a space, and it goes out after the transaction commits. On SQLite it stays in the process. On Postgres it uses `NOTIFY`, so it reaches the pages of all processes with the same database. Postgres lets only one transaction with a `NOTIFY` commit at a time, so the signals do not go with the transactions. One sender for each process takes all signals that wait and sends them together. When a process stops by force between the commit and the signal, the signal is lost. A page then sees the change at the next signal or when it opens again. The signal that ends the stream of a person can be lost in the same way when there are several processes. Such a stream then shows only the ids of new messages, each request for a text is refused, and the stream ends after one hour at the latest. Each process has one more connection for this, which is not in the number of `pool_max_conns`.

The address `/api/v1/stream` has the signals as server-sent events. All pages of the site in one browser share one stream: a page that the person can see holds it, and it tells the others. A script listens to the event `live` of the document. The kind `ready` means that the page can have missed something and must look once.

Some signals are about something that the database does not have, as a person who writes a message now. `Hub.Say` sends such a signal at once, without a transaction of the caller. `Hub.Come` says that a person looks at a space now, and `Hub.Here` lists the people who are there. Each process keeps this list only in memory. It hears the calls of all processes, and it forgets a person 90 seconds after the last call. After the start of a process the list needs up to 40 seconds until it is complete.

A stream has the spaces of the person at its start. A feature calls `live.End` when a person can read less or more than before. Then the streams of the person end, and the browser comes back with the new rights. A sign-out ends the stream of its session. A browser that takes too long to read loses its stream too, so it does not make the others slow.

`App.Run` runs the hub. A process that only answers requests runs `App.Live().Run`.

## Texts and formulas

All texts have one format: Markdown with formulas, references, tags and blocks. [format.md](format.md) shows it. The package `doc` reads it, and a feature chooses a profile that says which forms are possible. A message has no headings, and only a note has review cards.

Showing a text has two steps. `Render` makes HTML when the text is saved, with a mark for each reference. `Fill` puts the titles and links into it when the page is made, because a title can change and one reader can see a thing that another cannot.

HTML in a text is shown as text. The package writes all HTML from its own tree, so there is no list of dangerous tags. A fuzz test reads the result as a browser does and checks that only our elements are in it.

`doc/mathml` turns TeX into MathML on the server, so a page needs no script for its formulas. A page needs a font with a `MATH` table, and `doc/mathml/mathfont` has one together with the style. [measurements.md](measurements.md) shows how we tested it.

A reference in a post also gives a card below the text. The post shows one card: the thing that the post is about, or the first content that the text names. `doc.Shown` finds it and leaves out what is in a spoiler, so a card never gives a solution away. The post keeps only the reference, so the card has the current title after a new edition.

The other direction works too: the page of a theorem, an exercise or a concept shows the posts about it. `tag` keeps which posts point to what. `library.Names` gives the old names of a theorem, so its page also has the posts from before a new edition. The app connects the two, and neither package knows the other. A program gets the same posts from `GET /api/v1/posts?about=stmt:math/thm:rank-nullity`.

## Pictures

`blob` keeps the files. `blob.Store` has three methods, and `blob.Folder` is the one that the binary uses. The name of a file is the hash of its content, so the same picture is on the disk once.

A person first adds a picture and gets its id. Only this person can see it then. A feature takes the picture in the transaction that writes the text, and from there the feature answers who can see it. A picture in a post has the address of the post, so it has the same readers as the post. A picture that no feature takes goes away after a day.

The server never sends a file that a person made. It checks the size of the picture before it decodes it, turns it upright, and writes new files with at most 1,200 and 2,400 pixels of width.

The picture of a person is a square with at most 320 pixels on a side. The server cuts it from the middle of the file. `account` keeps its id, and everybody can see it until the person or a moderator takes it away, or the account ends.

## Polls

A poll is a part of a post, and its question is the text of the post. It has 2 to 5 choices, and each choice is one line that can have a formula. It is open for 1 to 7 days, and nobody can change it.

A vote is secret and final. The author cannot vote. A person sees the votes after an own vote, and everybody sees them at the end. The author sees them at any time, but not who gave them. A vote makes no event, because an event would name the person.

## Kinds of posts

A post has one of three kinds: an ordinary post, "understood" or "finished". The two last kinds are about a thing of the library, and `post` does not know the library. For a finished chapter or book, `post` asks `post.Options.Done`, and `full` gives a function that looks if the person read all sections. It returns the numbers, and `post` keeps them in the row of the post. So a person cannot write their own numbers, and a new edition of a book does not change an old post.

The feed gets the covers, the places in the books and the button "To learn" through the options `Spots` and `Want` of `postweb`, and the sections of today through `Today`. Without them the posts have no covers, and the rest of the page is the same.

Questions and articles come into the feed through the option `Others`, and the people to follow through `Meet`. Each source gives its things before an id and the place where its page ends. `postweb` puts them together in the order of the ids, and ends the page at the first of these places, so no thing is lost between two pages.

## Reactions

`react` knows a thing only by its reference. It asks the app for the card of the thing, and the card says who wrote it and whether it is an answer. A viewer who gets no card cannot react. So `react` works with posts, and with the things of any other feature that gives cards with an author.

A page shows the reactions through a slot: `postweb.Options.React` takes a `ui.Reactor`, and `reactweb` has one. Without it, a post has no reactions, and the rest of the page is the same.

"Well done" has its own button, because one touch must be enough. It is for posts and articles, and not for answers, which have "This helped me". Nobody can give either of them to their own text.

The mark "This helped me" is only for answers. Everybody sees the number, and only the author sees the people. There is no total for a person. The answers to a question are in the order of the people whom they helped, and no other list is in the order of reactions.

## Lists

A list is a set of people with a name, and it is private or public. It has a timeline of its own: the page of a list shows the posts of the people on it, and each viewer sees only the posts that they can read. A person has at most 100 lists, and a list has at most 500 people.

`list` does not know what a post is. The app gives `listweb.Options.Posts` a function that makes a timeline for some people, and `postapi.Options.List` a function that gives the people of a list. A site without posts can still use lists, and the page of a list then shows the people.

Nobody sees that they are on a private list. A person on a public list sees it on the page with their lists and can leave it, and the owner cannot add them again. A block takes both people off the lists of each other.

## Tags

A word with `#` in a text is a tag, as `#topology`. A tag has a page with the posts, the articles and the questions that have it. Capital letters make no difference, so `#Topology` is the same tag.

`tag` does not read texts. An event of a post has all references of its text in the field `About`, and `tag` keeps them in one table: tags, and also concepts and theorems. An event of an edit has the full new set, so it takes the place of the old one. The table has the author and the audience of each post, so the access filter works on it as on the posts. The page of a tag can be a moment behind, because the event comes after the post is there. Answers and comments are not in the table: you find them on the page of the question or the article.

A concept is a tag too, with one page for all its names. `library` knows its terms and their other forms in each language, so `[[rank]]` and `[[hạng]]` are the same concept. A word that is the term of two concepts leads to neither of them. An own name of a concept comes before a term.

`GET /api/v1/concepts/find` gives the concepts for a word. The editors ask it after `[[` and after a tag, and offer the concepts below the text. `ui` has only the address in `ui.Options.Concepts`, and a site without a library has no offers.

`tag.Service.Public` gives the public texts about some concepts. `full` uses it for the timeline Near your study and for the part "Close to this" on the page of a concept, which has texts about the concepts one step away on the map.

`tag.Service.Objects` gives the ids of the things of one kind for a tag, a concept or a theorem, and `post.Service.Found` makes a timeline of them. The two features do not know each other. `full` connects them with a function.

The page with all tags has the ones of the last 30 days. The tag that somebody used last is first, and the number of people does not change the order. So nobody can lift a tag with many posts. The concepts come first and in the same order. A link to a concept in an article does not count there, because an article can have many links and be about something else.

## Questions

`discuss` keeps questions, answers and replies. A thread has the thing in the content that it is about, and `discuss` does not know what that thing is. `full` gives it the cards of the library, the count of the people who were helped from `react`, and the finished exercises from `practice`.

The table of the threads has the number of the newest visible text. The lists use it for their order and for their pages, so a list needs no count over the answers. A deleted text leaves a row without its content while another text needs its place, and the row goes away with the last of them.

The comments under an article or a shared note, and the talk about a prompt of a book, are threads too. Such a thread is a room: it has no title, no text and no author, and its row comes with the first comment. `discuss` knows only the reference of the thing and the number of the prompt. It asks `Options.Places` each time what the thing is and if the viewer can open it, so a comment is never open to more people than the thing. The address of a shared note has a secret, and `discuss.WithKey` puts it into the context for that question.

The threads of a channel of a group have the id of the channel. `discuss` does not know groups: `Options.Forums` says for each viewer what the channel is, who can read it and what the viewer can do there. `full` makes this function from `group.Service.Channel`, and gives the kind `forum` to the groups. The right to read a thread comes only from the channel, never from the author. So a person who leaves the group loses access to their own threads at the same moment.

When a channel becomes closed or open, `Shift` changes the audience of the threads in the transaction of the group, and this decides who can read. A reader of the event `forum.shifted` then writes an event for each text in steps of 200, so that the copies in other features change too. When a channel is deleted, its threads have no reader from this moment, and the same reader deletes them.

The news of a group are posts with the id of their channel. `post` does not know groups: `Options.Channels` says for each viewer what the channel is and what the viewer can do there, and `full` makes this function from `group.Service.Channel`. The right to read a post comes only from the channel, never from the author. The timeline Following reads the news of all groups of the viewer with one more query, and puts them between the posts of the people whom the viewer follows. The queries for a person, a list and everybody leave the posts of channels out.

`Shift` works for posts as it does for threads, with one difference. It also writes a small row for the channel in the transaction of the group. A person can write a post at the moment when the channel closes, and the post asked for the audience before that. Such a post touches the same row, so one of the two transactions comes after the other and sees its change.

The plan of a group is a path with the id of its channel and without an author. `path` does not know groups: `Options.Channels` says for each viewer who can read the channel and who can change its plan, and `full` makes this function from `group.Service.Channel`. The database allows one plan for each channel. The ticks have the person as their key, so they are the same for a plan and for a path of one person. `Shift` changes the audience of the plan or deletes it in the transaction of the group. A reader of `path.deleted` then deletes the ticks in steps of 1000.

`meet` keeps the meetings. It asks `Options.Channels` for the channel as `path` does, and `full` gives both the same answer. A series is one row for each week, so each meeting has its own time and version, and a query for the next meetings needs no arithmetic with dates. The time is stored in UTC with the name of the time zone beside it. The address of a calendar is a secret link of the package `access`, and the database has only its hash. The link opens the calendar as the person who made it, with the groups that they are in at the moment of the request.

`room` keeps the study rooms. A room is one row with its start and the lengths of the work and the break, and each page calculates the same clock from them, so no process has to run it. The hub of `live` knows who is there, with one word for what each person does, and the database never has it. The row has the time of the last call, and a room without a call for 3 minutes is over from this time on. So no job has to close rooms, and a server that stops does not leave an open one behind. The browser of a person in a room has the cookie `study` with the id of the room and the word. It is not a secret, because each request asks for the group again. `ui.Options.Bar` puts the clock into the line of icons, and a page without the cookie makes no query for it.

`shelf` keeps the notes and the articles that people put in a channel of a group. It keeps only the reference of the thing, the person who put it there and the day. It asks `Options` for everything else: for the channel and the rights of the viewer in it, for the title of a thing and for the text of a note. `full` makes these functions from `group`, `note` and `blog`, so these packages do not know `shelf`. There is no copy of the audience: each request asks the channel again, so a person who leaves the group or cannot see the channel any more has no access from this moment.

`note` has two methods for this, `Lent` and `ReadLent`. They give the title and the text of a note without a question about the reader, because `shelf` asked the channel before. The page where a person shares a note shows its shelves through the option `Shelves` of `noteweb`. When a moderator closes a note, `note` calls `Options.Withdraw`, and the note goes off all shelves. The comments of a shared note on a shelf are a room of `discuss` with the entry as its thing, and not with the note. So each shelf has its own comments.

`blogweb`, `noteweb` and `libraryweb` have an option for a function that returns HTML, and `full` gives them the comments and the links to the talks. They do not know `discuss`.

[discussion.md](discussion.md) has the rules that a person sees.

## Search

`search` keeps one row for each text: the words, the author and the audience. A feature with texts has a method `Texts`, which gives them in the order of their ids. `full` gives these methods to `search`, and the search does not know what a post or a book is. After an event as `note.edited`, the search reads the note again with the same method. So the index is right also when two events come in the wrong order or one comes two times.

Both databases have a search for words, FTS5 in SQLite and `tsvector` in Postgres, but their rules for words are different. So `search` cuts the text itself: small letters, no accents, no plural. It writes one line of words, and the database only cuts this line at the spaces. A name in a formula, a word in a title and a word with its accents are words of their own in the line. So a question for `\ker` or for "hạng" needs no second index.

The line also has a mark for the people who can read the text: everybody, one space or only the author. The question to the index has the marks of the viewer. The access filter on the three columns is in the same query, as in all lists. At the end, the feature of the thing gives the card of each result, and a result without a card is left out. This is the last check, because the index can be some moments behind.

The database gives at most 300 texts for each condition, and Go puts them in order. So the order is the same on both databases, and a test with 100 questions checks it. [search.md](search.md) has the rules of the order.

A new edition of the books is written next to the old one, in small transactions, and one transaction changes to it. The texts of people from before the search come through events that the search writes for itself. The reader of the other events handles them too, so an old version of a text can never replace a new one.

## Notifications

`notify` keeps one row for each person and each thing that happened to them. The row has the kind of the news, the references of the things, and the person who did it. It has no title and no text. The page asks the features for the cards of the things with the rights of the reader, and it joins the rows that belong together. A thing that the reader cannot open has no card, so its row is not shown.

A chat is different, because a person often reads a message at the moment when it comes. So `full` asks the chat if the person read it already, and the push message waits for the next run of the job. When a person reads a topic, the chat calls the function `Read` of its options in the same transaction, and `full` gives this to `Passed` of `notify`.

`notify` does not know the other features. `full` gives it a list of events and a function that says whom an event is for. Each piece of news has a name, and a unique index lets a person get it one time. So an event that comes two times, or an edit of a text, makes no second line.

A row also says if it waits for the digest or for a letter at once. A job looks each two minutes for the people whose letter is due, and it makes one letter from all rows of a person. The rows change after the mail queue took the letter. When a person saw a row on the page, it does not wait any more.

A push message goes out when the event comes, or after the quiet hours from a job. The code first takes the mark off the row in the database and then sends, so nothing goes out two times. A message that is lost is still on the page. A device belongs to a session of the person, so it gets nothing after a sign-out.

The package `webpush` speaks with the push services of the browsers, and it needs only the standard library. It has the encryption of RFC 8291 and the signature of RFC 8292. The address of a device comes from a browser, so a person could write an address inside the network of the server there. For this reason the package has a list of the push services of Google, Mozilla, Apple and Microsoft, and sends to no other host. The client also connects only to public addresses on port 443, follows no redirect and gives nobody the answer. `webpush/pushtest` keeps the messages for a test.

The script that shows a message, the service worker, has the address `/notifications/worker.js`. It works only for the pages below `/notifications/` and does not touch the other requests of the site. The site also has a file `/app.webmanifest`, so that a phone can put it on the home screen.

[notifications.md](notifications.md) has the rules that a person sees.

## Groups

`group` has the groups, their members, roles and invites, and no texts. A group is a space of the package `access`: the id of the group is the id of the space. A feature gives a text the audience of this space, and then only the members can read it. The feature does not have to know what a group is.

`full` gives `account` a function that returns the groups of a person. `account` calls it for each request and puts the result into the viewer, so a change of the members has an effect on the next request. The open stream of the person ends in the same transaction as the membership, and the browser comes back with the rights of that moment.

The rights are bits in one number. A member has the rights of all members and the rights of each of their roles. `Explain` returns each right with the place where it comes from, and the pages show only the rights that already do something, see `Used`. `group` writes the events `group.made`, `group.joined`, `group.left`, `group.role`, `group.deleted` and some more, so that other features can follow. A feature with texts in a group deletes them after `group.deleted`.

A group can have channels. `group` keeps their names, their order and who can do what in them, and no texts. A feature with texts in channels gives its kinds of channel to `Options.Kinds`, each with the rights that have an effect there. A program without a kind has no channels, and the API has no routes for them.

A rule of a channel allows or denies some rights for everybody, for one role or for one person. `Effective` works out the rights of a person from the rights in the group and the rules. It goes from the general to the special: everybody, then the roles, then the person. When two roles of a person disagree, the one that allows wins. A person who cannot see the channel has no other right in it. `ExplainIn` returns the same result with the reason for each right, and a fuzz test compares the two.

A channel is closed when a rule denies the right to see it. It then has its own space with the id of the channel, and each viewer has the spaces of the closed channels that they can see. All other channels use the space of the group. When a channel becomes closed or open, `Options.Shift` gets the new audience in the same transaction, and the feature moves its texts there. `Can` answers for a group and for a channel, so a feature needs only the interface `access.Rules`.

[groups.md](groups.md) has the rules that a person sees.

## Chat

`chat` has the messages in channels. A space of the chat is a channel, but the package does not know groups: `Options.Place` says for each viewer who can read the space, what the viewer can do there and when the viewer came. `full` makes this function from `group.Service.Channel`, and gives the kind `chat` to the groups.

A message is always in one topic. There is one topic for each name, for each thing of the library and for each day (in UTC) in a channel, so two people who write "Exercise 4" at the same moment write in the same topic. The database has the audience one time for each channel and not in each message. When a channel becomes closed or open, one row changes, and a transaction that sends a message compares this row with what the viewer saw before.

A client can send a nonce with a message. When the answer is lost and the client sends the message again, it gets the message that is already there. The table of the unread messages has one row for each person and topic, with the last message that the person read. The service counts to 99 and then stops, so the work stays small in a big channel.

Each message writes the event `message.created` and sends a signal to the open pages of the channel. The signal has only the ids. A page asks for the message with the rights of its reader, so a signal shows no text to a person who cannot read it.

The pages are in `chat/chatweb`, and they work without the script. With the script, an open topic asks for the messages after the last one that it has. Two messages can get their ids in one order and arrive in the other, so each answer also has the messages of the last ten seconds, and the script puts each one at its place. The page tells the server that the messages are read only when the reader is at the end of them.

An edit, a delete, a move and a new state of a topic send the signal `chat.change`. For one message the page asks for this message again. For a topic it asks for the whole page again and keeps the text in the form. A page that was hidden or had no network does the same, because it can have missed a signal.

An open page tells the server every 40 seconds that its reader is there, and at most every 4 seconds that the reader writes. The answer has the names of the others. A hidden page says nothing. The signal `chat.writes` has only the ids of the topic and of the person, and the page takes the name from the last answer. The server leaves out the people whom the reader does not want to see, so the page has no name for them and shows nothing. `Options.Crowd` gives the number of members, and a group with more than 200 does not have all this. The table `chat_away` has the people who do not want to be shown. A program cannot ask who is there, because a token cannot use the stream.

A move changes the topic of the messages, and their ids stay. The place of a person in a topic is one number, so before a move the service sets it before the first message that the person did not read in the two topics. Some messages that the person did read can be new again, but no message is lost. A topic without messages keeps the id of the topic that got them, and its address leads there.

A webhook is a row of `chat_hook`, and its messages have the id of this row as their author. When `chat` looks up the authors of messages, an id that is no person can be a webhook, and it gets the name of the webhook and the mark of a bot. The secret is a link of the package `access`, so the database has only its hash. A message of a webhook goes through the same function as the message of a person, and the audience comes from the row of the channel at this moment, because the program has no rights of its own.

When a group or a channel is deleted, nobody can read its texts from this moment. A reader of the event `chat.gone` then deletes them in steps of 1000 messages. When a person deletes their account, their messages go away. A message that somebody else answered leaves an empty place, so the answer still makes sense.

## Conversations between people

`direct` says who is in a conversation, who can write first, and which first message waits as a request. [messages.md](messages.md) has the rules that a person sees. The package has no messages. A conversation is a space with its own id, and `full` shows this space to the chat as a place with one topic. So a message in a conversation has the same code as a message in a channel.

The two packages do not know each other. The chat calls its options `Sent`, `Read` and `Deleted` in the transaction of the change, and `full` gives them to `direct`. A row of `direct_space` has the newest message of the conversation, so the list of a person and its number need no look into the table of the messages. `Sent` can also stop a message: it looks again if somebody accepted the conversation, in the transaction that writes the message. So two messages at the same moment cannot both go through before the answer.

The sorted ids of the people are a unique text in the database, so two people who write to each other at the same moment get one conversation. Each person has their own state in it: in, asked or refused. A sender sees that a person is not in, and the state `refused` never leaves the service for them.

Each person also has the id of the moment from which on they see messages. "Delete for me" only moves this id. When nobody can see a message any more, the event `chat.gone` deletes all of them, as for a channel.

## Library

`library` holds the content of the subjects: sections, theorems, exercises, figures and concepts. The content comes from a pack, and [pack.md](pack.md) has its format. The package `library/pack` reads and checks one, and it needs no database.

`library.Service.Add` makes the pages when it installs a pack. It makes MathML from the formulas, so a request only reads finished HTML. The table `library_data` keeps each file under the hash of its content, so two editions share all that did not change. The tables of names and concepts are in memory, and each process loads them again when the edition changes.

A text of a person never points to a page. It points to a name, as `stmt:math/thm:rank-nullity`, and `library.Service.Find` gives the page in the current edition. The links between two sections work in the same way. So a new edition can move or rename a theorem, and no saved text needs a change. When a name is gone, `Find` still knows its title and the last edition that had it.

The package `library/libraryweb` has the reader. The address of a section is its path in the pack, as `/math/A1/02-systems/03-row-reduction`, and a theorem is a place in it, as `#thm:rank-nullity`. `/ref/` and a name lead to the current address, also for an old name. A name that is gone gives a page that says which edition had it last. The text of a section never has a solution in it. `library` leaves a mark at each item, and the reader puts links to the page of the item there. The script takes the part from that page and opens it below the item, and without a script the link opens the page. The page of a concept takes the definition from the text: `library.Definition` returns the block or the paragraph that has the term in bold letters. Each subject in `library.Options.Subjects` has its own routes, so a subject cannot take the address of a person. A page for a visitor has an `ETag`, and a browser that has the same page gets only the answer 304.

The page of all books shows first what a person can read now. `library.Edition.Outside` gives the concepts that a book needs from other books, and a book is ready when the person met 9 of 10 of them. `library.Service.Minutes` says how long each section takes, from its words and formulas. `libraryweb` does not know what a person knows: `full` gives it the options `Learner` and `Tiles` from `progress`.

The package `library/graph` has the order of the concepts, and it works without the rest of learn3. It says what a concept needs and what it opens, directly or in total, and which concepts a person can start with. `Way` gives everything that a person has to learn for a goal, in an order that has each concept after all that it needs. The graph is in memory, so a question costs no query.

The same package finds the places for a map. `Lay` puts each concept in a layer below all that it needs, and then it changes the order in the layers to get fewer crossings. A layer that is too wide takes more rows, so a map never has to scroll to the side. `Ways` leads each line through the gaps between the concepts, never behind one. `Direct` leaves out a line when the picture has a longer way between the same two concepts. `library/libraryweb` writes the result as SVG with a link on each concept, two times: for a wide window and for a phone. The style sheet shows one of them.

The change of the edition is one small transaction at the end. An install that stops before it leaves only rows that nobody reads, and the next install removes them.

## Moderation

Everybody with an account can report a post or a person that they can see. All open reports about one thing are one case in the queue of the moderators. The case keeps the text of the first report, so a later change of the author does not hide what was there.

`moderate` knows a thing only by its reference. A feature joins with three functions: `Copy` gives the text, `Hide` takes the thing away from other people, and `Remove` deletes it. `full` gives the posts and the accounts to it. A new feature with texts needs only these three functions, and then its things have reports too.

A message of a chat joins in the same way. The feature `chat` hides a message with a time in its row and keeps the text, so its place in the topic stays. A message is never public, so `full` names its kind in `Options.Closed`, and the filter below does not ask for it.

A moderator has no right to read private things. The report opens one thing for the moderators, and the first look of each moderator is a line in the record. A moderator never sees a case about themselves.

The person gets the reason of each action, but not the name of the moderator. The person can ask for another look one time for each action. If there is another moderator, the one who took the action cannot answer.

A hidden post has the level "private", and the table `post_hidden` keeps the audience that it had. So every filter that works for a private thing works for a hidden one, and the other features hear of it by an event of an edit.

A filter reads each new public text and each edit, by the events of the features. It looks for two things: a link to a site on the list of the moderators, and a text that is there three times in one day. Spaces and capital letters do not make a text different, and a short text without a link does not count. What the filter finds is a report in the queue, and other people still see the text until a moderator decides. When a moderator finds nothing wrong, the filter does not bring the same thing back. It does not read texts that are not public, and it does not read the texts of moderators. It keeps a hash of each text for one day, and not the text.

No method changes a line of the record. A job deletes a case one year after its end. The totals of each quarter stay, and they name nobody.

## Limits

There are three limits, and each one stops a different thing:

- **Requests.** Each person, or each address without an account, can send 300 requests in a minute. A route can cost more than one. `httpx` checks this before the handler.
- **Actions.** A person can write 10 posts, react 60 times and follow 20 people in a minute. The service checks this, so the pages and the API have the same limit. An action that other people notice needs such a limit, and `pace.Limiter` has the code for it.
- **New accounts.** A new person can write 5 posts and 20 replies in a day. This ends when the account is 3 days old and 3 posts stayed up for one day. A post that a moderator hid does not count. Moderators have no such limit.

The first two are in memory. A new start of the program forgets them, and this costs no write. The third one counts the posts in the table.

An error of the kind `TooMany` can have the time to wait, and then the answer has the header `Retry-After`.

## Sign-in

A person signs in with a password, with a passkey or with a link by mail, and all of them end in the same kind of session. A passkey is a key pair on the device of the person. `account` keeps only the public half, so a copy of the database lets nobody in.

A passkey belongs to the address of the site, which is `account.Options.URL`. The browser and the server both compare it, so a false site gets nothing. The server gives a random challenge that works one time and for five minutes. It is in the database, so the answer can come to another server of the same site. The device must ask for a finger, a face or a PIN.

To add a passkey a person writes the password again, because somebody who found an open browser must not make a second way in. The script of the page only carries JSON between the browser and the server, and all errors come from the server. `account/keytest` is a device for the tests of your own pages.

A link by mail is for a new device and for a lost password. The database has only a hash of its code. The page of a link asks the person before it does something, because some mail servers open each link of a letter. The site gives the same answer for an address that it does not know, so nobody can find out who has an account. One address gets at most 3 letters in an hour. An account has an address only after the person opened the link in the letter to it.

The package `mail` has the interface `Sender` with one method. `mail.SMTP` speaks with a mail server, and `mail.Queue` lets a request go on while a letter waits. The queue is in memory, because a link is too old after 15 minutes and the person can ask for a new one. `mail/mailtest` keeps the letters for a test.

## HTTP

`httpx` has the routes. A JSON route has a Go type for the request and one for the answer, and the OpenAPI document comes from these types.

```go
m.JSON[SaveReq, Note]("PATCH /api/v1/notes/{id}", h.save, httpx.Scope("notes:write"))
```

The defaults are strict, so a mistake closes a route and does not open it:

- Each answer has the header `Cache-Control: private, no-store`, because most answers are for one person. A route with an answer for everybody sets another value.
- A route that changes something needs an account. `httpx.Open` is for the few that do not, as the sign-in.
- An API token can use only the routes that name a scope, and only with that scope.
- A request from another site cannot change anything.
- A body has a limit of 1 MB, and an unknown field is an error.

A route with `httpx.Once` makes something. When a program does not get the answer, it can send the same request again with the same `Idempotency-Key`, and nothing is made two times. The package `once` keeps the answer for 24 hours. After an error the same key can try again.

An error has the form of RFC 9457. A service returns a kind of error from `errs`, and `httpx` gives it a status. The text of an internal fault goes to the log and not to the client. The log has the route and the id of a request, and it does not have the query, because a query can have words of a person in it.
