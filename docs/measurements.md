# Measurements

This page has the tests that decided something in the design. Each part says what we measured, what came out, and what it does not show.

## Formulas

**All formulas of one large text.** We converted the 592,343 different formulas of the Math 3.0 handbook from TeX to MathML. 14 of them have an error, which is 0.0024 percent. All 14 have a mistake in the source, or a formula inside text, which the converter does not support. One formula takes 6 µs (median), and 95 percent of them are ready in 28 µs.

**Pictures.** We took 300 formulas from the same text by chance, 150 inline and 150 display, and showed them next to KaTeX 0.19.3 in Chromium 161, Firefox 162 and WebKit 27.2. One reader looked for formulas that a person can misread. The limit was 3 percent. Above it, we would send KaTeX to the browser as a second way.

| Browser | Hard to read at first | Hard to read now |
| --- | --- | --- |
| Chromium | 27 | 1 |
| Firefox | 0 | 0 |
| WebKit | 21 | 0 |

The first problem was the prime in f', which was as small as a dot in 21 formulas. A rule in the style of `mathfont` asks the font for the larger form. The second problem was a closing bracket with an exponent, which stayed small in Chromium in 6 formulas. `doc/mathml` now puts such a bracket in a row of its own. The one that is left is a long arrow with a text over it. In Chromium it has no head at some sizes of the page.

The font matters more than the converter. A browser reads the sizes of roots and brackets from the `MATH` table of the font. The copy of Libertinus Math on npm that we tried first has no such table, and also not the WOFF2 file of the Libertinus release. With that font the brackets do not grow, and some relations are upside down. `mathfont` has a copy with the table, and a test checks it.

This test does not show how Safari on a phone draws the formulas. WebKit is the engine of Safari, but it ran on Linux.

## The SQLite driver

We compared two drivers without cgo: `modernc.org/sqlite` and `github.com/ncruces/go-sqlite3`. The machine had 6 cores and also did other work. The table had 300,000 rows, both drivers had the same settings, and each test ran two times in turn. The numbers are microseconds of processor time for one operation.

| Work | modernc | ncruces |
| --- | --- | --- |
| One page of a list, 1 caller | 140, 150 | 155, 156 |
| One page of a list, 8 callers | 161, 176 | 197, 206 |
| One page of a list while another caller writes | 432, 507 | 352, 378 |
| Text search, 1 caller | 284, 315 | 251, 266 |
| Text search, 8 callers | 452, 513 | 295, 305 |
| One small write, 1 caller | 121, 140 | 124, 142 |
| One small write, 64 callers | 134, 145 | 130, 137 |

We use modernc. Lists and writes are most of the work, and there the two are close. For many searches at the same time ncruces needs about 35 to 40 percent less, so this is a choice and not a clear win. Only `db/sqlite` knows the driver, so a change stays in one package.

## Small writes with SQLite

A small write is one message and its event, saved together, while one reader follows the events. SQLite has one writer at a time. The machine is the same as above.

| Test | Result |
| --- | --- |
| 32 callers without a pause | 2,500 to 3,600 writes a second, 99 percent of them in 30 to 44 ms |
| 1,000 writes a second | Median about 1 ms, 95 percent in 10 to 25 ms |

The goal of 5 ms holds for the median and not for 95 percent of the writes on this busy machine. A site with 1,000 messages a second is much larger than what we expect on SQLite. We have no result for Postgres on a quiet machine yet.

## Timelines

The table had 5,000,000 posts of one year by 50,000 people, and a few of them wrote most of the posts. We read each first page of 50 posts 50 times. The two databases ran on two different machines, and both machines also did other work, so this table does not compare the databases with each other.

| Who the reader follows | SQLite, 8 cores: median, 95 percent | Postgres 18, 6 cores: median, 95 percent |
| --- | --- | --- |
| 1,000 people who write much | 18 ms, 34 ms | 19 ms, 37 ms |
| 1,000 people of all sorts | 16 ms, 23 ms | 22 ms, 44 ms |
| 1,000 people who write little | 12 ms, 32 ms | 15 ms, 33 ms |
| 20 people of all sorts | 4 ms, 10 ms | 8 ms, 14 ms |
| Nobody, on the public timeline | 1 ms, 5 ms | 2 ms, 12 ms |

