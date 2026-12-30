# Notes

There are three kinds of notes, and all of them are on the page `/notes`. Only you see a note, until you share it.

- **Understood** is one sentence that you write at the end of a section.
- **Marked** is the words that you select in a section, with or without a note of your own.
- **Written** is all other notes, and the pages of days.

The tabs of the page show one kind or one book. The field at the top takes a quick note without a new page. When its first line has only words and at most 80 characters, the line becomes the title.

## Make one text from many sentences

The button "Make a summary" shows your sentences of one book, in the order of the book, or the sentences of one month. Take out what you do not need. You get a note with the title of the section over each sentence, or an article that begins with this note.

Your notes are Markdown, and you can have them as files at any time.

## Take them out and bring them in

The page `/notes/files` has a button that downloads all your notes as one zip file. It has a `.md` file for each note, and the old versions in `versions.json`. The same page brings notes in, from one Markdown file or from a zip file of a folder. An import never changes a note that is there. A file that is equal to a note is left out, so you can import the same folder two times.

## Keep a folder and the site equal

`learn3 note sync` runs on your own computer. Make an API token with `notes:read` and `notes:write` in the settings of your account, and then run:

```sh
export LEARN3_TOKEN=...
learn3 note sync ~/notes/math --site https://learn.example.org
```

The next time, `learn3 note sync ~/notes/math` is enough, because the folder knows its site. You can start with an empty folder or with a folder that has files already. The program of your system for timed tasks can run the command every few minutes. With `--quiet` it says only what needs you.

- You can put the files into other folders and give them other names. A file without the line `title` has its name as the title of the note.
- The sync does not write into a new file of yours. It writes into a file only when the site has something new for it.
- When you changed a note in two places, the changes are joined. When both changed the same lines, the text of the site comes in a second file, as `Rank (server).md`. Put the text that you want in the first file, and delete the second one. Until then, this note waits.
- When you delete a file, its note goes into the bin of the site. When you delete a note, its file goes to `.learn3/bin` in the folder. A change is stronger than a deletion, so a note that changed on the other side comes back.
- When more than half of the notes would be deleted, the sync does nothing and tells you. Use `--yes` when this is right.

The hidden folder `.learn3` has what the last sync saw. It belongs to one computer, so git ignores it. The token is never in the folder.

## The lines at the top

```yaml
---
title: "Rank and nullity"
learn3: "7f3a9c2k1m0p"
created: 2027-03-01T09:12:44.12Z
pinned: true
aliases: ["Rank"]
about: "stmt:math/thm:rank-nullity"
quote: "the dimension of the kernel"
lang: "en"
---
```

All lines are optional. `learn3` is the id of the note. `understood: true` is on a sentence about what you understood in a section, and `about` names the section. `about`, `quote`, `before`, `after` and `lang` say which place in a book the note is about. `aliases` are other names that a link can use. Tags in a line `tags` go to the end of the text of the note, as `#linear`. All other lines belong to your other programs. They stay as they are, and they go to your other computers too.

## Use it in a program

The package [note/notesync](../note/notesync) has the sync, and the package [client](../client) calls the API of a site.
