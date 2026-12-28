# Notifications

The page `/notifications` tells you what other people did that has to do with you. The bell shows the number of new things. learn3 itself has nothing to tell you, so it never says that you were not here for three days.

## What you hear of

| Topic | You hear of it when | On the page | By mail |
| --- | --- | --- | --- |
| Replies and mentions | Somebody answers your question, replies to you, comments on your text, quotes your post, or writes your name as `@kim` | Yes | In the digest |
| Proofs and reports | Somebody checks your proof, your readers agree or disagree about it, somebody agrees or disagrees with your check, or an editor sorts your report of an error | Yes | In the digest |
| Thanks | Somebody says that your text helped, or marks your answer as the solution | Yes | No |
| Followers | Somebody follows you, asks to follow you, or accepts you as a follower | Yes | No |
| Tags that you follow | Somebody writes for everybody about a tag or a concept that you follow | Yes | In the digest |
| Decisions of moderators | A moderator decides something about you or about a text of yours | Always | At once |

You can change each topic at `/notifications/settings`, except the decisions of moderators. You can ask for another look at such a decision, so you must hear of it.

Things that belong together are one line: "Lan, Minh and 2 others answered your question". The new followers of one day are one line. One text gives you one line, also when it is an answer to you and has your name in it. An edit of a text gives a line only to a person whose name is new in it.

When you open the list, all lines in it are seen. When you open the question or the post itself, the lines about it are seen too.

## Who sees what

A line has no copy of a text. The names and the titles come from the question, the post or the proof at the moment when you open the list, with your rights. So a line goes away when somebody deletes the text, or when you cannot read it any more. You get no lines from a person whom you muted or blocked.

The list keeps the lines of the last 90 days, and at most 1000 of them.

## Follow a tag or a concept

The page of a tag and the page of a concept have the button "Follow". Then you get one line for each day with new texts about it: posts, questions and articles that everybody can read. You can follow a concept with any of its words, in each language of the books. A person can follow 200 tags and concepts. Nobody else sees which ones you follow.

## Mail

You get mail when the site has a mail server and your account has an address. There are two kinds of letters:

- The digest comes when your quiet hours end, each morning or each Monday. It has only what you did not see on the site, and there is no letter when nothing is new.
- For a topic with "At once", the letter comes some minutes after the thing happened. In your quiet hours it waits until they end.

The quiet hours are from 22:00 to 07:00 until you change them. The browser tells learn3 your time zone when you open the list or the settings.

A letter goes through the computers of others. So it has the names of people as `@kim`, and the title of a question or an exercise, but no text of a post, an answer or a comment. Each letter has a link that stops all these letters. It works without a sign-in, and most mail programs show it as a button.

## For a program

`GET /api/v1/notifications` gives the list and the number of new things. It does not mark them as seen, `POST /api/v1/notifications/seen` does. `GET` and `PUT /api/v1/notifications/settings` read and change the settings. An API token needs the scopes `notify:read` and `notify:write`.

`GET /api/v1/tags/following` gives the tags and concepts that you follow. `POST` and `DELETE` change them, with the scope `tags:write`.

## For the person who runs the server

The letters use the same mail server as the sign-in by mail. [Mail](run.md#mail) shows how to set it. The site needs `url` too, because a letter has links.

A job looks each two minutes for letters that are due. When the mail server does not take a letter, the server tries it again for some minutes. A letter that still waits when the server stops is lost, but its lines are on the page.

After an update from a version without notifications, the server fills the lists from the events that it still has. Lines that are older than three days are already seen, and they are in no letter.
