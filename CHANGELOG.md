# Changes

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org). Before 1.0, a minor version can change names in the Go packages.

## Unreleased

### Added

- Your page shows up to four of your pages on other sites. A link has a tick when the other page links back with `rel="me"`, as profiles on Mastodon and GitHub do. With your name on Mastodon, a link to a public text of yours shows this name there. The package `outside`, the options `Outside` of `full` and `Page` of `account`, the fields `links` and `mastodon` of `PATCH /api/v1/account`, `account.Place`, `account.Service.Prove`, `Mastodon` and `Here`, and `ui.Preview.Creator` are new. Run `learn3 migrate` after the update.
- A new post can also go to your account on Bluesky and Mastodon. You connect the account once in the settings, and each post has a switch that is off at first. The text goes out without the parts that are hidden here. The package `crosspost` and its page `crosspost/crosspostweb`, `outside.Client.Ask`, the options `Key` of `full`, `Elsewhere` of `postweb` and `Networks` of `accountweb`, and the field `Crosspost` of `full.Site` are new. The server makes the file `secret.key` in its data folder at the next start. It is not in the backups, so keep a copy of it. If your settings have a list of features, add `crosspost`.
- Another site can show a book, a section, a concept, a theorem, an exercise, a public path or a card in a frame. The sheet for sharing has the text for your own page, and a program for blogs can make the frame from the plain link with oEmbed. `ui.Web.Frame`, the field `Embed` of `ui.Preview`, `shareweb.OEmbed` and the option `Find` of `shareweb` are new.
- You can switch on a reminder to learn. It comes once a day at a time that you choose, and it says what is next and how long it takes. It does not come on a day when you learned already, and it stops after three reminders without a visit. You can also switch on a letter about your week, which comes on Sunday. Both are off until you choose them. The options `Next` and `Week` of `notify`, the fields `reminder` and `week` of the settings in the API, and the second argument of `notify.Service.Stop` are new. Run `learn3 migrate` after the update.
- The list of your groups shows what each group reads and until when, the cover of the book, some of its members, and a dot when something is new. It also shows who learns in a group now, with a button to join. `group.Service.Sights` and `group.Service.Faces` are new.
- The page Today takes the chapter of your group as a next step, and has an area with your groups. On the first day it asks "Do you learn with somebody?". `groupweb.Web.Today`, `roomweb.Web.Now` and the option `Now` of `groupweb` are new.

## 0.9.0 (2027-01-01)

This version is for people who learn together.

A group can read a chapter together. Its page shows the chapter, the last day and the place of each member who shows it, and there is no ranking. The chapter has its own room in the chat, and a message about a section that you did not read yet stays covered. A study room has one clock for all. "Invite people" is one press and gives a link with a picture. You can also read a chapter with one friend, or send a friend something to learn.

The feed, the talks, the questions and the page of a person are new. You can tell what you understood in a section, and that you finished a chapter or a book.

Each page about one thing has a button to share it, in a chat, in a group or on another network. Links have a picture there. You can also make a card about your own learning, and only you choose who gets the link.

An update from 0.8.0 adds new tables and columns. Make a backup and run `learn3 migrate` before you start the server. With `--single` the program does both at the start. If your settings have a list of features, add `share` for the cards and `room` for the study rooms. Set `url` to the address of your site, because the links and the pictures need it.

### Added

