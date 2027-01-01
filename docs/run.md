# Run the server

This page explains each part. For a new server, [start.md](start.md) has all commands in their order.

## For one person

```sh
learn3 serve --single
```

Then open http://127.0.0.1:4330. You have the library, your work on exercises and your notes. There is no sign-in and no settings file. The first start makes the folder `data` with the database, and an account with the name `learner`, which you can change in the settings. A later version changes the database at its first start, and makes a backup before.

Each program on your computer can read and change your notes, so do not use `--single` on a computer that you share. The server does not listen on an address that other computers can reach, and it refuses a request that came through a proxy. A page of another site cannot read your notes.

To install the content of a subject, run `learn3 pack add` in the same folder while the server runs. See [Content](#content). With `--features` you can add other parts, for example `--features account,library,note,blog` to write articles. See [Only some features](#only-some-features).

When more people come, stop the server and run `learn3 migrate`, which adds the tables of the other features. Give yourself a password with `learn3 user password learner`, start the server without `--single`, and read on here.

## For more people

```sh
learn3 init --owner kim --insecure
learn3 serve
```

`init` asks for a password. It writes the settings file `learn3.toml`, makes the folder `data` with the database, and gives `kim` an account with the role owner. Then open http://127.0.0.1:4330 and sign in. People make an account with an invite, and each member can make invites in the settings.

A browser keeps the cookie of the sign-in only over HTTPS. `--insecure` is for a test on your own computer, so do not use it on a server for others.

## Run it as a service

Each release for Linux has the folder `deploy` with a unit for systemd. The server has its own user and can write only to `/var/lib/learn3`, where the settings file, the database, the pictures and the backups are.

```sh
sudo install -m 755 learn3 /usr/local/bin/learn3
sudo install -m 644 deploy/learn3.sysusers /usr/lib/sysusers.d/learn3.conf
sudo install -m 644 deploy/learn3.service /etc/systemd/system/learn3.service
sudo systemd-sysusers
sudo install -d -o learn3 -g learn3 -m 700 /var/lib/learn3
sudo -u learn3 learn3 init --config /var/lib/learn3/learn3.toml --data /var/lib/learn3 --owner kim --proxies 127.0.0.1 --url https://learn.example.org
sudo systemctl daemon-reload
sudo systemctl enable --now learn3
```

Run the other commands in the same way, as `sudo -u learn3 learn3 doctor --config /var/lib/learn3/learn3.toml`. Only the user `learn3` can open the folder `/var/lib/learn3`.

## Run it in a container

The image `ghcr.io/tamnd/learn3` is for amd64 and arm64. It has the binary and nothing else that can run, and its user is not root. The volume `/data` has all files.

```sh
docker run -it --rm -v learn3:/data ghcr.io/tamnd/learn3 init --owner kim --url https://learn.example.org
docker run -d --name learn3 --restart unless-stopped --read-only -v learn3:/data -p 127.0.0.1:4330:4330 ghcr.io/tamnd/learn3
docker exec learn3 /learn3 doctor
```

In a container the server listens on all addresses, because Docker decides who can connect. A folder of the host in the place of the volume must belong to the user 65532.

To update, make a backup, take the new image, and run `migrate` before the server starts:

```sh
docker exec learn3 /learn3 backup
docker pull ghcr.io/tamnd/learn3
docker rm -f learn3
docker run --rm -v learn3:/data ghcr.io/tamnd/learn3 migrate
```

Then start the server as above. A tag as `0.2.0` always has the same image, `0.2` has the newest patch, and `latest` has the newest release.

## Put a proxy in front of it

The server speaks HTTP. When people use it over a network, put a proxy with TLS in front of it. With [Caddy](https://caddyserver.com) this is the complete file:

```
learn.example.org {
	reverse_proxy 127.0.0.1:4330
}
```

Each open browser keeps one connection for live signals. The server writes a line to it each 25 seconds, so a proxy must not close a connection that is quiet for a shorter time. The defaults of Caddy and nginx are long enough.

Give the address of the proxy with the setting `proxies`. Without it, all people have the address of the proxy, and then they share one limit of requests. A server in a container sees the address of the Docker network, as `172.17.0.1`.

A proxy can also keep an answer and give it to other people. An answer for one person has the header `Cache-Control: private, no-store`, so do not configure the proxy to ignore this header. Only the files in `/assets/`, the pictures of a subject, the feeds of articles and the manifest say `public`.

## Requests to other sites

A person can show up to four pages on other sites in their profile. With `url`, the server opens these pages and looks for a link back, and then the link has a tick. It opens a page some minutes after a person added it, and each 7 days after that. The requests go only to public addresses with `https`, and [Security](security.md#requests-from-the-server) has the details. A server without a way to the internet works too, and then no link has a tick.

With `url`, a person can also connect an account on Bluesky or Mastodon and send a new post there too. The server encrypts the keys of these accounts with a key of its own. It makes this key at the first start, in the file `secret.key` in the data folder, and only the user of the server can read it. The file is not in the backups. Keep a copy of it at another place than the backups, and put it into the new data folder after a restore or a move. Two servers with one database need the same file. Without the right file everything else works, and the people connect these accounts again. To switch this off, leave the feature `crosspost` out.

## Passkeys

With a passkey a person signs in with a finger, a face or the PIN of a device, and without a password. Set `url` to the address of the site, and each person can add passkeys in the settings, on the page for the sign-in.

A passkey belongs to the name in the address. When you move the site to another name, the old passkeys do not work any more, and people sign in with their password. Browsers make passkeys only for HTTPS with a name, and for `http://localhost`. So for a test on your own computer use `--url http://localhost:4330` and open this address.

`learn3 user password` also removes the passkeys and the mail address of the person, because somebody else may have added them.

## Mail

With a mail server, a person can add a mail address in the settings. Then the person can ask for a link by mail to sign in on a new device, or to choose a new password. A link works one time and for 15 minutes. The [notifications](notifications.md#mail) can come by mail too, each morning in one letter. Without a mail server, people can still get them as [push notifications](notifications.md#push-notifications). learn3 needs no mail server, and without one the pages do not show this.

Set `url`, the mail server and the address that the mail comes from:

```toml
url = "https://learn.example.org"
smtp = "smtp://learn3:password@mail.example.org:587"
sender = "Study room <learn3@example.org>"
```

With `smtp://` the connection must change to TLS (STARTTLS), and with `smtps://` it has TLS from the start, usually on the port 465. A mail server on the same computer needs no TLS, as `smtp://127.0.0.1:25`. Write a special character in the password as in a web address, for example `%40` for `@`.

Do not give the password on the command line, because other users of the computer can read it there. Put it into the settings file, which only the user of the server can read, or into `LEARN3_SMTP`. It is not in the backups, so write it again after `learn3 restore`.

`learn3 doctor` signs in to the mail server and says what is wrong. It sends no letter. The server tries a letter again for some minutes when the mail server does not answer. The log says when a letter did not go out, and it does not have the address of the person.

## Commands

| Command | Use |
| --- | --- |
| `learn3 init` | Writes the settings file, makes the tables and adds the first owner |
| `learn3 serve` | Runs the server. It does not start when `learn3 migrate` has work to do |
| `learn3 migrate` | Makes the tables, or changes them for this version, and says what it did |
| `learn3 user` | Adds a person, gives a new password or a role, and closes or opens an account. The roles are member, editor, moderator and owner. An editor sorts the [reports of errors in the books](discussion.md#errors-in-the-books). `learn3 user help` shows how |
| `learn3 backup` | Writes a backup now. With `--verify` it reads the backup again and checks all of it |
| `learn3 restore` | Brings a backup into a data folder without a database |
| `learn3 pack` | Installs the content of a subject, goes back to the edition before, or checks a pack. See [Content](#content) |
| `learn3 note sync` | Makes a folder of Markdown files and your notes equal. It runs on your own computer. See [Notes](notes.md) |
| `learn3 review` | Shows your cards in the terminal and sends your answers to the site. It runs on your own computer, with an API token that has `study:read` and `study:write` |
| `learn3 reindex` | Empties the index of [the search](search.md), and the server makes it again. The server can run at the same time |
| `learn3 doctor` | Looks for problems and says how to correct them. With `--quiet` it shows only the problems |
| `learn3 version` | Shows the version |

## Only some features

A site can leave features out. This is a small blog: only you have an account, and everybody can read the articles and take the feeds.

```sh
learn3 init --owner kim --features account,blog --signup closed --url https://blog.example.org
learn3 serve
```

| Feature | What it is | It needs |
| --- | --- | --- |
| `account` | People, the sign-in and the settings | |
| `post` | Posts, replies and the timeline | `account` |
| `react` | Reactions below posts, articles and answers | `post`, `blog` or `discuss` |
| `list` | Lists of people with a timeline | `post` |
| `tag` | A page for each tag, and the posts about a theorem | `post`, `blog` or `discuss` |
| `library` | The content of the packs | `account` |
| `practice` | The work on exercises: a try, a hint, the solution and the result | `library` |
| `progress` | What a person read, and what they know of each concept | `library` |
| `want` | The list of what a person wants to learn, the books that they learned, and the page Learn | `library` |
| `rhythm` | The days on which a person worked, with a goal for a week and pauses | `progress` |
| `review` | Cards from the books and from notes, and the day on which each card comes back | `library`, `note` |
| `path` | Paths to a goal, step by step | `library` |
| `note` | Notes and the daily log | `account` |
| `blog` | Articles, series and feeds | `account` |
| `discuss` | Questions, comments, talks, reports of errors in the books, checks of proofs, and the threads in the channels of a group | `account` |
| `group` | [Groups](groups.md) with members, roles and invites. The channels come with `chat`, `discuss`, `shelf`, `post` and `path` | `account` |
| `shelf` | Channels with the notes and the articles that members share. People can put something there only when the site has `note` or `blog` | `group` |
| `meet` | Meetings beside the plan of a group, and the calendar files | `group` and `path` |
| `room` | [Study rooms](groups.md#a-study-room): the members of a group learn at the same time with one clock | `group` |
| `chat` | Messages in the channels of a group and in conversations | `group` or `direct` |
| `direct` | [Conversations](messages.md) between two or more people, and requests | `chat` |
| `share` | The sheet for sharing: a picture, a text, and links to the groups and friends of a person and to other networks. Also [cards with a link](study.md#a-card-with-a-link) about the learning of a person | `account` |
| `crosspost` | [A new post goes to Bluesky and Mastodon too](study.md#post-there-too), when the person wants it. It needs the setting `url` | `post` |
| `search` | One box for the books, the notes and all other texts | One of `library`, `note`, `post`, `blog` and `discuss` |
| `notify` | [Notifications](notifications.md) on the page, by mail and as push notifications | `account` |
| `moderate` | Reports and the work of the moderators | `account` |

A feature that is not in the list has no tables, no pages and no routes. You can add one later: change the setting and run `learn3 migrate`. All commands must have the same setting, so put it into the settings file.

The page Today is there when a site has `library` and at least one of `practice`, `progress`, `review` and `path`. The timeline "Near your study" needs `post`, `tag`, `library`, and `path` or `progress`. [How learn3 follows your study](study.md) has the rules of these pages.

Do not take a feature away when people have used it. Its tables stay, and then the export and the deletion of an account do not reach the data in them.

## Settings

Each setting comes from the flag, or from the environment, or from the settings file, or from the default, in this order. A setting has the same name in all places: `--listen` is `LEARN3_LISTEN` in the environment and `listen` in the file.

| Flag | Default | Use |
| --- | --- | --- |
| `--config` | `learn3.toml` when it is there | The settings file. This setting cannot be in the file |
| `--data` | `data` | The folder for the database and the pictures. In the file, the path starts from the folder of the file |
| `--database` | `sqlite:learn3.db`, in the data folder | The address of the database. For Postgres it is as `postgres://learn3@localhost/learn3`. With `?pool_max_conns=10` at the end, learn3 opens at most 10 connections, and without it 20 |
| `--backups` | `backups`, in the data folder | The folder for the backup of each night. An empty value switches it off |
| `--listen` | `127.0.0.1:4330` | The address of the server |
| `--log` | `text` | The form of the log, `text` or `json` |
| `--name` | `learn3` | The name of the site, which each page shows |
| `--url` | none | The address that people use, as `https://learn.example.org`. It switches passkeys on, and links in the mail, links that people share and the previews of links on other networks need it. With `https://` it switches push notifications on too |
| `--smtp` | none | The mail server, as `smtp://name:password@mail.example.org:587`. It switches the sign-in by mail and the notifications by mail on |
| `--sender` | `learn3@` and the name in `url` | The address that the mail comes from, as `Study room <learn3@example.org>` |
| `--signup` | `invite` | Who can make an account: `invite`, `open` or `closed` |
| `--proxies` | none | The addresses of the proxies in front of the server, as `127.0.0.1, 10.0.0.0/8` |
| `--features` | all | The parts of learn3 that the site has. See [Only some features](#only-some-features) |
| `--networks` | all | The other networks on the sheet for sharing, in their order: `threads`, `x`, `bluesky`, `facebook`, `linkedin`, `mastodon`, `telegram`, `whatsapp` and `reddit`. The server sends nothing to them, and no script of a network is on a page. A network learns something only when a person presses its button |
| `--insecure` | `false` | Sign-in over plain HTTP, for a test on your own computer |

A file looks like this:

```toml
data = "/var/lib/learn3"
listen = "127.0.0.1:4330"
name = "Study room"
url = "https://learn.example.org"
proxies = ["127.0.0.1"]
```

A name that learn3 does not know is an error, so a wrong letter does not go unseen. To keep the password of Postgres out of the file, put it in a file for `PGPASSFILE`.

## Health

`/healthz` says that the process works. `/readyz` says that the database answers and has the tables of this version. Neither of them needs an account.

`learn3 doctor` looks at more: the settings, the space on the disk, the tables, the events and the jobs, the age of the last backup, the mail server, and the answer of the server. It changes nothing. It returns an error when there is a problem, so a line for cron is enough to get a message:

```
*/15 * * * * learn3 doctor --quiet --config /var/lib/learn3/learn3.toml
```

It says that there is a problem when the disk is 85 percent full, when an event waits for more than 5 minutes, or when the last backup is older than 36 hours.

## Backups

The server writes a backup each night at 02:40 UTC. A backup is one zip file, as `learn3-20261227-024000.zip`, with a complete copy of the database and the settings. A password in the address of the database or of the mail server is not in it. The pictures are next to it in the folder `files`. All backups share this folder, so each picture is there only once.

The server keeps all backups of the last two days, one for each of the last 7 days, and one for each of the last 4 weeks. So the texts of a person who left stay in the backups for up to 4 weeks.

When a person deletes the account, the server writes the id of the account and the time into the file `erased.txt`. This file is in the data folder and also next to the backups. An old backup still has this person. The server reads the file each time it starts, and deletes these accounts again when they are in the database. When one of the two files has a person that the other one does not have, the server adds the person. So keep the file with the backups, and do not change it. The server does not start when it cannot read the file.

The folder is on the same disk as the data when you do not change `backups`. This helps after a mistake, but not when the disk breaks. Copy the complete folder to another computer each day:

```sh
rsync -a /var/lib/learn3/backups/ other-computer:learn3-backups/
```

To bring a backup back, use a data folder that has no database:

```sh
learn3 restore learn3-backups/learn3-20261227-024000.zip --data ./restored
learn3 migrate --data ./restored
```

Do this one time before you need it. `learn3 backup --verify` does the same check without a second folder.

`learn3 restore` also copies `erased.txt`, when the file is next to the backup, into the new data folder. Use the newest `erased.txt` that you have, because the old one does not have the people who left later. A person who asked to delete the account after the backup, and whose 14 days are not over, must ask again.

With Postgres, a backup has the settings and the pictures, but not the database. Use `pg_dump` for the database, and start it before the backup of the pictures. After `pg_restore`, the server deletes the people in `erased.txt` again when it starts, as with SQLite.

The file `secret.key` is not in a backup, see [Requests to other sites](#requests-to-other-sites).

## Content

The text of a subject comes in one file, which is a pack. [pack.md](pack.md) describes it. A new site has no pack, and it works without one.

```sh
learn3 pack add math-2026.12.27.pack
learn3 pack add https://example.org/math-2026.12.27.pack --sha256 <hash>
learn3 pack list
```

The server can run at the same time. learn3 first checks the complete pack and changes nothing when it finds an error. Then it writes the pages of the new edition beside the old ones, and in the last step it changes from the old edition to the new one. People read the old edition until then. When you stop the command before the end, nothing changes, and you can start it again. A pack from an address needs its SHA-256, so take the hash from a source that you trust.

A new edition can have other names for some theorems and sections. A pack has a list of old and new names, and learn3 keeps this list for all later editions, so a link in an old post still leads to the correct place. When a name is gone and has no new name, the command shows it and asks you. With `--yes` it does not ask.

People read the content at `/library`, and each subject has its own address, as `/math`. The reader is open for visitors with no account. It shows the licence of the pack on each page. When a section has no translation in the language of a person, the page shows the English text and says so.

This version has pages for the subjects `math`, `physics`, `chemistry` and `biology`. learn3 does not install a pack of another subject.

learn3 keeps the edition before the current one. To return to it, run `learn3 pack back math`. A second `learn3 pack back math` brings the new edition again.

The content is in the database, so it is also in each backup. Two editions share the pages that did not change.

## Pictures

The server decodes each picture and writes it again in at most two sizes, so nothing of the original file stays: no place, no camera, and no hidden data. A picture has at most 10 MB. A moving GIF becomes a still picture, and a picture loses its colour profile. The files are in the folder `files` of the data folder, also with a Postgres database. After a person deletes a post, the files of its pictures go away in the clean-up of the night.

## Stop and update

The server ends open requests when it gets SIGTERM, and then it stops. To update, stop the server, run `learn3 backup`, change the program, run `learn3 migrate` and start the server again. The changes of the database go in one direction only. To go back to an older version, restore the backup too.

You can update from each older version in one step. The tests of each change make a site with the last release of each minor version, update it, and check that the API gives the same data as before. An old site can use SQLite or Postgres.

## Check a download

Each release has the file `checksums.txt`, a list of dependencies for each file (SBOM), and an attestation that shows which workflow made the file.

```sh
sha256sum --ignore-missing -c checksums.txt
gh attestation verify learn3_*_linux_amd64.tar.gz --repo tamnd/learn3
gh attestation verify oci://ghcr.io/tamnd/learn3:latest --repo tamnd/learn3
```
