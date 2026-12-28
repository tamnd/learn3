# The search

The page `/search` has one box. It finds the books, your notes, the posts, the articles and the questions. This page says what it finds, who sees it, and why one result is above another. The numbers are choices, and we want to look at them again when many people use learn3.

## What you can write

| You write | You find |
| --- | --- |
| `rank of a matrix` | Texts with these words. Small words as "of" and "a" do not count when there are other words |
| `matrices` | Also texts with "matrix". The search knows the usual plurals of English |
| `hang cua ma tran` | Also "hạng của ma trận". You can leave out all accents |
| `hạng` | Texts with "hạng" come before texts with "hàng" |
| `"vector space"` | The words in quotes, one after the other |
| `\ker T` | Texts with a formula that has these names. The search looks at the names in a formula, not at its form |
| `exr:rank`, `#topology`, `@kim` | The exercise with this label, the tag, the person |

When no text has all words, the search shows the texts with all words but one, and then the texts with some of them. The page says so.

## The parts of the results

1. Names: volumes, concepts, a label, a tag or a person.
2. In the books: sections, theorems, definitions, exercises and all other things with a label. You find a text in each language that the book has.
3. Your texts: your notes, posts, articles, questions and answers.
4. From other people: what they wrote for everybody or for a group that you are in.

Each part shows five results first. Press "Show more" to see only this part, with at most ten pages.

## Who sees what

You find only what you can open. The question to the index already has this rule, so no number and no line of a result can tell you about a text that you cannot read. Nobody else finds your private notes, also not a moderator. A note with a link does not become a result for other people, because only the people with the link can read it. You do not find the texts of a person whom you muted or blocked.

These texts are not in the search:

- The solutions and the hints of the books, and answers that are a solution. Each of them is on the page of its exercise.
- Proofs and their checks, and what a person tried before a question.
- The draft of an article, until its author publishes it.

The log of the server does not have your words.

## The order

The first result is the text with the most points. A text gets points for each word of the question:

- A word that few of the results have says more than a word that nearly all of them have.
- A word in the title counts as six words in the text.
- A word that comes again gives less each time, and a long text gives less than a short one.
- A word with other accents than yours gives half.

More points come when the words stand together, when the title is exactly your question, and when the text has a title. A text in another language than the one of the page gets 90 percent. The number of reactions or followers does not change the order.

When a word is in very many texts, the search looks at some hundreds of them: first at the ones with the word in the title, then at the newest ones, and in the books at the ones from the start. Add a word to the question to find an old text.

A test in the code has 50 texts and 100 questions in English and Vietnamese, each with the result that must be the first one. When you find a bad order on your site, [open an issue](https://github.com/tamnd/learn3/issues) with the question and the result that you expected.

## For a program

`GET /api/v1/search?q=rank` gives the same results. With `in=books`, `in=yours` or `in=others` it gives one part, and `page=2` gives the next results of that part. An API token needs the scope `search:read`. The answer has parts of private notes, so give this scope only to a program that can read them.

## For the person who runs the server

The index is in the database of learn3, so there is no other server to run. A new text is in the index some moments after a person saves it. After an update from a version without the search, and after a new pack, a job of the server fills the index. This job starts each minute, and people can use the site at the same time. The results from the old edition of a book stay until the new one is ready. While the first edition goes into the index, the page says that the books are not in the results yet.

`learn3 reindex` empties the index, and then the server fills it again. You need it only when the index is wrong. [Measurements](measurements.md#search) shows how long this takes and how large the index is.