- The feed has a new form, and two new kinds of posts. You can tell what you understood in a section, with its cover, and that you finished a chapter or a book, with a square for each section. The form offers the sections that you read today. A sentence about a section that you read later stays closed until you open it.
- Questions and articles are in the feed and in "Near your study", between the posts. A question shows what the person tried. When nobody whom you follow wrote something, the feed shows people who write in public about your books. `discuss.Service.Newest`, and the options `Others` and `Meet` of `postweb`, are new.
- Below a post is a heart for "Well done", which is one touch. A post about a section has the button "To learn".
- The page of a person is new. It shows how many books they learned, how many sections they read and how many sentences they shared, and has the tabs Understood, Shelf, Posts, Articles and Paths. A tab is there only when it has something. At the side are the learned books, and the books that you both read, with how far each of you is.
- You choose who can see your books: only you, your followers or everybody. Before you choose, only you see them. `GET` and `PUT /api/v1/learned/readers`, `want.Service.Shelf`, and the option `Person` of `accountweb` in place of `More` are new.
- The page of a talk and the page of a question are new. The post or the question stands at the top in large text, and the answers are in their own area. The field for an answer stays at the bottom of the window, and it is one line until you use it. The bubble under an answer opens the same page, and the field says who gets your answer. The best answer to a question has a green tick.
- The page of a group is new. A member sees the last messages of all channels, the questions without an answer, the sentences of the members about what they understood, and the next meeting. The channels are tabs above this page and above the page of each channel. The options `News` of `groupweb` and `Around` of `ui`, `chat.Service.Latest` and `post.Service.Understood` are new.
- A group can read a chapter together. Its page begins with the chapter, the last day and a field for each section. You see your own place there, and the other members see it, and the days on which you worked this week, only after you press "Show my place". People are in the order of their names, and there is no ranking. `GET`, `PUT` and `DELETE /api/v1/groups/{id}/goal`, `PUT /api/v1/groups/{id}/place`, and the option `Reading` of `groupweb` are new. Run `learn3 migrate` after the update.
- A member can press "I will come" for a meeting, and the members see who comes. `GET` and `PUT /api/v1/meetings/{id}/people`, `meet.Service.Come` and `Coming`, the right `Come` and the option `Members` of `meet` are new.
- The chapter that a group reads has a room in the chat of the group. A message there can be about one section, and it is covered for a person who did not read this section yet. One press opens it, and each person can switch the cover off for a channel. `GET` and `PUT /api/v1/chat/{id}/cover`, the field `section` of a message, `chat.Service.On`, `Cover` and `Covers`, the option `Known` of `chat`, the options `Chapter` and `Room` of `chatweb` and the option `Room` of `groupweb` are new.
- A link to a book, a section, a concept, an article, a question, a post, a path or a person has a preview on other networks, with a picture that the program draws. The package `poster`, `cover.Look.Draw`, `cover.Look.Ink`, the option `Preview` and the interface `Shower` of `ui` are new. To get the right address into the preview, set `-url`.
- Each page about one thing has a button to share it, at the same place. It opens a sheet with the picture in three shapes, a text that you can change, a button to copy the link, and a QR code. First come a new post, your last conversations and your groups, and then other networks: Threads, X, Bluesky, Facebook, LinkedIn, Mastodon, Telegram, WhatsApp and Reddit. The sheet also works without JavaScript. The owner of a site chooses the networks with the setting `networks`. The packages `share` and `share/shareweb`, the option `Share` of `ui` and `ui.UI.Share` are new.
- A chat and the form for a new message take the text of a message from the address, with `?text=`.
- You can share a card about your own learning with a link: what you understood in a section, a chapter or a book that you finished, or your week. You see the card first, and you can take your name or the numbers away. A person with the link sees the card and nothing else about your learning, also without an account. The page "Your links" in the settings has all cards and turns a link off. `share.Service`, `GET /api/v1/share/links`, `DELETE /api/v1/share/links/{id}`, the option `Own` of `shareweb`, and `poster.Shop` are new.
- The members of a group can learn at the same time in a study room, with one clock for all. The clock goes with them to the pages where they read, go through cards, do exercises or write notes, and in the break they talk on the page of the room. The packages `room`, `room/roomweb` and `room/roomapi`, the feature `room`, the options `Bar` of `ui` and `Study` of `groupweb`, `groupweb.Web.Next`, `chatweb.Web.Corner`, and `Enter`, `Quit` and `Visits` of `live.Hub` are new. If your settings have a list of features, add `room`. Run `learn3 migrate` after the update.
- "Invite people" in a group is one press. It gives a link for 10 people and 7 days, in the sheet with a picture, your own words and a QR code. A person who opens the link sees who invites them and what the group reads, can make an account there, and is then in the group. `group.Service.Own`, the options `Sheet` and `SignUp` of `groupweb`, `Invites` and `Site` of `shareweb`, `Arrive` of `accountweb`, and `shareweb.Web.Invite` are new. `group.Service.Look` returns a `group.Invitation`.
- You can read a chapter with one friend. The page "Read with a friend" makes a study circle for a chapter and a link for one person. The end of a chapter offers it to a person who is in no group.
- You can send a book, a section or another thing to a friend. They see it above their list "To learn", with your name, and add it or say no. It is possible between two people who follow each other, and between members of one group. `GET`, `POST` and `DELETE /api/v1/want/offers`, `want.Service.Send`, `Offers` and `Refuse`, the options `Friends` and `People` of `want`, `account.Service.Mutual` and `group.Service.Mates` are new.
- A chat has a line above the first message of each day, with "Today", "Yesterday" or the day. The topic of a message is a small button before the field, and a person who wants to write to you has their picture in the list.

### Fixed

- "Sign in" on a page brings you back to this page. It led to Today before.

## 0.8.0 (2026-12-31)

All pages are new, and they are made for one person who learns each day.

The page Today shows the next step and a short plan with an end. Learn shows your books, your list and what you learned. A square for each section says if you read it, practised it or know it. At the end of a section you write one sentence about what you understood, and all these sentences are in Notes. Progress shows what is new this week and what you did on each day. A new person chooses a book by its cover, and then has a first step.

The addresses of the books, sections, notes and posts are the same as before. An update from 0.7.0 adds five tables and one column, and the program does this at the start. If your settings have a list of features, add `want` for the list "To learn" and `rhythm` for the days in a week.

### Added

- Each book has a cover that the program draws from its subject and its name.
- The page of a subject shows the books that you can read now, because you met what they need. A person who starts sees the books that need nothing before them. You can also look at one shelf only.
- The page of a book has one small square for each section, and its colour says if you read it, practised it or know it. It also says how long the book and each section take, and one button leads to the section to read next.
- The page Progress is new. It shows three numbers with what is new this week, the book that you read now with a square for each section, the days on which you worked, and a list of what you learned on each day.
- The page Today is new. It shows one next step with the reason for it, how long it takes and a button to continue, and a short list with other steps. Under it is a plan for the day with the cards, a section and two exercises. The plan shows what you did, and it has an end. The page also shows your days of this week and the concepts that are new to you.
- A session with cards is new. It fills the page and shows how many cards are left. The four buttons say when the card comes back. At the end you see how many cards you knew, which concepts are new to you, and the next line of your plan for today.
- The page "Exercises" has a button that gives you an exercise for what you read. The lists on this page show the first words of each exercise. After an exercise you see which concepts are new to you or which ones to look at again, and a button gives the next one. `practiceweb.Options` has the functions `Next`, `Starts` and `Changed`, and `library.Service.Exercises` is new.
- Keys open the main pages: `g` and then `t`, `l`, `n`, `p` or `o`. `n` begins a note, `/` opens the search, `j` and `k` go through the posts, and `?` shows all keys. A person can switch them off. `ui.Link` has the new field `Key`.
- The first page for a person without an account is new. It shows a section to read now, what a person does here, and the first books.
- Empty pages say what comes there, and have a button for the next thing to do.
- The first day is new. A new person chooses a book by its cover, ticks the chapters that they can explain already, and says on how many days in a week they want to learn. Then the page Today has their first step. The page is at `/start`. `progress.Service.SayAll` is new, and a concept has the field `only_said` when only the words of the person show it.
- The page Learn is new. It shows the books that you read now, your paths, a list of what you want to learn in your own order, and the books that you learned. The list takes a book, a section, a concept, an exercise, or your own words with an address of the web. Each thing says if you are ready for it, or which book comes first. The new feature `want` does this, and it has an API.
- The pages of a book, a section, a concept and an exercise have the button "To learn". A book leaves the list when you begin it. When you read a book to the end and practised half of its concepts, its page asks if you learned it.
- The end of a section is new. It shows how far you are in the chapter, asks what you understood in one sentence, asks which concepts you can explain, and offers cards, an exercise and the next section. The sentence is a note that only you see, and it is at the top of the section when you come back. At the end of a chapter you see all sentences that you wrote in it.
- A section has a bar with the way back to the book, the minutes that are left and a button to share the page. It goes away when you scroll down.
- The page Notes is new. It shows your notes as sheets with the book and the section that they are from, and has a tab for each kind and for each book. A field at the top saves a quick note, and "Undo" takes it back. The API can list the notes of one kind.
- Your sentences about what you understood can become one text. You choose a book or a month, take out what you do not need, and get a note or an article.
- The page of a note says who can see it, and shows the book that it is about. A click in the text begins to write at that place. A marked text can become a question with one button.
- When you select words in a section, you can mark them with one touch, write a note, make a card of a definition or a theorem, or ask a question that begins with these words.
- You can choose on how many days in a week you want to work, and make a pause that does not break your weeks in a row. The new feature `rhythm` does this. A site with a list of features in its settings gets it when you add `rhythm` to the list.
- The account has a time zone. The browser gives it once, and a person can change it in the settings.

