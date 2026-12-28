# Questions, comments, talks and reports of errors

A question stays where other people can find it again. An article, a shared note and a prompt in a book have a place for comments. A reader can report an error in a book. This page has the rules for all of them. The numbers are choices, and we want to look at them again when many people use learn3.

## Where a question is

Each section, theorem, exercise and concept has a part "Questions" with the button "Ask a question". The question keeps the name of that thing, so it stays there after the book changes its numbers. A question can also stand alone. The page `/questions` has all of them, with a list for the ones without a marked answer and a list for yours.

Everybody can read a question and its answers, also without an account.

## Asking

A question has one line that says what you ask. More text is optional, and there is a field for what you tried. When you worked on the exercise before, a button puts your solution into that field. The form shows the questions that are already there about the same thing.

Nobody can close a question because it is too simple or because it is there two times. A person who helps can give the link of the other question as an answer.

## The order of the answers

1. The answer that the asker marked.
2. Hints.
3. Answers with no hint and no solution.
4. Solutions.

In each group the answer that helped more people comes first, and then the older one. The number is the count of the reaction "This helped me". Other reactions do not change the order.

A solution to an exercise is closed until you open it. It is open at once when you finished the exercise or when you wrote it. The replies to a solution are closed together with it.

An answer has replies in one list. A reply to a reply is in the same list and starts with the name of the person.

## Comments and talks

An article has comments below its text, and so has a note that somebody shares with a link. The oldest comment is the first one, and nothing changes this order. Each comment has replies in one list, as an answer has.

A chapter ends with some prompts to talk about. Each prompt has a link to its own page with the talk. The number in the link is the count of the comments and replies. The page `/questions/talks` has all talks, and the one with the newest comment is the first.

You can read the comments when you can read the thing that they are about:

- Everybody can read the comments under an article and the talk about a prompt.
- Only the author and the people who have a link can read the comments under a shared note. All links of one note show the same comments. The author reads them on the page where they make the links. There are no reactions and no reports there, because the moderators cannot open the note.

The author of an article or a note can close the comments. Then nobody can write a new one, and the ones that are there stay. The author can open them again, and can delete each comment under their text.

When an article becomes a draft again, or when a note has no link any more, other people cannot open the comments. They come back together with the article or the link. You find your comments in the export of your data in both cases.

A talk belongs to the place of the prompt in the list. When a new edition of a book puts another prompt in that place, the old comments are below the new prompt.

## Errors in the books

When you find an error in a book, select the words and press "Report an error". The page of each section, theorem and exercise has the same link at its end. The form shows the reports about the same text that still wait, so you can add a comment there instead of a second report. You need an account to report an error. Everybody can read the reports, and the page `/questions/errors` has the ones that wait.

A report keeps the edition of the book, the language, the words that you selected and your text. It has one of four states:

| State | What it means |
| --- | --- |
| new | No editor looked at it yet |
| accepted | The text is wrong, and it is not corrected yet |
| corrected | The current edition has the right text |
| no error | The text of the book is right |

A person with the role "editor" changes the state. Moderators and owners can do it too. An editor also has a link that opens the form for a new issue in the repository of the book on GitHub. The form gets the label, the path of the section, the edition, the language, the words and the text of the report. It does not get the name of the reporter. learn3 sends nothing to the repository, and the editor sends the form on GitHub. After that, the editor puts the address of the issue into the report. The link is there only when the pack says that its source is on GitHub.

learn3 compares the text with each new edition, at most one hour after the edition is installed. When the text changed, the report asks if it is right now. The reporter and the editors can answer. After "Yes", the report is corrected. After "No", it waits for the next change. Changed numbers of theorems, sections and formulas do not count as a change. When you selected words in a section outside a theorem or an exercise, only a change of these words counts.

A report about an exercise can give the solution away. So its text and its comments are closed until you open them, in the same way as a solution. The lists show only the name of the exercise.

A program uses `POST /api/v1/errors` and `GET /api/v1/threads?errors=true`. An API token cannot change the state of a report, also when its person is an editor.

## Changing and deleting

You can change your question and your answers. Each old text stays in a history that everybody can read. When you changed the text on another device in the meantime, learn3 shows both texts and saves nothing before you decide.

You can delete them too, and then the history goes away as well. The answers of other people stay after you delete a question, because they belong to those people. The page then says that the question was deleted. A deleted answer leaves an empty place only when it has replies.

The export of your data has all your questions, answers and their old texts. When you delete your account, they go away in the same way.

## Limits

| What | Limit |
| --- | --- |
| The line of a question | 160 characters |
| The text of a question, what you tried, and an answer | 10000 characters each |
| A reply | 2000 characters |
| Answers to one question | 500 |
| A comment | 10000 characters |
| Comments in one place | 5000 |
| Replies to one answer or one comment | 200 |
| Words that you select for a report | 1000 characters |
| The text of a report | 10000 characters |
| Questions and reports of a new person in one day | 5 |
| Answers, comments and replies of a new person in one day | 20 |

A person is new for three days, and until three of their texts stayed up for one day.
