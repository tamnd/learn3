# Messages

You can write to a person, or to some people together, outside of all groups. The page `/direct` has your conversations, and the one with the newest message is the first. For the talk in a group, see [groups.md](groups.md).

## Write to a person

Open the page of the person and press "Message". You can also press "New message" on the page `/direct` and write user names into the field "To". A conversation has 2 to 10 people, with you.

The same people have the same conversation. When you write to Lan again next month, you are in the old conversation. A person can start a conversation, but nobody can add another person to it later. Start a new one with all the people.

A message is the same as in a channel: it can have formulas and links to the library, you can answer one message, and you can edit and delete your own messages. A conversation has no topics, so all messages are in one list. New messages come to an open page without a new load.

## Who can write to you

At `/direct/settings` you choose who can write to you without a request:

| Choice | Who |
| --- | --- |
| The people whom you follow | This is the choice at the start |
| The people whom you follow, and the people in your groups | A person who is in at least one group with you |
| Everybody | Each person with an account whom you did not block |

The first message of all other people waits as a request. The page "Requests" shows who wrote it and its first 500 characters, without pictures and links. Then you accept or refuse:

- When you accept, the conversation is in your list, and both of you can write.
- When you refuse, the request goes away. The sender does not hear of it. They see the same words as before your answer: "Did not accept yet". A new conversation that they start does not reach you as a request. When you want to talk later, write to them, and the conversation is open.

A person who sent a request can write no second message until somebody accepts it. They can delete the message and write another one. One person can send requests to at most 20 people in a day.

A change of the setting is for new conversations. It does not close a conversation that you have.

## Stop

- **Block.** A person whom you blocked cannot start a conversation with you, and the two of you cannot write in the conversation that you have. It is not in your lists any more. You find it again when you take the block away. In a conversation of several people, both of you can still write, and you see only an empty place for each message of the other person.
- **Delete for me.** In a conversation of two people, this takes all messages away for you. The other person keeps them. When one of you writes again, the conversation comes back with the new messages only.
- **Leave.** You can leave a conversation of three or more people. You cannot come back, and your messages stay for the others. The same people can start a new conversation.

- **Report.** The button with three dots next to a message has "Report", and so has a request. The moderators of the site then see this one message, and nothing else of the conversation. They can hide or delete it. Nobody else in the conversation hears of the report.

The server deletes the messages of a conversation when nobody can see them any more.

## Who can read the messages

Only the people in a conversation can read it on the site. The search does not have the messages. No letter and no push notification has the text of a message.

The people in a conversation see when you have it open and when you write a message. The server does not store this. The link "Show when I am here and when I write" in the settings of the messages switches it off for all your chats. You then still see the others.

A moderator of the site has no page that opens a conversation. They see a message only when a person in the conversation reports it.

The messages are not encrypted from end to end. The people who run the site can read them in the database and in the backups. Do not write something there that they must not know.

The export of your data has the messages that you wrote, and a list of your conversations with the user names of the people. When you delete your account, your messages go away. When somebody answered one of them, an empty place stays there.

## For a program

The routes for conversations begin with `/api/v1/direct`. `POST /api/v1/direct` with `{"to": ["lan"]}` gives the conversation with these people, and makes it when it is not there. Then use its id in the routes of the chat, as `POST /api/v1/chat/{id}/messages`. [groups.md](groups.md#for-programs) says how to use a `nonce` and a `version`.

A token needs `direct:read` and `direct:write` for the conversations. For the messages it needs also `chat:read` and `chat:write`. A token that has only the scopes of the chat does not see that a conversation is there. The two pairs are separate, so you can give a program the channels of your groups and not your private messages.

## For the person who runs the server

The feature is `direct`, and it needs the feature `chat`. A site can have it without groups, and then the choice with the groups is not there. [run.md](run.md#only-some-features) shows how to leave a feature out. A site for one person has no messages.
