# Install learn3 in 15 minutes

At the end of this page you have a site for your group on your own server: with HTTPS, with a backup each night, and with your account as the owner. Each command is here, and you can copy it. [run.md](run.md) has all settings and explains more.

If you only want to use learn3 by yourself on your own computer, you need one minute. Take the file for your system from the [releases](https://github.com/tamnd/learn3/releases), run `learn3 serve --single`, and open http://127.0.0.1:4330. [For one person](run.md#for-one-person) tells you more, and you do not need the rest of this page. A Mac blocks a program from the browser that Apple does not know. After `xattr -d com.apple.quarantine learn3` it starts.

## What you need

- A server with Debian 13 or Ubuntu 24.04, on which you can use `sudo`. Another Linux with systemd works too, but there you install Caddy and curl in another way. 1 GB of memory is enough for a small site.
- A name for the site that points to the server, as `learn.example.org`. Change the address record at the company that sells you the name.
- The ports 80 and 443 of the server must be open to the internet.

Write your name for the site and your user name here. The other commands use them, so stay in the same terminal.

```sh
site=learn.example.org
owner=kim
```

## 1. Get the program

These commands take the newest release and compare the file with its checksum.

```sh
cd "$(mktemp -d)"
sudo apt-get update
sudo apt-get install -y curl caddy
version=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/tamnd/learn3/releases/latest | sed 's/.*v//')
file=learn3_${version}_linux_$(dpkg --print-architecture).tar.gz
curl -fsSL --remote-name-all "https://github.com/tamnd/learn3/releases/download/v$version/{$file,checksums.txt}"
sha256sum --ignore-missing -c checksums.txt
```

The last command must say `OK`. If it does not, delete the files and start again.

## 2. Install it

The server gets its own user, who can write only to `/var/lib/learn3`. This folder has the settings, the database, the pictures and the backups.

```sh
tar xzf "$file"
sudo install -m 755 learn3 /usr/local/bin/learn3
sudo install -m 644 deploy/learn3.sysusers /usr/lib/sysusers.d/learn3.conf
sudo install -m 644 deploy/learn3.service /etc/systemd/system/learn3.service
sudo systemd-sysusers
sudo install -d -o learn3 -g learn3 -m 700 /var/lib/learn3
```

## 3. Make the site

The next command asks for the password of your account. Use at least 10 characters.

```sh
sudo -u learn3 learn3 init --config /var/lib/learn3/learn3.toml --data /var/lib/learn3 --owner "$owner" --url "https://$site" --proxies 127.0.0.1
```

Now start the server. It also starts by itself when the computer starts.

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now learn3
```

## 4. Put it on the internet

Caddy receives the requests from the internet and gets the certificate for HTTPS by itself. This writes its complete settings file, so if you have other sites in Caddy, add the three lines to your file and do not run the first command.

```sh
printf '%s {\n\treverse_proxy 127.0.0.1:4330\n}\n' "$site" | sudo tee /etc/caddy/Caddyfile
sudo systemctl restart caddy
```

Look if all is well:

```sh
sudo -u learn3 learn3 doctor --config /var/lib/learn3/learn3.toml
```

Each line must begin with `ok`. A line that begins with `problem` says what to do.

Open the site in your browser and sign in with your user name and your password. You see an empty timeline.

## 5. Make a backup

The server writes a backup each night to `/var/lib/learn3/backups`. Make the first one now, and check it:

```sh
sudo -u learn3 learn3 backup --verify --config /var/lib/learn3/learn3.toml
```

A backup on the same disk does not help when the disk breaks. Copy the folder to another computer each day. [Backups](run.md#backups) shows how to do this, and how to bring a backup back.

## 6. Invite people

Open Settings in the menu, then Invites, and make an invite. Send the address to the people whom you want on your site. Each person who opens it can make an account. To let everybody make an account, change `signup` to `open` in `/var/lib/learn3/learn3.toml` and run `sudo systemctl restart learn3`.

Then make a group, if you want to study with these people. [groups.md](groups.md) tells you what a group can do.

## 7. Add content

learn3 comes without books. The content of a subject is one file, a pack, and this project has no pack to download yet. [pack.md](pack.md) describes the format, so you can make one from your own texts. The [small pack](../library/pack/testdata/small) of the tests is a good start. When you have a pack, this command installs it, and the server can run at the same time:

```
sudo -u learn3 learn3 pack add --config /var/lib/learn3/learn3.toml /tmp/math-2026.12.27.pack
```

## Update to a new version

Read the [changes](../CHANGELOG.md) first. Then do step 1 again, and run these commands. The site is away for some seconds.

```sh
tar xzf "$file"
sudo -u learn3 learn3 backup --verify --config /var/lib/learn3/learn3.toml
sudo systemctl stop learn3
sudo install -m 755 learn3 /usr/local/bin/learn3
sudo -u learn3 learn3 migrate --config /var/lib/learn3/learn3.toml
sudo systemctl start learn3
```

## When something does not work

- `sudo -u learn3 learn3 doctor --config /var/lib/learn3/learn3.toml` looks for problems and says how to correct them.
- `sudo journalctl -u learn3 -n 50` shows the last lines of the log of learn3, and `sudo journalctl -u caddy -n 50` those of Caddy.
- The log of learn3 has `status=217/USER`: your server is a container of its owner and not a complete computer, and it cannot give the program a separate list of users. Run `sudo systemctl edit learn3`, write the two lines `[Service]` and `PrivateUsers=no`, and run `sudo systemctl restart learn3`. All other limits of the program stay.
- The browser says that the connection is not safe: Caddy has no certificate. The name must point to this server, and the ports 80 and 443 must be open.
- The browser shows the error 502: learn3 does not run. Its log says why.
