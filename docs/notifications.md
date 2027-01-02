# Notifications

The page `/notifications` tells you what other people did that has to do with you. The bell shows the number of new things. learn3 itself sends you only what you asked for: a [reminder to learn](#a-reminder-to-learn) and a [letter about your week](#a-letter-about-your-week) come only when you switch them on, and nothing says that you were not here for three days.

## What you hear of

| Topic | You hear of it when | On the page | By mail | Push |
| --- | --- | --- | --- | --- |
| Replies and mentions | Somebody answers your question, replies to you, comments on your text, quotes your post, or writes your name as `@kim`, also in a chat | Yes | In the digest | Yes |
| Messages | Somebody writes to you, or wants to write to you, outside of a group, or sends you something to learn | Yes | In the digest | Yes |
| Proofs and reports | Somebody checks your proof, your readers agree or disagree about it, somebody agrees or disagrees with your check, or an editor sorts your report of an error | Yes | In the digest | Yes |
| Thanks | Somebody says that your text helped, or marks your answer as the solution | Yes | No | No |
| Followers | Somebody follows you, asks to follow you, or accepts you as a follower | Yes | No | No |
| Your groups | Somebody asks to join a group that you look after, accepts you into a group, changes your roles, gives you the group, or deletes a message of yours | Yes | In the digest | No |
| Tags that you follow | Somebody writes for everybody about a tag or a concept that you follow | Yes | In the digest | No |
| A question for you | There is an open question that you can perhaps answer, at most one a day | No | No | No |
| Decisions of moderators | A moderator decides something about you or about a text of yours | Always | At once | Always |

You can change each topic at `/notifications/settings`, except the decisions of moderators. You can ask for another look at such a decision, so you must hear of it.

The question of the day is one from the list [Questions for you](discussion.md#questions-for-you). Turn it on when you want to help other people. It comes one hour before your quiet hours end, so the digest of that morning has it. A question without any answer comes before the others. You do not get the same question again while its line is in your list, and there is nothing on a day without a new one.

Things that belong together are one line: "Lan, Minh and 2 others answered your question". The new followers of one day are one line. One text gives you one line, also when it is an answer to you and has your name in it. An edit of a text gives a line only to a person whose name is new in it.

When you open the list, all lines in it are seen. When you open the question or the post itself, the lines about it are seen too.

A message in a channel of a group gives you a line only when it answers a message of yours or has your name in it. When you read it in the chat, the line is not new any more. A line about a deleted message of yours says the topic, and it does not say who deleted it. The owner of a group, the co-owners and the people with a role that can accept others hear of a request to join.

All new messages in one [conversation](messages.md) are one line, and it is not new any more when you read them. A person who wants to write to you gives you one line for the request, and it is not new any more when you accept or refuse. A line, a letter and a push notification about a conversation say only who wrote.

The number at the bell of an open page changes a moment after something is new, and also when you see the news in another window.

## Who sees what

A line has no copy of a text. The names and the titles come from the question, the post or the proof at the moment when you open the list, with your rights. So a line goes away when somebody deletes the text, or when you cannot read it any more. You get no lines from a person whom you muted or blocked.

The list keeps the lines of the last 90 days, and at most 1000 of them.

## Follow a tag or a concept

The page of a tag and the page of a concept have the button "Follow". Then you get one line for each day with new texts about it: posts, questions and articles that everybody can read. You can follow a concept with any of its words, in each language of the books. A person can follow 200 tags and concepts. Nobody else sees which ones you follow.

## A reminder to learn

Choose a time at `/notifications/settings`, and learn3 reminds you once a day. The reminder says what is next for you and how long it takes, as "1.2 Two lines, 12 minutes", and it opens this page. It is the first line of the page Today.

- It comes as a push notification to your devices. When you have no device with push notifications, it comes by mail.
- On a day when you learned something already, it does not come. It also does not come when nothing is next for you.
- The quiet hours do not stop it, because you chose the time.
- After three reminders without a visit to the site, it turns itself off. The third one says so.

It is off until you choose a time.

## A letter about your week

Turn it on at `/notifications/settings`. The letter comes on Sunday at 17:00 in your time zone, or when your quiet hours end. It has the number of days on which you learned, the sections that you read, the exercises that you tried, the sentences about what you understood, and what is next. When your groups read a chapter together, it says how far they are, for the members who show their place, and it names nobody. There is no letter for a week without work, and no comparison with other people or other weeks.

The letter has the number of your sentences and not their text, because it goes through the computers of others.

## Mail

You get mail when the site has a mail server and your account has an address. There are two kinds of letters about notifications:

- The digest comes when your quiet hours end, each morning or each Monday. It has only what you did not see on the site, and there is no letter when nothing is new.
- For a topic with "At once", the letter comes some minutes after the thing happened. In your quiet hours it waits until they end.

The quiet hours are from 22:00 to 07:00 until you change them. The browser tells learn3 your time zone when you open the list or the settings.

A letter goes through the computers of others. So it has the names of people as `@kim`, and the title of a question or an exercise, but no text of a post, a message, an answer or a comment. Each letter has a link that stops all letters about notifications. The reminder and the letter about your week have their own links, and each link stops only its own kind. They work without a sign-in, and most mail programs show them as a button.

## Push notifications

A push notification comes to your phone or computer, also when no page of the site is open. Open `/notifications/settings` and press "Turn on for this device". The browser asks if it can show notifications. Then a first message comes, so you see that it works. Do this on each device where you want them.

On an iPhone or iPad, add the site to the home screen first, and open it from there. Safari gives push notifications only to such a site.

- A message says what happened, as "@lan answered your question", with the title of the question, the exercise or the topic. It has no text of a post, a message, an answer or a comment, because other people can see a locked phone. When you press it, the page opens.
- For a message in a channel or a conversation, it comes up to two minutes later, and only when you did not read the message until then.
- In your quiet hours no message comes. When they end, you get what you did not see on the site. When there are more than three things, one message has their number.
- A new message about the same question takes the place of the old one.
- A message waits at most one day for a device that is off.

The settings show all your devices, and you can turn each of them off. When you sign out, the browser gets no more messages. When you sign in again in the same browser within 90 days and open the notifications, they come again. A person can have 20 devices.

The company that made the browser carries the message to the device. The message is encrypted for your browser, so the company cannot read it. It can see that the site sent something to your browser, and when.

## For a program

`GET /api/v1/notifications` gives the list and the number of new things. It does not mark them as seen, `POST /api/v1/notifications/seen` does. `GET` and `PUT /api/v1/notifications/settings` read and change the settings. There, `reminder` is the time of the reminder as `19:00` or an empty text, and `week` switches the letter about your week. `GET /api/v1/notifications/devices` has the browsers that get push notifications, and `DELETE` with the id of a device stops them there. An API token needs the scopes `notify:read` and `notify:write`.

`GET /api/v1/tags/following` gives the tags and concepts that you follow. `POST` and `DELETE` change them, with the scope `tags:write`.

## For the person who runs the server

Push notifications need no account at another company and no key from you. The site makes its own key when somebody opens the settings for the first time, and keeps it in the database. They are there when `url` begins with `https://`, because browsers give them to no other site. The server must reach the push services of the browsers on port 443: `fcm.googleapis.com` for Chrome and the browsers that are built like it, `updates.push.services.mozilla.com` for Firefox, the names below `push.apple.com` for Safari and the names below `notify.windows.com` for Edge on Windows. It sends a message to no other host, so a browser with its own push service cannot get them.

The letters use the same mail server as the sign-in by mail. [Mail](run.md#mail) shows how to set it. The site needs `url` too, because a letter has links.

A job looks each two minutes for letters that are due, and another one looks each five minutes for reminders and letters about a week. When the server was off at the time of a reminder, the reminder still goes out up to two hours later, and the letter about a week up to one day later. When the mail server does not take a letter, the server tries it again for some minutes. A letter that still waits when the server stops is lost, but its lines are on the page. The same is true for a push notification.

After an update from a version without notifications, the server fills the lists from the events that it still has. Lines that are older than three days are already seen, and they are in no letter and no push notification.
