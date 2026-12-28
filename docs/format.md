# The text format

You write Markdown everywhere: in notes, posts, questions, articles and messages. This page shows what learn3 adds to it.

## Formulas

Write a formula in LaTeX between dollar signs: `$\ker T$`. For a formula on its own line, use two dollar signs:

```
$$
\dim V = \dim \ker T + \operatorname{rank} T
$$
```

A dollar sign with a number after the next one is money, so "$5 or $10" needs nothing special. In other cases write `\$`.

A formula that cannot be read shows its source, and the editor says what is wrong and where.

## References

| You write | It becomes |
| --- | --- |
| `[[rank]]` | A link to the concept, or to your own note with that name. The term of the concept in each language of the books works too, as `[[hạng]]` |
| `[[rank\|the rank]]` | The same link with your words |
| `@thm:rank-nullity` | A link to the theorem, with its number and title |
| `@physics/law:ohm` | The same for another subject |
| `@kim` | A link to a person, who gets a notification |
| `#reading-log` | A tag |

The first part of a label says what it is: `thm` theorem, `prop` proposition, `lem` lemma, `cor` corollary, `def` definition, `rem` remark, `ex` example, `exr` exercise, `chk` check, `alg` algorithm, `pit` pitfall, `law` law, `eq` equation, `fig` figure, `sec` section.

A post shows a card below its text for the first theorem, exercise, section, concept or volume in it.

## Blocks

A block starts with `:::` and its kind, and ends with `:::`.

```
::: theorem Rank and nullity
Let $T$ be linear. Then ...
:::
```

The kinds are `theorem`, `lemma`, `proposition`, `corollary`, `definition`, `proof`, `example` and `remark`. A note can also have a `card` for review. Posts and messages have only `spoiler`.

Use a spoiler for the solution of an exercise, so that others can still try it:

```
::: spoiler exr:rank-of-sum
Look at the images of $A$ and $B$.
:::
```

## Pictures and links

A picture must be uploaded. A picture from another site is shown as a link, because loading it would tell that site who reads the page. A link starts with `https://`, `http://` or `mailto:`.

HTML is shown as text.

## New lines

In a post and in a message a new line is a new line. In a note, a question and an article, an empty line starts a new paragraph, as usual in Markdown.