A page from 200 days back takes about the same time. The slowest one was on Postgres for 1,000 people who write much, with 51 ms for 95 percent of the reads.

The goal is 50 ms for 95 percent of the reads, so the first page is inside the goal and one old page is just above it. We keep the simple way, in which the database merges the posts of the people at each read. A table with one row for each follower is the next step if a real site is slower.

The result needs a machine with free cores. On a machine with 8 cores and a load of 46, Postgres needed up to 1.1 seconds for 95 percent of the same reads. Run the test yourself with `LEARN3_MEASURE=5000000 go test ./post -run TestMeasureTimelines -v -timeout 30m`.

## The books

The pack had all volumes of Math 3.0 that have text on 2026-12-28, in English and Vietnamese. That is 108 volumes with 15,970 sections, 94,790 theorems, exercises and other parts with a number, 9,289 concepts and 16,592 figures. We installed it on a new site with SQLite, on a machine with 6 cores that also did other work.

| What | Result |
| --- | --- |
| The pack | One file of 289 MB |
| `learn3 pack check` | 32 seconds, no errors and 3 warnings |
| `learn3 pack add` | 1 minute 46 seconds |
| Memory during the installation | 700 MB at most |
| The data folder after it | 463 MB in 112,156 files |

One warning is a formula that learn3 cannot show yet. A server with 1 GB of memory is at the limit during the installation, so install the pack on a larger machine or stop other programs first. For reading, the server needs much less. With Postgres on the same machine, the installation took 5 to 7 minutes.