### Changed

- A book that you did not begin opens at the first chapter with a concept that you do not know.
- A section counts as read when you reach its end and the page was open for a quarter of its minutes. The button does the same, and "Undo" takes it back.
- `review.Service.Plan` takes the time when a person asked for more cards, and says how many cards are done and how many were right. `review.Service.Ahead` is new. The API has the numbers `done` and `right` in the plan of the cards.
- The day of the cards follows the time zone of the account. The time zone in the settings of the cards counts only when the account has none.
- The concepts that you know are now on the page `/progress/concepts`.
- The count of the sections of a book has only the sections with a number. The introduction of a chapter, the exercises and the notes do not count, so a person can finish a book by reading it.
- The site has a new frame. The main bar has five areas: Today, Learn, Notes, People and Progress. Search, messages and notifications are at the top right. The button "New" starts a note, a post, a question, an article, a path or a group.
- The site has a new style. The page is light grey, the content is on white areas, and words are larger. The dark theme has the same rules.
- On a phone, the main bar has the same five areas, and the pages where people write have the button "New" above it.

### Fixed

- On a phone, a wide formula in a line is no longer cut. The part with it moves to the side.
- In the dark theme that follows the system, the menus have the right background.
- A tap right after a page opens now works. Before, the browser did not see taps while the old page faded out.
- On a phone, the bar at the bottom no longer covers the field or the button that has the focus.

## 0.7.0 (2026-12-29)

A study circle or a class has a place to work: groups with channels for a chat, a forum, a plan, a shelf and news, and meetings with a calendar file.

This version also has the guides to install learn3 on a server and to use one feature in your own Go program. Pages are faster with Postgres. A test killed the server again and again for 8 hours while people wrote, and no text was lost.

When a person deletes their account, the server now also deletes them again after you restore an older backup. A list with the ids of deleted accounts, `erased.txt`, is next to the backups for this. Each answer now tells caches when it is for one person only. Before, the answers of the API did not say it, so use this version if you have a cache in front of your site. The page `docs/security.md` is new. It tells a reviewer what the program protects and where to look.

An update from 0.6.7 has no new tables. If you have a program that uses the API, look at the lists of a group: they take `before` now and not `page`.

### Added

- The guide `docs/start.md` installs a site on a server in 15 minutes, with HTTPS, a backup and an update.
- The guide `docs/library.md` puts one feature into your own Go program with your own accounts. The program `examples/notes` shows it with the notes.
- The page `docs/versions.md` says which names of the Go packages, of the API and of the program stay the same from version 1.0. Lists of these names are in the repository, and a test compares them with the code.
- `db.DB.Share` gives a context whose reads use one transaction. With `httpx.Options.Share`, a `Mux` uses it for each `GET` request, and an app does this by itself.
- Each operation in the OpenAPI document has a name, as `get_posts_id_talk`. A program that writes a client from the document uses it.
- The server keeps a list of the deleted accounts in `erased.txt`, in the data folder and next to the backups. After you restore an older backup, it deletes these people again when it starts.
- The page `docs/security.md` is for a person who reviews the program. It says what the program protects, where to look, and what stays after a person leaves.

### Changed

- All parts of a page now read in one transaction, and the same question goes to the database one time. A topic of a chat sends 24 queries and not 53.
- The lists of members, requests, removed people and actions of a group take `before` and not `page`, as all other lists of the API.
- In the OpenAPI document, the name of a type begins with its package, as `chat_Message`. Before this, a new type could change the name of an old one.

### Fixed

- The OpenAPI document said that each member of a request is required. The server never asked for this. A time that you can leave out now has its format in the document too.
- A person who uses the keyboard can now scroll a wide formula, a wide table and a long line of code to the side.
- A screen reader now says the name of the person at the button that opens the menu. The list of concepts and the help beside a text have a place among the parts of the page.
- A link in a line of small grey text is now dark and stronger, because the colour alone was hard to see. Small links beside each other are larger, so a finger finds them.
- The page to write a note showed an empty grey box beside the button Done.
- A command that you start in a folder without the right to read it, as with `sudo -u learn3`, now says how to name the settings file.
- The commands in `docs/run.md` to install the service did not work for a user who is not root.
- The answers of the API and some parts of pages did not tell caches that they are for one person. A proxy that keeps answers could give them to another person. The proxy in our guide does not keep answers.
- When a person deletes the account, the names of the chat topics that they started and that have no messages of others go away too. The names of the concepts of their private notes go out of the log of events after one day.

## 0.6.7 (2026-12-29)

A person can report a message in a chat to the moderators of the site.

This version also repairs a fault on Postgres. A chat with many writers could refuse a message with an error of the server. An update is a good idea when your site uses Postgres and has groups. On SQLite, a site with many people is faster than before.

Run `learn3 migrate` after the update, because the table of the messages has a new column.

### Added

- Reports of messages. A person can report a message in a chat, in a conversation, or in a request from a person whom they do not know. The moderators of the site see this one message and can hide or delete it. Run `learn3 migrate` after the update.

