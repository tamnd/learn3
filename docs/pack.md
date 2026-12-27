# The format of a pack

A pack is one file with the content of one subject in one edition: the text of all sections in all languages, the figures, the exercises with their solutions, the concepts and the lookup tables. learn3 installs a pack and shows it in the reader. A tool on the side of the content writes it, and for Math 3.0 this is `mhb pack` of [math3-agent](https://github.com/tamnd/math3-agent).

This page is the contract between the two sides. `learn3 pack check <file>` tests a file against it. There is a small pack in [library/pack/testdata/small](../library/pack/testdata/small), made by hand, that shows each part.

The code of learn3 has the MIT license. A pack has the license of its text, which `pack.json` names, and the reader shows it on each page.

## The file

A pack is a zip file with a name such as `math-2026.12.27.pack`. For a test, a folder with the same files works in its place.

```
pack.json                                   what this pack is
shelves.json                                the shelves and their volumes
volumes.json                                volumes, chapters and sections
concepts.json                               the concepts and what each one needs
items.json                                  statements, exercises, figures and equations
notation.json                               the symbols, optional
lean.json                                   the Lean statements, optional
redirects.json                              old names and new names, optional
sections/en/A1/02-systems/03-row-reduction.html
sections/vi/A1/02-systems/03-row-reduction.html
answers/en/exr/rank-of-sum.hint.html
answers/en/exr/rank-of-sum.solution.html
figures/3f1c09a2b47de581.svg
```

All text is UTF-8. A path has only the characters `a` to `z`, `A` to `Z`, `0` to `9`, `.`, `_`, `-` and `/`. One file has at most 64 MB. learn3 ignores a field in a JSON file that it does not know, so a pack can say more than an old version of learn3 reads. A change that an old version cannot read gets a new number in `format`.

**Text in more than one language** is an object with one entry for each language, as `{"en": "Rank", "vi": "Hạng"}`. The entry of the source language must be there. Another one can be missing, and then the reader shows the source language.

**Titles** are plain text with formulas between dollar signs, as `Subspaces of $\mathbb{R}^n$`.

**Labels** are the names of items, as `thm:rank-nullity`. The first part is one of `def`, `thm`, `prop`, `lem`, `cor`, `law`, `rem`, `alg`, `ex`, `pit`, `eq`, `fig` for statements, and `exr` or `chk` for exercises. The second part has small letters, digits and hyphens. A label is unique in the subject and stays the same from edition to edition, because the posts and notes of people point to it.

## pack.json

```json
{
  "format": 1,
  "subject": "math",
  "title": {"en": "Math 3.0"},
  "edition": "2026.12.27",
  "languages": ["en", "vi"],
  "license": {"name": "CC BY-NC-SA 4.0", "url": "https://creativecommons.org/licenses/by-nc-sa/4.0/", "holder": "Duc-Tam Nguyen"},
  "source": {"url": "https://github.com/tamnd/math3-handbook", "commit": "e851acbc0"},
  "lean": {"url": "https://github.com/tamnd/math3-lean", "commit": "8e5943fbb"},
  "made_by": "mhb 0.2.43",
  "kinds": {
    "theorem": {"is": "statement", "name": {"en": "Theorem", "vi": "Định lý"}},
    "exercise": {"is": "exercise", "name": {"en": "Exercise", "vi": "Bài tập"}}
  },
  "counts": {"volumes": 1, "sections": 9, "items": 14, "concepts": 6, "figures": 1}
}
```

The first language is the source language. An edition has only digits and points, and a later edition has larger numbers. `kinds` names each kind of block that the pack uses, so a subject can bring kinds that learn3 does not know, as `law` or `experiment`. `is` says how learn3 treats the kind: `statement`, `exercise`, or `box` for a block that nobody can name with a label. The counts must agree with the tables, so a pack with a missing part does not pass.

## shelves.json

```json
[{"code": "A", "title": {"en": "Algebra", "vi": "Đại số"}, "volumes": ["A1"]}]
```

Each volume is on one shelf. The order is the order on the page.

## volumes.json

```json
[{
  "code": "A1",
  "title": {"en": "Linear Algebra"},
  "level": "undergraduate",
  "year": 1,
  "needs": ["S24"],
  "chapters": [{
    "number": "2",
    "title": {"en": "Systems of linear equations"},
    "sections": [
      {"path": "A1/02-systems", "kind": "opening", "title": {"en": "Systems of linear equations"}},
      {"path": "A1/02-systems/03-row-reduction", "kind": "section", "label": "sec:row-reduction", "number": "2.3", "title": {"en": "Row reduction"}, "state": {"vi": "draft"}},
      {"path": "A1/02-systems/exercises", "kind": "exercises", "title": {"en": "Exercises"}}
    ]
  }]
}]
```

A section is what the reader shows as one page. The path is its address, as `/math/A1/02-systems/03-row-reduction`, and starts with the code of the volume. The kind is one of `opening`, `section`, `notes`, `summary`, `exercises`, `works`, `front` and `back`. The front matter and the appendices of a volume are chapters without a number.

`state` tells about the translations: `draft` when nobody has read the translation, and `reviewed` when somebody has. A language that is not in `state` has no translation of this section. `needs` has the volumes that a reader should know first, and it can name a volume that is not in the pack yet.

## concepts.json

```json
[{"id": "row-reduction", "term": {"en": "row reduction"}, "forms": {"en": ["row reductions"]}, "home": "A1/02-systems/03-row-reduction", "needs": ["row-operation"], "first_met": "S11"}]
```

`home` is the path of the section that defines the concept. It is empty for a concept that the text names and does not define yet. `needs` has the concepts that come directly before this one. The graph has no cycle. `first_met` is an earlier volume, or a section of one, where the reader meets the idea. `forms` has other forms of the term, as the plural.

The section in `home` has the term in `<strong>` at the place that defines it. The page of the concept shows the block around that place, or the paragraph when it is in no block.

## items.json

```json
[{"label": "exr:rank-of-sum", "kind": "exercise", "number": "5.12", "section": "A1/05-dimension/exercises", "title": {"en": "The rank of a sum"}, "level": 2, "answers": ["hint", "solution"], "concepts": ["rank"], "uses": ["thm:rank-nullity", "concept:column-space"]}]
```

| Field | Meaning |
| --- | --- |
| `kind` | One of the kinds of `pack.json`, or `equation` or `figure`, which each subject has |
| `number` | The number in the text, empty for a block without one |
| `section` | The path of the section that has the block |
| `title` | The name of the block, optional |
| `level` | From 1 to 4, for an exercise |
| `answers` | Which of `hint`, `solution` and `answer` there are |
| `concepts` | The concepts that the exercise trains, when the writer says it |
| `uses` | The labels and concepts that the text, the proof and the solution name |
| `lean`, `compute` | `true` for an exercise in Lean, or for one that needs a computer |

learn3 finds out which concepts an exercise trains from `concepts`. When it is empty, learn3 makes a guess from `uses`.

## notation.json, lean.json and redirects.json

```json
[{"latex": "\\mathbb{R}", "meaning": {"en": "the real numbers"}, "concept": "real-number", "volume": "N1"}]
```

```json
[{"label": "thm:rank-nullity", "name": "Math3.A1.rank_nullity", "kind": "theorem", "state": "complete", "statement": "theorem rank_nullity ...", "file": "Math3/A1/Ch05Dimension.lean", "line": 77}]
```

The state of a Lean entry is `complete` for a proof without a gap, `open` for a proof with `sorry`, and `stated` for a statement without a proof.

```json
{"labels": {"thm:old-name": "thm:new-name"}, "sections": {"A1/02-old/01-name": "A1/02-systems/01-name"}, "concepts": {"old-id": "new-id"}}
```

The left side is a name that is no longer in the pack. The right side is a name that is in the pack.

## Sections

A section is a piece of HTML, and learn3 allows only what this chapter describes. The title is not in the piece, because the page writes it from `volumes.json`. The headings inside a section start at `h2`.

**Tags.** `p`, `h2` to `h5`, `ul`, `ol`, `li`, `blockquote`, `div`, `figure`, `figcaption`, `table`, `thead`, `tbody`, `tr`, `th`, `td`, `pre`, `code`, `em`, `strong`, `sup`, `sub`, `span`, `a`, `br`, `img` and `l3-math`. Each tag has its end, and only `br` and `img` have none. A tag with an `id` is a place for links. `ol` can have `type` and `start`, and a cell of a table can have `colspan` and `rowspan`. There is no `style`.

**Formulas.** A formula is `<l3-math>\frac{1}{2}</l3-math>`, or `<l3-math display>` for one on a line of its own. The content is TeX with `&amp;` and `&lt;` as in all HTML, and all macros of the subject are replaced already. learn3 makes MathML from it when it installs the pack.

**Blocks.** A block is `<div data-kind="theorem" id="thm:rank-nullity">`, and a figure is `<figure data-kind="figure" id="fig:planes-meet">`. The id of an item is its label. The first line of a block starts with `<span class="head">`. An equation with a label has `<l3-math display id="eq:normal" data-number="5.3">`. The page writes the number at the edge, so the TeX has no `\tag`.

**Links.** There are five forms of `href`:

| Form | Leads to |
| --- | --- |
| `thm:rank-nullity` | An item or a section with this label |
| `concept:rank` | A concept |
| `/A1/02-systems/works#hart2011` | A section, or a place in it |
| `#step-2` | A place in the same section |
| `https://...` or `http://...` | Another site |

**Figures.** `<img src="figures/3f1c09a2b47de581.svg" alt="Two planes meet in a line" width="480" height="320">`. The name of the file is the start of its SHA-256 in 16 characters, so a browser can keep it for a year. A figure is SVG or PNG. An SVG has no script and no link to another file. The `alt` text must be there.

**Code.** `<pre data-lang="go"><code>`, without colors.

**Classes.** `head` for the head of a block, `qed` for the end of a proof, `cont` on a `p` for the text that goes on after a formula, `left`, `right` and `center` for a cell of a table, `line` with `data-depth` from 0 to 9 and `data-number` for a line of an algorithm, `note` for a comment in it, and `works` for a list of sources.

The Lean statement of a theorem and the solution of an exercise are not in a section. The reader shows the first from `lean.json`. The second is in the folder `answers`, so a page cannot show a solution by mistake.

## Answers

The file for the solution of `exr:rank-of-sum` in English is `answers/en/exr/rank-of-sum.solution.html`. The last word is `hint`, `solution` or `answer`. The content follows the rules of a section. The source language has each answer that `items.json` names, and there is no other file in the folder.