Then we took 200 sections at random and compared their words, numbers and formulas with the same places on [math3.tamnd.com](https://math3.tamnd.com). 199 sections were the same. In the last one, the public site shows the source `p^n` in one place and learn3 shows the formula. The comparison reads the text of a page and not its look, and it does not compare the figures.

## Pages and the start

We measured the time that the server needs for a page, with the frame of the page and without the network. The site had the pack of the books above, and the 200 sections came by chance. The reader had 471 notes and 200 attempts in them, and another person had asked 271 questions there. The topic had 50 messages of three people. Each run is 1,000 requests, one after the other. The sections had one run, and the topic had four. The machine had 6 cores and also did other work, with a load average of 7 to 13, and Postgres ran on the same machine.

| Page | Goal for 95 percent | SQLite: median, 95 percent | Postgres 18: median, 95 percent |
| --- | --- | --- | --- |
| A section for a visitor | 10 ms | 2.4 ms, 5.7 ms | 7.7 ms, 16.7 ms |
| A section with notes and marks | 40 ms | 5.7 ms, 11.3 ms | 19.3 ms, 39.4 ms |
| A topic with 50 messages | 20 ms | 6.9 to 8.0 ms, 18 to 27 ms | 18 to 20 ms, 38 to 59 ms |

The goals for the sections hold with SQLite. With Postgres, the section for a visitor misses its goal, and the one with notes and marks is just inside it. The topic misses its goal with Postgres, and with SQLite it holds in some runs only. A page needs many small queries, and each of them is a message to Postgres and back, which took about 0.4 ms on this machine.

The first measurement was worse, because many parts of a page asked the database the same question. A topic sent 53 queries. Now all parts of a page read in one transaction that keeps the small answers, and a topic sends 24. We ran the old and the new program in turns. With Postgres the median of the old one was 36 to 62 ms, so the new one needs about half of the time. With SQLite the two are too close to see a difference.

This test does not show how the pages do with many readers at the same time, or with Postgres on another machine.

**The start.** We started the program 10 times with the pack installed and waited for the first page of the library. The median is 0.8 s with SQLite and 0.6 s with Postgres, and the slowest start took 1.1 s. The goal is 2 s.

## Search

The index had 1,000,000 texts of 40 words. A fifth of them were from the books, and the others were posts by 50,000 people. The words came from a list of 50,000 made-up words, in which a few words are in most texts, as in a real language. Each search asked for all groups of results and ran 30 times. Both databases ran on one machine with 6 cores, one after the other. The machine also did other work.

| Search | SQLite: median, 95 percent | Postgres 18: median, 95 percent |
| --- | --- | --- |
| The most common word | 36 ms, 77 ms | 217 ms, 335 ms |
| A common word | 37 ms, 143 ms | 189 ms, 423 ms |
| A word in one of 100 texts | 51 ms, 120 ms | 179 ms, 361 ms |
| A rare word | 36 ms, 74 ms | 129 ms, 185 ms |
| Two common words | 86 ms, 201 ms | 174 ms, 251 ms |
| Four common words | 94 ms, 169 ms | 201 ms, 339 ms |
| A common word and a rare word | 128 ms, 362 ms | 171 ms, 249 ms |
| Two common words in quotes | 147 ms, 351 ms | 324 ms, 401 ms |
| Four words that no text has together | 171 ms, 634 ms | 651 ms, 875 ms |
| A word that no text has | 9 ms, 14 ms | 93 ms, 175 ms |

The goal is 100 ms. SQLite is inside the goal for most searches at the median, but not for 95 percent of the searches. Postgres is above the goal.

One search asks the database about ten questions, for the titles and for the texts in each group of results. On Postgres one question to the index of words takes about 30 ms. For a very common word, learn3 reads the newest texts one after the other until it has enough. Without this rule a search for the most common word took up to 13 seconds on Postgres.

To fill the index with these texts took 8 minutes on SQLite and 11 minutes on Postgres. The database file had 923 MB on SQLite, and the tables and indexes had 1,442 MB on Postgres. The full pack of Math 3.0 is much smaller than this.

Run the test yourself with `LEARN3_MEASURE=1000000 go test ./search -run TestMeasureSearch -v -timeout 90m`.

## Exercises and concepts

learn3 must know which concepts an exercise is about, because this is how a result says something about a person. We counted the ties in the full pack of Math 3.0, with 22,660 exercises, 8,902 short checks and 9,289 concepts.

| The best tie | Exercises | Checks |
| --- | --- | --- |
| The exercise names the concept | 40 | 4 |
| It uses a statement about the concept | 11,049 | 4,007 |
| It is in the section that defines the concept | 0 | 1,996 |
| Only the chapter is known | 11,092 | 2,762 |
| None | 479 | 133 |

A tie of only the chapter is weak, because a chapter has 7 concepts in the middle and up to 26. So we do not use it. In its place, learn3 looks for the names of the concepts of the chapter in the text of the exercise. That gives a tie to 3,850 more exercises and 462 more checks. We read a sample of these and found no wrong one.

With this rule, about 66 percent of the exercises and 73 percent of the checks say something about a concept. The others count only as done. An exercise can name its concepts with the attribute `concepts=` in the pack, and this is the way to better numbers. No exercise of the pack has it yet.

This count does not show that a tie is right for the learner. Only people who use learn3 can show that.

## Many open pages

Each open page holds a stream for the signals of the server. We wanted 10,000 of them in one process with 1 GB of memory, and 200 ms from the moment when a person sends a message to the moment when another person sees it.

The test has 200 groups with 50 people, and each person has one page open. In each group, five of them have the chat open, so their pages also ask for the text of each new message. All others get only the signal. The writers send their messages through the API, and each speed ran for 30 seconds. The machine had 4 cores and also did other work, with a load average of 6 to 14. The program that made the load ran on the same machine, and so did Postgres.

| Messages each second | SQLite: answer to the writer | SQLite: text on the other pages | Postgres 18: answer to the writer | Postgres 18: text on the other pages |
| --- | --- | --- | --- | --- |
| 25 | 19 ms, 782 ms | 37 ms, 1,082 ms | 317 ms, 1,382 ms | 536 ms, 2,222 ms |
| 50 | 117 ms, 632 ms | 219 ms, 1,202 ms | 7 s, 14 s | 11 s, 19 s |
| 100 | 2.5 s, 4.4 s | 6 s, 10 s | 12 s, 23 s | 17 s, 29 s |

The two numbers are the median and the time that 95 percent of the messages need. The writers wait for each answer, so when the server was too slow they sent less than the table says: 67 messages a second in the last row for SQLite and 42 for Postgres.

**Memory.** The goal holds. The process needs about 100 MB without streams and 560 to 600 MB with 10,000 of them. Under load it had 924 MB at most with SQLite and 979 MB with Postgres.

**Time.** The goal holds only in part. With SQLite, the median is below 200 ms up to 25 messages a second and a little above it at 50. With Postgres it is above the goal at each speed on this machine. At 100 messages a second, both databases have more work than this machine can do. Nothing got lost at any speed: each message was saved, and each signal and each text came to all pages.

25 messages a second are 90,000 in an hour. We expect much less from 10,000 people in study groups, so we did not go on with the speed for now.

The first run of this test found faults that the other tests did not find. On Postgres, all messages waited for one lock, and some of them got an error. Some pages of groups stopped the whole site when many people opened them at the same moment. All of this is repaired.

This test does not show what a quiet machine can do, or a server with the database on another machine. Run it on your own Linux machine with `LEARN3_MEASURE=30s go test -v -run TestLoad ./cmd/learn3`. The program must be allowed to open more than 10,000 files. For Postgres, set `LEARN3_TEST_POSTGRES` to the address of a server for tests.

## The crash test

A server can stop at any moment, for example when the memory is full. After that, each text that it accepted must be there one time, and each part of learn3 must have heard of it.

The test starts the real program and lets four people write posts and messages through the API, one after the other without a long pause. 0.05 to 2 seconds after each start it kills the server and starts it again. A person who got no answer sends the same request again, with a key that says it is the same. After 5 minutes the test looks at the database. Each accepted text must be there one time, and no text two times. Each text must have its event, and each post must be in the search. Each reply must be counted, and its person must have a line in the notifications. Then the next round begins with a new database.

We ran it for 8 hours with each database, both at the same time on a machine with 4 cores that also did other work. The program was version 0.6.7.

| Database | Rounds | Kills | Posts | Messages |
| --- | --- | --- | --- | --- |
| SQLite | 96 | 9,334 | 329,255 | 329,422 |
| Postgres 18 | 96 | 9,700 | 89,978 | 90,149 |

No text was lost, no text was there two times, and no event was left out. The file of SQLite passed its own check after each round. The same test then ran for 30 minutes with each database and the code of version 0.7.0, with 1,084 kills and the same result.

The first long run was not so good. Postgres sends the rows of an answer one after the other, and an error can come after the first rows. learn3 did not look for such a late error in one place, so a busy chat could refuse a message with an error of the server. Version 0.6.7 has the repair.

This test kills the program and not the machine. It does not show what happens when the power goes off, because then the disk and the file system also have a part in it. Run it with `LEARN3_CRASH=8h go test -v -timeout 24h -run TestCrash ./cmd/learn3`. The normal tests run a short form of it.

## Run them yourself

Each goal for speed has a test in the repository. We run them by hand before each minor version. They do not run on the machines of GitHub, because the speed of those changes from run to run. `LEARN3_TEST_POSTGRES` is the address of a Postgres server for tests. Without it, only SQLite is measured. `math.pack` is a pack of a complete subject, with its full path.

| What | Command |
| --- | --- |
| Small writes | `go test ./event -run '^$' -bench Write` |
| Formulas | `LEARN3_FORMULAS=formulas.jsonl go test ./doc/mathml -run TestCorpus -v` |
| Sections | `LEARN3_MEASURE=math.pack go test ./full -run TestMeasureSections -v -parallel 1 -timeout 40m` |
| Topics | `LEARN3_MEASURE=1 go test ./full -run TestMeasureTopics -v -parallel 1` |
| The start | `LEARN3_MEASURE=math.pack go test ./cmd/learn3 -run TestMeasureStart -v -timeout 40m` |
| Timelines | `LEARN3_MEASURE=5000000 go test ./post -run TestMeasureTimelines -v -timeout 30m` |
| Search | `LEARN3_MEASURE=1000000 go test ./search -run TestMeasureSearch -v -timeout 90m` |
| Messages and open pages | `LEARN3_MEASURE=30s go test ./cmd/learn3 -run TestLoad -v` |