### Changed

- A busy site is faster. A request needs fewer connections to the database, and on SQLite the site keeps its prepared statements. When a chat has many messages, the site handles several of them together.
- In the Go package `chat`, the size of a channel is now in `Place.Crowd`, and `Options.Crowd` is gone.

### Fixed

- On Postgres, a busy chat could refuse a message with an error of the server, and all messages waited for each other. Now the signals to the open pages go out after the message is saved, and a write that the database stopped three times runs alone.
- In a very busy chat, an open page could miss a message until the next time it opened, because the message had an older id than one that was already there.
- On Postgres, some changes gave an error of the server when two of them met, where the site had to try again. The database can send an error after the first row of an answer, and learn3 did not read it.

## 0.6.6 (2026-12-29)

A chat shows who else has it open and who writes a message, and a program can write messages to a channel of a group. The page about groups in the folder `docs` tells you how to switch the first off for yourself, and how to make a webhook.

This version also repairs a fault of the versions 0.6.1 to 0.6.5. When some people opened pages of groups at the same moment, the site could stop for everybody until a restart. Update soon if your site has groups.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Who is here and who writes. The top of a chat has the names of the others who have it open now, and below the form you see who writes a message. The server keeps this only in memory. Each person can switch it off for themselves, and a group with more than 200 members does not have it. Run `learn3 migrate` after the update.
- Webhooks that write to a channel. A person who can change the channels of a group makes a secret address for a channel with messages, and a program without an account writes there. The messages have the name of the webhook and the mark "bot". A program uses `/api/v1/chat/{id}/hooks` to list and make them. Run `learn3 migrate` after the update.

### Fixed

- The site could stop for everybody when several people opened pages of groups at the same moment. The page read the group and then asked for its owner over a second connection to the database. When enough requests did this at once, each of them held one connection and waited for another one, and nothing went on. The versions 0.6.1 to 0.6.5 have this fault.

## 0.6.5 (2026-12-29)

A plan with days and meetings for a group. A group can have one path for all of its members, with a day for each step, and meetings beside it that also show in the calendar program of each member. The page about groups in the folder `docs` tells you who can change them.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Channels with a plan. A plan is a path for the whole group with a day for each step, and each member has their own ticks, which only they can see. The page of the plan shows the steps for this week, and the page Today shows the next step in the plans of your groups. A new study circle and a new class have the channel "Plan". A program uses `/api/v1/plans`, and the field `channel` of `/api/v1/paths`. Run `learn3 migrate` after the update.
- Meetings of a group. A person who can change the plan of a group puts meetings beside it, one time or each week, with a place or a link to a call. The page of the plan and the page Today show the next ones, on the clock of the reader. Each meeting has a file for calendars, and each person can make a secret address that shows the meetings of all their groups in their calendar program. A program uses `/api/v1/meetings`, with the new scopes `meetings:read` and `meetings:write`. Run `learn3 migrate` after the update.

## 0.6.4 (2026-12-29)

Three new kinds of channels in a group. A group can have a channel for questions and discussions, a channel for the notes and articles of its members, and a channel for news. The page about groups in the folder `docs` tells you who can read and write in each kind.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Channels with threads. In such a channel the members of a group ask questions and mark the answer that helps them, or start a discussion with comments in the order of time. The person who makes a channel chooses between messages and threads. A new class and a new community have the channel "Questions". People who look after the group can delete texts, and can close a thread and open it again. A program uses the parameter `channel` of `/api/v1/threads`. Run `learn3 migrate` after the update.
- Channels with notes and articles. A member puts a note or an article on the shelf of a group, and everybody who can read the channel can read it there. They see the note as it is now and cannot edit it. The members write comments under it. The author can take the note off at any time, and the notes of a person who leaves the group go off its shelves. A new study circle has the channel "Notes". A program uses `/api/v1/shelf`, with the new scopes `shelf:read` and `shelf:write`.
- Channels with news. The people who run a group write posts there, and the posts also come into the feed of each member. A person who makes a channel can choose who writes new posts and who can reply. A new class and a new community have the channel "Announcements". A program uses the parameter `channel` of `/api/v1/posts`. Run `learn3 migrate` after the update.

### Fixed

- On SQLite, the pages of a series, of the comments, of a channel with threads and of a long talk did not use their index, and the program read the whole table for each of them. Now they do, and a test finds such a query.

## 0.6.3 (2026-12-29)

