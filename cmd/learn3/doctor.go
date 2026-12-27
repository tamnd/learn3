package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/tamnd/learn3/db"
)

const (
	fullDisk  = 85 // percent
	lateEvent = 5 * time.Minute
	oldBackup = 36 * time.Hour
)

// doctor is the command that looks for problems. It changes nothing, and it returns an error when it finds one, so that a cron job can send a message.
func doctor(ctx context.Context, args []string, env func(string) string, stdout, stderr io.Writer) error {
	var quiet, server bool
	s, err := settingsFrom("doctor", args, env, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&quiet, "quiet", false, "show only the problems")
		fs.BoolVar(&server, "server", false, "ask only whether the server is ready, as a container does")
	})
	if err != nil {
		return err
	}
	if server {
		return s.ask(ctx)
	}
	bad := 0
	err = s.look(ctx, func(part, problem, good string) {
		switch {
		case problem != "":
			bad++
			fmt.Fprintf(stdout, "problem  %-9s %s\n", part, problem)
		case !quiet:
			fmt.Fprintf(stdout, "ok       %-9s %s\n", part, good)
		}
	})
	if err != nil {
		return err
	}
	if bad > 0 {
		return fmt.Errorf("doctor found %s", count(bad, "problem"))
	}
	return nil
}

// look does the checks and says the result of each one. The text of a problem says how to correct it.
func (s settings) look(ctx context.Context, say func(part, problem, good string)) error {
	if s.found {
		say("settings", "", "they come from "+s.file)
	} else {
		say("settings", "", "there is no file "+s.file)
	}
	if s.insecure && !local(s.listen) {
		say("sign-in", "insecure is on and other computers can connect to "+s.listen+", so passwords go over the network as plain text. Put a proxy with TLS in front of the server and set insecure to false", "")
	}

	i, err := os.Stat(s.data)
	if err != nil {
		say("data", fmt.Sprintf("%v. Is this the right folder? Run learn3 init for a new site", err), "")
		return nil
	}
	if runtime.GOOS != "windows" && i.Mode().Perm()&0o007 != 0 {
		say("data", fmt.Sprintf("all users of this computer can open %s. Run chmod o-rwx %s", s.data, s.data), "")
	} else {
		say("data", "", s.data)
	}
	for _, dir := range s.disks() {
		if _, full, ok := disk(dir); ok && full >= fullDisk {
			say("disk", fmt.Sprintf("the disk of %s is %d percent full. Make room before it is full, because then nobody can write", dir, full), "")
		} else if ok {
			say("disk", "", fmt.Sprintf("the disk of %s is %d percent full", dir, full))
		}
	}

	if _, file := s.address(); file != "" && !exists(file) {
		say("database", fmt.Sprintf("there is no file %s. Run learn3 migrate for a new site, or learn3 restore for a backup", file), "")
		return nil
	}
	site, err := open(ctx, s, slog.New(slog.DiscardHandler))
	if err != nil {
		say("database", err.Error(), "")
		return nil
	}
	defer site.Close()
	if err := site.App.Ready(ctx); err != nil {
		say("database", err.Error()+". Run learn3 migrate", "")
		return nil
	}
	say("database", "", "it answers and has the tables of this version")
	switch {
	case site.Accounts.HasKeys():
		say("passkeys", "", "they belong to "+s.url)
	case s.url == "":
		say("passkeys", "", "there are none, because the setting url is empty")
	default:
		say("passkeys", "", "there are none, because "+s.url+" is not HTTPS with a name")
	}

	s.lookMail(ctx, say)
	if err := s.lookInside(ctx, site, say); err != nil {
		return err
	}
	s.lookBackups(ctx, site, say)
	if err := s.ask(ctx); err != nil {
		say("server", fmt.Sprintf("%v. Is learn3 serve running with these settings?", err), "")
	} else {
		say("server", "", "it answers at "+s.listen)
	}
	return nil
}

