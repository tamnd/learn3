# Run the server

## Start

```sh
learn3 migrate --data ./data
learn3 user add kim --name "Kim" --role owner --data ./data
learn3 serve --data ./data --insecure
```

The second command asks for a password. Then open http://127.0.0.1:4330 and sign in. People make an account with an invite, and each member can make invites in the settings.

A browser keeps the cookie of the sign-in only over HTTPS. `--insecure` is for a test on your own computer, so do not use it on a server for others.

## Commands

| Command | Use |
| --- | --- |
| `learn3 migrate` | Makes the tables, or changes them for this version, and says what it did |
| `learn3 serve` | Runs the server. It does not start when `learn3 migrate` has work to do |
| `learn3 user` | Adds a person, gives a new password or a role, and closes or opens an account. `learn3 user help` shows how |
| `learn3 version` | Shows the version |

## Settings

Each setting comes from the flag, or from the environment, or from the default, in this order.

| Flag | Environment | Default | Use |
| --- | --- | --- | --- |
| `--data` | `LEARN3_DATA` | `data` | The folder for the database and the pictures |
| `--database` | `LEARN3_DATABASE` | SQLite in the data folder | The address of a Postgres database, as `postgres://learn3@localhost/learn3` |
| `--listen` | `LEARN3_LISTEN` | `127.0.0.1:4330` | The address of the server |
| `--log` | `LEARN3_LOG` | `text` | The form of the log, `text` or `json` |
| `--name` | `LEARN3_NAME` | `learn3` | The name of the site, which each page shows |
| `--signup` | `LEARN3_SIGNUP` | `invite` | Who can make an account: `invite`, `open` or `closed` |
| `--proxies` | `LEARN3_PROXIES` | none | The addresses of the proxies in front of the server, as `127.0.0.1, 10.0.0.0/8` |
| `--insecure` | `LEARN3_INSECURE` | `false` | Sign-in over plain HTTP, for a test on your own computer |

`migrate` and `user` take only the first two.

The server speaks HTTP. Put a proxy with TLS in front of it, as Caddy, when people use it over a network. Give the address of the proxy with `--proxies`. Without it, all people have the address of the proxy, and then they share one limit of requests.

## Health

`/healthz` says that the process works. `/readyz` says that the database answers and has the tables of this version. Neither of them needs an account.

## Pictures

The server decodes each picture and writes it again in at most two sizes, so nothing of the original file stays: no place, no camera, and no hidden data. A picture has at most 10 MB. A moving GIF becomes a still picture, and a picture loses its colour profile. The files are in the folder `files` of the data folder, also with a Postgres database, so copy both. After a person deletes a post, the files of its pictures go away in the clean-up of the night.

## Stop and update

The server ends open requests when it gets SIGTERM, and then it stops. To update, stop the server, copy the data folder, change the file, run `learn3 migrate` and start the server again. The changes of the database go in one direction only. To go back to an older version, put the copy of the data folder back too.

## Check a download

Each release has the file `checksums.txt`, a list of dependencies for each file (SBOM), and an attestation that shows which workflow made the file.

```sh
sha256sum --ignore-missing -c checksums.txt
gh attestation verify learn3_*_linux_amd64.tar.gz --repo tamnd/learn3
```