Messages between people, and more for the chat. You can write to one person or to a few people outside of a group, and a first message from a person whom you do not know waits as a request. In a channel you can edit, move and delete messages, and the bell tells you when somebody answers you or writes your name.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Edit, delete and move a message in a channel, with a history of its texts. A topic can get another name, and it can have the mark "Done". Open pages show each change at once.
- Notifications about the chat and about groups. The bell tells you when somebody answers your message or writes your name in a channel, and the line is not new any more when you read the message there. The people who look after a group hear of requests to join, and a member hears of a new role. The settings have the topic "Your groups".
- Messages between two or more people, outside of a group. The page of a person has the button "Message", and the page `/direct` has all your conversations. A first message from a person whom you do not follow waits as a request until you accept it, and you can choose who needs no request. [Messages](https://github.com/tamnd/learn3/blob/main/docs/messages.md) has the rules. A program uses `/api/v1/direct`, with the new scopes `direct:read` and `direct:write`.

## 0.6.2 (2026-12-28)

Chat in groups. Each channel of a group has topics with messages, and new messages come to an open page without a new load. The people who run a group make channels and choose who can see them. You cannot edit or delete a message yet. This comes in one of the next versions.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Chat in groups. The page of a group shows its channels, and each channel has topics with messages. New messages come to an open page without a new load, and a number shows how many messages you did not read. A message can have formulas and links to the library. [Groups](https://github.com/tamnd/learn3/blob/main/docs/groups.md) tells how it works. A program uses `/api/v1/chat`.
- Pages for the channels of a group. The people who run a group make, change, move and delete channels, and choose who can see a channel and what a role or a person can do in it. Each member can see what they can do in a channel and why.

### Fixed

- A long post in a timeline shows its first lines again. Each paragraph was cut after one line.

## 0.6.1 (2026-12-28)

Groups. People who study together can make a study circle, a class or a community, with an owner, roles, rules and invites. The number at the bell now changes on an open page. A group has no place to write yet. The channels are there for programs, and their pages come with the chat in one of the next versions.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- The number at the bell changes on an open page, without a new load. A program that uses the packages can send its own signals to open pages with the package `live`.
- Groups. The page `/groups` has your groups and the ones that you can join, and each person can make a study circle, a class or a community. A group is open, on request or by invite. It has an owner, co-owners, roles and rules, and a person who leaves loses the access at once. [Groups](https://github.com/tamnd/learn3/blob/main/docs/groups.md) has the rules. A program uses `/api/v1/groups`.
- Roles that you can change. The people who run a group make roles, change what a role can do, and set what each member can do. Each member can see what they can do and why. A record shows who changed what.
- Channels of a group in the package `group`, for programs. Each channel has its own rules for everybody, for a role or for a person, and a closed channel has its own space. The site has no pages for channels yet, because they come with the chat.

## 0.6.0 (2026-12-28)

Talk that you can find again. A question about an exercise has its answers in one place, the search finds it, and the page of the exercise shows it. This version adds the last part of that work: a page with the open questions that you can probably answer.

Run `learn3 migrate` after the update, because this version has a new table. If you update from 0.5.0, read also the list of changes of 0.5.1.

### Added

- The page `/questions/near` has the open questions about concepts that you know. The oldest one is the first. You can get one of them a day as a notification, when you turn it on in the settings. A program uses `GET /api/v1/threads` with `near=true`.

## 0.5.1 (2026-12-28)

Talk. People can ask questions in the books, comment on articles and shared notes, report errors, and check the proofs of each other. A search finds all of it, and notifications come on the site, by mail and as push messages.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Questions. Each section, theorem, exercise and concept has the button "Ask a question", and the page `/questions` has all questions. Other people answer with a hint, an answer or a solution, and the asker marks the answer that solved it. A solution to an exercise stays closed until you open it. [Questions and answers](https://github.com/tamnd/learn3/blob/main/docs/discussion.md) has the rules.
- Comments under articles and under notes that somebody shares with a link. The author can close the comments, open them again, and delete each of them. Only the people with a link can see the comments under a note.
- Talks. Each prompt at the end of a chapter has a link to its own page, where people talk about it. The page `/questions/talks` has all of them. A program uses `GET`, `POST` and `PATCH /api/v1/talk` for comments and talks.
- The card of a page as "Exercises" or "Summary" names its chapter.
- Reports of errors in the books. Select the words with the error and press "Report an error", or use the link at the end of the page. An editor sorts the reports at `/questions/errors` and can open a prepared issue for the repository of the book. When a new edition changes the text, the report asks if it is right now. A program uses `/api/v1/errors`.
- The role "editor", for a person who sorts the reports of errors. `learn3 user role` gives it.
- Checks of proofs. After an exercise, press "Ask other people to check it". Other people write remarks on the steps of the proof and say if it is correct, has a gap or has an error. The page `/questions/proofs` has the proofs that wait for a reader. The verdict counts for what you know of a concept, and a check that others agree with counts for its reader. A program uses `/api/v1/proofs`.
- One page for a concept, whatever word you write. `[[determinant]]`, `[[determinants]]` and `[[định thức]]` lead to the same concept, and its page has the posts, the articles and the questions about it. The part "Close to this" has texts about the concepts next to it.
- The editor offers concepts. Write `[[` and the start of a term, in any language of the books, with or without its accents. After a tag with the name of a concept, the editor offers the concept too.
- The page of a tag has the questions with it, and the page `/tags` has the concepts that people wrote about. A program uses `GET /api/v1/tags`, `/api/v1/concepts` and `/api/v1/concepts/find`.
- One box finds the books, your notes, the posts, the articles and the questions. You can leave out accents, put words in quotes, and write a name from a formula as `\ker`. A person finds only what they can open. The solutions of the exercises are not in the results. [The search](https://github.com/tamnd/learn3/blob/main/docs/search.md) has the rules. A program uses `GET /api/v1/search`, and `learn3 reindex` makes the index again.
- Notifications. The bell shows how many new things there are, and the page `/notifications` has the answers, mentions, checks of your proofs, thanks, new followers and decisions of moderators. Things that belong together are one line. With a mail server, a letter each morning has what you did not see on the site, and there is no mail in your quiet hours. Each letter has a link that stops them. [Notifications](https://github.com/tamnd/learn3/blob/main/docs/notifications.md) has the rules. A program uses `/api/v1/notifications`.
- Follow a tag or a concept with the button on its page, and get one line for each day with new texts about it. A program uses `/api/v1/tags/following`.
- Push notifications on a phone or a computer, also when the site is not open. Turn them on for each device at `/notifications/settings`. They have no text of a post, and none comes in your quiet hours. The site needs an address with `https://`, and no account at another company. A program uses `/api/v1/notifications/devices`.
- A phone can put the site on its home screen, with its own icon.

### Fixed

- `learn3 pack` and `learn3 user` work in the folder of a site for one person. They asked for `learn3 migrate`, because that site does not have the tables of all features.
- The preview of a note or an article does not cover the line that you write.
- A reply, a mention or a list between two people who block each other gives the correct answer. Before, the site gave an error.

## 0.5.0 (2026-12-28)

Learn with a goal. Choose what you want to understand, and learn3 makes a path to it from the graph of the concepts. The page Today shows the next step, the cards for now and the open exercises. The timeline "Near your study" has posts about what you study now, and each one says why it is there.

Run `learn3 migrate` after the update, because this version has new tables. The states of the concepts and the times of the cards follow rules that we chose. We did not test yet with many learners how good these rules are. [How learn3 follows your study](https://github.com/tamnd/learn3/blob/main/docs/study.md) has all of them.

### Added

- Paths. Choose a concept, a section or a book, and learn3 puts everything that it needs into an order, without the things that you know. A short check with at most 20 questions makes the path shorter. You can also make a path by hand, change it and share it, and other people can make a copy.
- The page Today is the first page after the sign-in. It has the next step of each path, the cards for now and the exercises that you began. It ends, and it says when nothing waits.
- The feed has the part "Near your study", with public posts and articles about what you study now. Each one says why it is there, and the page has the whole rule. A spoiler with the solution of an exercise is open after you did the exercise.
- [How learn3 follows your study](https://github.com/tamnd/learn3/blob/main/docs/study.md) has the rules for the states of a concept, the cards, the paths and the timeline.

## 0.4.2 (2026-12-28)

Cards. Choose cards from the books and write cards in your notes, and they come back before you forget them. You set the minutes for one day. `learn3 review` shows the same cards in the terminal.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Cards with the schedule FSRS-6. They come from the checks, the definitions and the theorems of a book, and from your notes. You set the minutes for one day. A session goes on when the network is away for a short time, and it works with the keys 1 to 4.
- `learn3 review` shows your cards in the terminal and sends the answers to the site.

## 0.4.1 (2026-12-28)

Work on exercises, and what you know. You can try an exercise, compare your solution with the one of the book and say how it went. learn3 shows which sections you read and what you know of each concept, with the reasons.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Work on the exercises of a book. You write a solution or work on paper, compare it with the solution of the book, and say how it went. A hint comes before the solution. The page `/practice` has the exercises that you began and the ones to look at again. Only you see what you write.
- You can mark a section as read, and a book shows how many of its sections you read. Each concept has one of five states, from new to solid, with the reasons for it. You can remove a reason that is not right. The page `/progress` shows your books and your concepts.

## 0.4.0 (2026-12-28)

Articles, and learn3 for one person. You can write articles with drafts, series, corrections, translations and feeds. `learn3 serve --single` runs the library and your notes on your own computer, with no account and no settings file. `--features` takes only the parts that you want, for example a small blog. This version closes the milestone for writing.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Articles. The package `blog` has drafts, publishing now or at a time that you choose, and an address with your name and the title for each article. An old address leads to the new one. Readers see a change only after you publish it. The page `/articles` shows the articles of all people, and the page of a tag, a concept or a theorem shows the articles about it.
- Series put articles in an order, with links to the one before and the one after. An article can have corrections with their date, translations into other languages, and the address of the first copy on another site.
- Atom and JSON feeds with the full text of the articles: for all articles, for each person, for each series and for each tag.
- A note has the links "Make a post" and "Make an article". They fill the form with the text of the note, and nothing is public before you press the button.
- `learn3 serve --single` is for one person on one computer. It has the library and the notes, with no account and no settings file. It answers only this computer.
- `--features` takes only some parts of learn3, for example `account,blog` for a small blog. The other parts have no pages, no routes and no tables.
- The address of a Postgres database can have the parameter `pool_max_conns`. It is the largest number of connections that learn3 opens.

### Fixed

- The queue of the moderators opens when a report is about an article. Before, one such report gave an error on the whole page.
- A stop of `learn3 serve` in the middle of a transaction is a normal stop now. Before, the command could end with an error.

## 0.3.2 (2026-12-28)

Your notes as files. You can take all notes out as Markdown files and bring files in. The command `learn3 note sync` keeps a folder on your computer and your notes on a site equal, so you can write in the editor that you like.

Run `learn3 migrate` after the update, because this version changes a table.

### Added

- The page `/notes/files` gives all notes as one zip file with a Markdown file for each note, and brings notes in from a file or from a folder in a zip file. An import never changes a note that is there.
- `learn3 note sync` makes a folder on your computer and your notes on a site equal, in both directions. [Notes as files](https://github.com/tamnd/learn3/blob/main/docs/notes.md) has the rules. The packages `client` and `note/notesync` do the same for other programs.

## 0.3.1 (2026-12-28)

Notes. Each person has notes in Markdown with formulas, with links between notes and to the concepts of the books, and with a page for each day. The notes are private. You can share one note with a link, and you can write notes beside the text of a book.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- Notes. The package `note` holds Markdown texts for one person, with links between them, links back, tags, a log for each day and a bin. It keeps the versions of each note. When two devices change one note, it joins the changes, and it says so when both changed the same lines. The API has the routes under `/api/v1/notes`.
- The page `/notes` has your notes, and there is one page for each day, at `/log/` and the date. The editor saves while you write, and it also works without a script. Each note shows the notes that link to it, its old versions, and a preview with formulas and with links to concepts, as `[[rank]]`.
- You can share a note with a link. Each person with the link can read the note, and nobody else. You can give the link a last day, and you can delete it. A moderator can read a note only when it has a link and somebody reported it.
- Notes beside the text. Mark some words in a section and write a note about them, and it shows at that place. When a new edition changes the text, the note looks for its words again. When it does not find them, the note stays on the page and says that the text changed.

### Fixed

- The cards of theorems, concepts and books are in the language of the page, also for a person who chose the language only in the browser. They were in English.

## 0.3.0 (2026-12-28)

The books and the posts come together. A post can be about a theorem, an exercise, a section, a concept or a volume, and it shows a card with the first words. The page of a theorem, an exercise and a concept shows the posts about it. Each volume and each concept has a map. This version closes the milestone for reading.

We installed all 108 volumes of Math 3.0 that have text from one pack, in 1 minute 46 seconds, and compared 200 sections with the public site. [The measurements](https://github.com/tamnd/learn3/blob/main/docs/measurements.md#the-books) have the details. There is no public pack to download yet. Run `learn3 migrate` after the update, and install your pack again to get the new dots in the formulas of the books.

### Added

- Each volume has a map of its concepts, chapter by chapter, at `/math/map/` and its code. Each concept has a map too, with two steps of what it needs and what it opens. The server draws the picture, so it works without a script, and there is one picture for a wide window and one for a phone.
- A post shows the card of the first theorem, exercise, section, concept or volume that its text names, with the title and the place in the book. The page of a theorem, an exercise and a concept has a link that starts a post about it. Nothing in a spoiler gets a card. The card of a theorem, an exercise or a concept has the first words of the statement or the definition too.
- The page of a theorem, an exercise and a concept shows the posts about it, also the posts that use an old name. A program gets them from `GET /api/v1/posts` with the parameter `about`.

### Fixed

- The dots of `\dots` are at the height of the operator after them, as in `x_1 + \dots + x_n`, and on the line before a comma. They were on the line in all places. A post shows the new dots at once. Install a pack again to get them in the books.

## 0.2.1 (2026-12-28)

The library. learn3 can install a pack with books and show them. People read the volumes and sections in English and Vietnamese, open hints and solutions, see the statements in Lean, and look at what a concept needs and opens. No account is necessary for reading.

Run `learn3 migrate` after the update, because this version has new tables. A site has no content until its owner installs a pack with `learn3 pack add`. A public pack of Math 3.0 is not ready yet. [The format of a pack](https://github.com/tamnd/learn3/blob/main/docs/pack.md) is for people who want to make one.

### Added

- `learn3 pack add` installs a pack from a file or from an address, `learn3 pack back` returns to the edition before, and `learn3 pack list` shows the editions. The server can run at the same time.
- The package `library` holds the content of the subjects. It follows an old name of a theorem, a section or a concept to its new name, so a new edition breaks no link.
- The package `library/graph` has the order of the concepts: what each one needs, what it opens, and the way to a goal.
- The reader, at `/library`. It shows the subjects, the volumes and the sections in English and Vietnamese, with formulas, figures and algorithms, and it needs no account. The contents of the chapter stay beside the text, and a change of the language keeps the place. A page works without a script.
- Hints, solutions and answers open below the exercise, and the statement in Lean opens below the theorem. Each theorem and exercise has its own page at `/math/item/` and its label, with these parts and with the things that it uses.
- Each concept has a page at `/math/concepts/` and its name. It shows the definition from the book, what the concept needs, what it opens, and the exercises that train it. A concept that the text names has a link to its page.
- An old address or an old name of a theorem leads to its current place, at `/ref/` and the name.

### Fixed

- The columns of `align`, the lines in an `array`, `\boxed`, `\cancel` and small negative spaces look right on the pages now. The formulas had them as inline styles, and the policy of a page stops these. `doc/mathml` writes classes now, and `mathfont.CSS` has their rules.

## 0.2.0 (2026-12-28)

People and posts. This version closes the first milestone that people can use together. A person gets an account by an invite, a password, a passkey or a link by mail. People follow each other, write posts with formulas, pictures and polls, reply, quote, react, and keep lists and tags. They can block, mute and report, and the staff of the site has a queue for the reports. All pages work without JavaScript, in English and in Vietnamese.

The version is ready for a small group that knows each other. It has no notifications and no search yet. A group of ten people has not used it for a longer time, and [issue #52](https://github.com/tamnd/learn3/issues/52) keeps that test open. Run `learn3 migrate` after the update.

## 0.1.5 (2026-12-28)

The work of the host, and more ways to sign in. One command makes a new site, the server writes a backup each night, and `learn3 doctor` says what is wrong. There is a container image and a unit for systemd. People can sign in with a passkey or with a link by mail, and each person can have a picture.

Run `learn3 migrate` after the update, because this version has new tables. Set `url` to the address of your site to switch the passkeys on, and `smtp` to switch the mail on. [Run the server](https://github.com/tamnd/learn3/blob/main/docs/run.md) has the details.

### Added

- `learn3 init` writes a settings file, makes the tables and adds the first owner.
- The settings file `learn3.toml`. A flag and the environment win over it, and a name that learn3 does not know is an error.
- `learn3 backup` and `learn3 restore`. The server also writes a backup each night, and it keeps 7 days and 4 weeks. `--verify` reads a new backup again and checks the database and each picture.
- `learn3 doctor` looks for problems with the settings, the disk, the database, the events, the jobs, the backups and the server, and says how to correct them.
- `full.Options` has `More` for features of your own.
- `sqlite.Check` reads a complete file and finds damage, `blob.Folder` has `Names`, and `event.Status` has `Since`.
- A container image, `ghcr.io/tamnd/learn3`, for amd64 and arm64, with an attestation. It has no shell, and its user is not root.
- A unit for systemd in the folder `deploy`, with a user of its own and one folder that the server can write.
- The API takes the header `Idempotency-Key` for new posts and lists. The same request with the same key gives the first answer again for 24 hours, so a program can repeat a request after a broken connection. `httpx.Once` does this for your own routes.
- Passkeys. A person adds them in the settings and signs in without a password. The new setting `url` has the address of the site and switches them on. The API has routes at `/api/v1/account/keys` and `/api/v1/account/signin/key`, and `account/keytest` is a device for tests.
- A link by mail to sign in on a new device or to choose a new password. A person adds a mail address in the settings and confirms it with a link. The new settings `smtp` and `sender` switch this on. The package `mail` sends the letters, in English and in Vietnamese, and `mail/mailtest` keeps them for a test.
- Each person can have a picture. The settings page takes a file and keeps the middle of it as a small square, and `PUT /api/v1/account/picture` does the same. A moderator can take the picture away.
- The format of a pack, which is one file with the content of a subject, in [docs/pack.md](docs/pack.md). `learn3 pack check` tests a pack, and the package `library/pack` does the same in a program. A later version installs packs and shows them in the reader.

### Changed

- A wrong value in the environment, as `LEARN3_INSECURE=maybe`, is an error. Before, the server did not say anything.
- `account.Options` has `Pictures` in place of the function `Picture`, and `moderate.People` has the new method `NoPicture`.

## 0.1.4 (2026-12-27)

Tags and the tools to keep order. A tag has its own page, everybody can report a post or a person, and moderators have a queue with a record of each action. New accounts have limits, and a filter finds bad links and repeated texts.

Run `learn3 migrate` after the update, because this version has new tables.

### Added

- `tag`: a page for each tag in a text, as `#topology`, and a page with the tags of the last 30 days. `tag/tagapi` has the route and `tag/tagweb` has the pages. The table of `tag` also has the links to concepts and theorems.
- `post.Service.Found`, a timeline of the posts that another feature found, and `GET /api/v1/tags/{tag}/posts`.
- `doc.Tag` reads a tag from an address or a form.
- `moderate`: reports about posts and persons, a queue for the moderators, and the actions hide, delete, warn, stop new texts for some days, and close the account. Each action has a reason that the person reads, and the person can ask for another look one time. The record of the actions cannot be changed. The page `/moderation` shows the totals of each quarter to everybody. `moderate/moderateapi` has the routes and `moderate/moderateweb` has the pages.
- `post.Options` has `MayWrite` and `Looks`, and `post.Post` has `Hidden`. `post.Service` has `Hide`, `Remove`, `Copy` and `Inspect` for moderators.
- `account.Service` has `Anybody`, `Staff`, `Copy`, `Shut` and `Closed`. A person whose account is closed can write to the moderators from the sign-in page.
- A limit of speed for each person: 10 posts, 60 reactions and 20 follows in a minute. The package `pace` has the limiter, and the answer has the header `Retry-After`.
- Limits for new accounts: 5 posts and 20 replies in a day, for the first 3 days and until 3 posts stayed up for one day. The limits go away by themselves. `post.Options` has `Newcomers` for other numbers.
- A filter in `moderate` that reads each new public text. A link to a site on the list of the moderators, or the same text three times in one day, puts the text in the queue. The filter does not hide or delete a text. The list is on the page `/moderation/sites`, and the totals show how many texts the filter found.
- `doc.Doc.Links` returns the addresses of the links in a text.
- `ui.Link` has `Foot` and `Staff`, and `ui.Options` has `Notice` for a message at the start of each page.

### Changed

- A tag in a text keeps the capital letters of the writer, so `#ReadingLog` is easy to read. It is still the same tag as `#readinglog`.

## 0.1.3 (2026-12-27)

Reactions, polls and lists of people. A reader can say that an answer helped, and a post can ask a question with formulas in the choices.

### Added

- `react`: reactions with an emoji from a small set, and the mark "This helped me" on an answer. `react/reactapi` has the routes and `react/reactweb` has the pages. A site can choose its own set of emoji.
- `ref.Card` has `Author` and `Helps`, and `ui` has `Reactor`, a slot for the reactions in the page of another feature.
- Polls in posts, with 2 to 5 choices and formulas in them. A poll is open for 1 to 7 days. A vote is secret and final, and a person sees the votes after an own vote or at the end.
- `doc.Line`, the profile for a text in one line.
- `list`: lists of people, private or public, each with its own timeline. Others can follow a public list, and a person on it can leave it. `list/listapi` has the routes and `list/listweb` has the pages.
- `post.Service.By`, the timeline of some people, and `GET /api/v1/lists/{id}/posts`.

### Changed

- `postapi.New` takes a `postapi.Options` and not a function, so a site can also give it the lists.

## 0.1.2 (2026-12-27)

Posts with formulas, replies, quotes and pictures. The editor shows how a text will look, and all pages work without JavaScript.

### Added

- `post`: posts, replies, quotes, edits with a history, and the timelines. `access.People` has `Blocks`, and `db` has the token `{{rows ids}}` for a list as a table.
- `post/postapi`: the JSON routes of posts and timelines.
- `post/postweb`: the timelines, a talk with its replies, the forms to write, quote, edit and delete, and the history of a post.
- `ui`: an editor that shows how a text will look, a card for a reference, and short times. `doc/docapi` has the route for the editor.
- `blob`: a store for files, and the pictures of people. The server decodes each picture and writes it again, so the place and the camera do not stay in it. `blob/blobapi` has the routes, and `httpx` has `File`, `Form` and `Body`.
- Pictures in posts, up to four, each with a description for people who cannot see it. The form takes them from a file, from the clipboard and from a drop, and it also works without JavaScript.

### Changed

- An error on an address below `/api/` is always JSON.

## 0.1.1 (2026-12-27)

Accounts and the frame of the pages. A person can sign up by invite, sign in, change a profile, and follow, mute and block others. There are no posts yet.

### Added

- `account`: people, sessions, passwords, invites, API tokens, profiles, and who follows, mutes and blocks whom.
- `account/accountapi`: the JSON routes of accounts, and the check of cookies and tokens.
- `ui`: the frame of all pages, the style, the icons, and the words in English and Vietnamese. `ui/uitest` checks the words.
- `account/accountweb`: the pages to sign up, sign in, see a person and change the settings. All of them work without JavaScript.
- `ui/uitest`: a small browser for tests. It sends the forms of a page and checks the structure that a screen reader needs.
- `full`: all features in one app, as the binary has them.
- `learn3 user`: the command for the first owner, new passwords, roles, and closed accounts. `learn3 serve` has the settings `--name`, `--signup`, `--proxies` and `--insecure`.

## 0.1.0 (2026-12-27)

The base of learn3: the packages that all features use, and a server that can start, make its database and answer over HTTP. It has no feature for users yet.

### Added

- `errs`, `id` and `ref`: the kinds of errors, ids in the order of time, and references to content and to things that people make.
- `db`: the same SQL on SQLite and on Postgres, with typed rows and migrations.
- `access`: who may read a thing, with one filter for all lists, and links that give access to one thing.
- `event`: events that are written with the change, and readers that get each one in order.
- `job`: work on a schedule that a restart does not lose.
- `doc`: the text format, with formulas, references, tags, blocks and spoilers. `docs/format.md` shows it.
- `doc/mathml`: formulas in TeX become MathML on the server.
- `doc/mathml/mathfont`: the font and the style that a page needs for its formulas.
- `httpx`: typed JSON routes, error answers, limits of speed and size, and an OpenAPI document that comes from the routes.
- `archive`: the zip file with the data of one person.
- `learn3`: the app that joins features, with the export and the erasure of the data of a person. `examples/questions` is a small feature that shows all of it.
- `cmd/learn3`: the server, with the commands `serve`, `migrate` and `version`. `docs/run.md` has its settings.