// lookMail signs in to the mail server and sends nothing.
func (s settings) lookMail(ctx context.Context, say func(part, problem, good string)) {
	if s.server == nil {
		say("mail", "", "there is none, because the setting smtp is empty")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := s.server.Check(ctx); err != nil {
		say("mail", fmt.Sprintf("the mail server %s: %v. Look at the settings smtp and sender", s.server.Server(), err), "")
		return
	}
	say("mail", "", s.server.Server()+" takes letters from "+s.server.From())
}

// lookInside reads the state that the server keeps in the database.
func (s settings) lookInside(ctx context.Context, site *site, say func(part, problem, good string)) error {
	staff, err := site.Accounts.Staff(ctx)
	if err != nil {
		return err
	}
	if len(staff) == 0 {
		say("people", "there is no owner. Run learn3 user add <handle> --role owner", "")
	}
	readers, err := site.App.Bus().Status(ctx)
	if err != nil {
		return err
	}
	good := true
	for _, r := range readers {
		if late := time.Since(r.Since); r.Behind > 0 && late > lateEvent {
			good = false
			say("events", fmt.Sprintf("%s did not read %s, and the oldest waits for %d minutes. The log of the server has the reason", r.Reader, count(r.Behind, "event"), int(late.Minutes())), "")
		}
		if r.Failed > 0 {
			good = false
			say("events", fmt.Sprintf("%s gave up on %s. The log of the server has the reason", r.Reader, count(r.Failed, "event")), "")
		}
	}
	if good {
		say("events", "", fmt.Sprintf("%s, and no old events", count(len(readers), "reader")))
	}
	jobs, err := site.App.Jobs().Status(ctx)
	if err != nil {
		return err
	}
	good = true
	for _, j := range jobs {
		if j.Tries > 0 {
			good = false
			reason, _, _ := strings.Cut(j.Error, "\n")
			say("jobs", fmt.Sprintf("%s failed %s: %s. The next run is at %s", j.Name, count(j.Tries, "time"), reason, j.Next.UTC().Format("2006-01-02 15:04 UTC")), "")
		}
	}
	if good {
		say("jobs", "", fmt.Sprintf("%s, and no errors", count(len(jobs), "job")))
	}
	return nil
}

// lookBackups looks at the age of the last backup. A site that is younger than the limit needs none.
func (s settings) lookBackups(ctx context.Context, site *site, say func(part, problem, good string)) {
	if s.backups == "" {
		say("backup", "there is no folder for backups. Give one with the setting backups", "")
		return
	}
	dir := s.in(s.backups)
	list, err := backupsIn(dir)
	if err != nil {
		say("backup", err.Error(), "")
		return
	}
	if len(list) > 0 {
		z, a, err := readAbout(filepath.Join(dir, list[0]))
		if err != nil {
			say("backup", err.Error(), "")
			return
		}
		z.Close()
		last := "the last one is of " + a.At.Format("2006-01-02 15:04 UTC") + " in " + dir
		switch {
		case time.Since(a.At) > oldBackup:
			say("backup", last+". Run learn3 backup to see what is wrong", "")
		case len(a.Damaged) > 0:
			say("backup", fmt.Sprintf("the site has %s with damage, the first is %s. Look for it in an older backup, and check the disk", count(len(a.Damaged), "picture"), a.Damaged[0]), "")
		default:
			say("backup", "", last)
		}
		return
	}
	var made time.Time
	err = site.db.Read(ctx, func(tx *db.Tx) (err error) {
		made, err = tx.One[time.Time]("SELECT MIN(at) FROM migration")
		return err
	})
	switch {
	case err != nil:
		say("backup", err.Error(), "")
	case time.Since(made) > oldBackup:
		say("backup", "there is no backup in "+dir+". Run learn3 backup", "")
	default:
		say("backup", "", "the site is new, and the first backup is in the next night")
	}
}

// count returns a number with its word, as "1 picture" and "2 pictures".
func count(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return fmt.Sprint(n, " ", word)
}

// disks returns the folders whose disk can become full.
func (s settings) disks() []string {
	list := []string{s.data}
	if dir := s.in(s.backups); filepath.IsAbs(s.backups) && exists(dir) {
		list = append(list, dir)
	}
	return list
}

// ask asks the server whether it is ready.
func (s settings) ask(ctx context.Context) error {
	host, port, err := net.SplitHostPort(s.listen)
	if err != nil {
		return err
	}
	if a, err := netip.ParseAddr(host); host == "" || err == nil && a.IsUnspecified() {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return errors.Unwrap(err) // the outer one has only the address
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the server at %s is not ready", s.listen)
	}
	return nil
}

// local says whether only this computer can connect to an address.
func local(listen string) bool {
	host, _, _ := net.SplitHostPort(listen)
	a, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && a.IsLoopback()
}
