# Run the server

## Commands

| Command | Use |
| --- | --- |
| `learn3 migrate` | Makes the tables, or changes them for this version, and says what it did |
| `learn3 serve` | Runs the server. It does not start when `learn3 migrate` has work to do |
| `learn3 version` | Shows the version |

## Settings

Each setting comes from the flag, or from the environment, or from the default, in this order.

| Flag | Environment | Default | Use |
| --- | --- | --- | --- |
| `--data` | `LEARN3_DATA` | `data` | The folder for the database and the files |
| `--database` | `LEARN3_DATABASE` | SQLite in the data folder | The address of a Postgres database, as `postgres://learn3@localhost/learn3` |
| `--listen` | `LEARN3_LISTEN` | `127.0.0.1:4330` | The address of the server |
| `--log` | `LEARN3_LOG` | `text` | The form of the log, `text` or `json` |

The server speaks HTTP. Put a proxy with TLS in front of it, as Caddy, when people use it over a network.

## Health

`/healthz` says that the process works. `/readyz` says that the database answers and has the tables of this version. Neither of them needs an account.

## Stop and update

The server ends open requests when it gets SIGTERM, and then it stops. To update, stop the server, copy the data folder, change the file, run `learn3 migrate` and start the server again. The changes of the database go in one direction only. To go back to an older version, put the copy of the data folder back too.

## Check a download

Each release has the file `checksums.txt`, a list of dependencies for each file (SBOM), and an attestation that shows which workflow made the file.

```sh
sha256sum --ignore-missing -c checksums.txt
gh attestation verify learn3_*_linux_amd64.tar.gz --repo tamnd/learn3
```
