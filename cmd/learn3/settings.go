package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	netmail "net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/share"
)

// settings has the values for one run of a command.
type settings struct {
	file  string // the settings file, also when it does not exist
	found bool   // the file exists
	flags *flag.FlagSet

	data     string
	database string
	backups  string

	listen   string
	log      string
	name     string
	url      string
	smtp     string
	sender   string
	server   *mail.SMTP // the server of smtp, nil when there is none
	signUp   string
	insecure bool
	proxies  string
	features string
	networks string
	parts    []string       // features as a list, empty for all
	single   bool           // comes only from the command line
	nets     []netip.Prefix // proxies as networks
}

// known has the names of all settings. A setting has one name: with -- it is a flag, in capital letters after LEARN3_ it is in the environment, and as it is it is in the settings file.
var known = []string{"data", "database", "backups", "listen", "log", "name", "url", "smtp", "sender", "signup", "proxies", "insecure", "features", "networks"}

const settingsFile = "learn3.toml"

// settingsFrom reads the settings of a command. The flag wins, then the environment, then the file, then the default. A command adds its own flags with more, and those come only from the command line.
func settingsFrom(command string, args []string, env func(string) string, stderr io.Writer, more ...func(*flag.FlagSet)) (settings, error) {
	var s settings
	flags := flag.NewFlagSet("learn3 "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&s.file, "config", "", "the `file` with the settings, "+settingsFile+" when there is one")
	flags.StringVar(&s.data, "data", "data", "the `folder` for all files of learn3")
	flags.StringVar(&s.database, "database", "sqlite:learn3.db", "the `address` of the database, as sqlite:learn3.db in the data folder or postgres://user@host/name")
	flags.StringVar(&s.features, "features", "", "the `names` of the features that the site has, with commas between them, as account,blog. Empty means all: "+strings.Join(full.Parts(), ", "))
	server := slices.Contains([]string{"serve", "init", "backup", "doctor"}, command) // a backup has the settings of the server in it
	if server {
		flags.StringVar(&s.backups, "backups", "backups", "the `folder` for the backup of each night, in the data folder when it is not a full path. Empty means no backup")
		flags.StringVar(&s.listen, "listen", "127.0.0.1:4330", "the `address` for HTTP")
		flags.StringVar(&s.log, "log", "text", "the `form` of the log, text or json")
		flags.StringVar(&s.name, "name", "learn3", "the `name` of the site")
		flags.StringVar(&s.url, "url", "", "the `address` that people use, as https://learn.example. Passkeys belong to it, so do not change it later. Empty means no passkeys, no mail and no push notifications")
		flags.StringVar(&s.smtp, "smtp", "", "the `address` of a mail server, as smtp://name:password@mail.example.org:587. Then people can sign in with a link by mail. Empty means no mail")
		flags.StringVar(&s.sender, "sender", "", "the `address` that the mail comes from, as learn3@example.org. Empty means learn3 at the name in url")
		flags.StringVar(&s.signUp, "signup", string(account.Invite), "`who` can make an account: invite, open or closed")
		flags.StringVar(&s.networks, "networks", "", "the `names` of the other networks that the sheet for sharing has, in their order, with commas between them, as threads,mastodon. Empty means all: "+networks())
		flags.StringVar(&s.proxies, "proxies", "", "the `addresses` of the proxies in front of the server, with commas between them")
		flags.BoolVar(&s.insecure, "insecure", false, "let people sign in over plain HTTP, for a test on your own computer")
	}
	if command == "serve" {
		flags.BoolVar(&s.single, "single", false, "run learn3 for one person at this computer, with no sign-in. It makes the tables and the account, and it does not listen on an address that other computers can reach")
	}
	var own []string // the settings that this command has
	flags.VisitAll(func(f *flag.Flag) {
		if slices.Contains(known, f.Name) {
			own = append(own, f.Name)
		}
	})
	for _, f := range more {
		f(flags)
	}
	s.flags = flags
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return s, err
		}
		return s, errUsage
	}
	wrong := func(format string, args ...any) (settings, error) {
		fmt.Fprintf(stderr, "learn3 %s: %s\n", command, fmt.Sprintf(format, args...))
		return s, errUsage
	}
	if flags.NArg() > 0 {
		return wrong("%q is not a setting", flags.Arg(0))
	}

	s.file = cmp.Or(s.file, env("LEARN3_CONFIG"))
	must := s.file != "" && command != "init" // init makes the file
	s.file = cmp.Or(s.file, settingsFile)
	values, err := readSettings(s.file)
	switch {
	case err == nil:
		s.found = true
	case !must && errors.Is(err, fs.ErrPermission):
		// The person did not name a file, so it is the folder of the terminal that is wrong, as after "sudo -u learn3".
		return s, fmt.Errorf("%w. Run the command in a folder that this user can read, or name the file with --config", err)
	case must || !errors.Is(err, fs.ErrNotExist):
		return s, err
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, name := range own {
		if given[name] {
			continue
		}
		from := "LEARN3_" + strings.ToUpper(name)
		value := env(from)
		if value == "" {
			var ok bool
			if value, ok = values[name]; !ok {
				continue
			}
			from = name + " in " + s.file
		}
		if err := flags.Set(name, value); err != nil {
			return wrong("%s cannot be %q", from, value)
		}
	}

	s.parts = parts(s.features)
	if err := full.CheckParts(s.parts); err != nil {
		return wrong("--features: %v", err)
	}
	if !server {
		return s, nil
	}
	if _, err := share.Choose(parts(s.networks)...); err != nil {
		return wrong("--networks: %v", err)
	}
	if s.log != "text" && s.log != "json" {
		return wrong("--log is text or json, not %q", s.log)
	}
	if !slices.Contains([]account.SignUpMode{account.Invite, account.Open, account.Closed}, account.SignUpMode(s.signUp)) {
		return wrong("--signup is invite, open or closed, not %q", s.signUp)
	}
	if s.url != "" {
		address, err := account.CheckURL(s.url)
		if err != nil {
			return wrong("--url cannot be %q: %v", s.url, err)
		}
		s.url = address
	}
	if s.smtp != "" {
		if s.url == "" {
			return wrong("--smtp needs --url, because a letter has a link to the site in it")
		}
		sender := s.sender
		if sender == "" {
			u, _ := url.Parse(s.url) // CheckURL read it above
			sender = (&netmail.Address{Name: s.name, Address: "learn3@" + u.Hostname()}).String()
		}
		if s.server, err = mail.NewSMTP(s.smtp, sender); err != nil {
			return wrong("%v", err)
		}
	}
	for _, text := range parts(s.proxies) {
		p, err := prefix(text)
		if err != nil {
			return wrong("--proxies has %q, which is not an address", text)
		}
		s.nets = append(s.nets, p)
	}
	if s.single && (s.url != "" || s.smtp != "" || len(s.nets) > 0) {
		return wrong("--single is for one person at this computer, so it cannot go together with url, smtp or proxies")
	}
	return s, nil
}

// networks returns the names of all networks for the help.
func networks() string {
	var names []string
	for _, n := range share.Networks() {
		names = append(names, n.Name)
	}
	return strings.Join(names, ", ")
}

func parts(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' })
}

// prefix reads an address, as 10.0.0.2, or a network, as 10.0.0.0/8.
func prefix(text string) (netip.Prefix, error) {
	if strings.Contains(text, "/") {
		return netip.ParsePrefix(text)
	}
	a, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Prefix{}, err
	}
	return a.Prefix(a.BitLen())
}

// readSettings reads a settings file. A data folder in it starts from the folder of the file.
func readSettings(file string) (map[string]string, error) {
	var raw map[string]any
	if _, err := toml.DecodeFile(file, &raw); err != nil {
		return nil, fmt.Errorf("the settings file %s: %w", file, err)
	}
	values := map[string]string{}
	for name, v := range raw {
		if !slices.Contains(known, name) {
			return nil, fmt.Errorf("the settings file %s: there is no setting %q. The nearest name is %q", file, name, nearest(name))
		}
		switch v := v.(type) {
		case string:
			values[name] = v
		case bool:
			values[name] = strconv.FormatBool(v)
		case []any:
			var list []string
			for _, e := range v {
				list = append(list, fmt.Sprint(e))
			}
			values[name] = strings.Join(list, ", ")
		default:
			return nil, fmt.Errorf("the settings file %s: the value of %s must be a text in quotes", file, name)
		}
	}
	if d := values["data"]; d != "" && !filepath.IsAbs(d) {
		values["data"] = filepath.Join(filepath.Dir(file), d)
	}
	return values, nil
}

// nearest returns the setting whose name needs the fewest changes.
func nearest(name string) string {
	return slices.MinFunc(known, func(a, b string) int { return cmp.Compare(distance(name, a), distance(name, b)) })
}

// distance is the number of letters to add, remove or change to make b from a.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		last := row[0]
		row[0]++
		for j := range len(b) {
			d := last
			if a[i] != b[j] {
				d = 1 + min(last, row[j], row[j+1])
			}
			last, row[j+1] = row[j+1], d
		}
	}
	return row[len(b)]
}

// in returns a path in the data folder, or the path itself when it is complete.
func (s settings) in(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(s.data, path)
}

// address returns the address of the database, and the file when the database is one.
func (s settings) address() (addr, file string) {
	name, ok := strings.CutPrefix(s.database, "sqlite:")
	if !ok {
		return s.database, ""
	}
	name, query, more := strings.Cut(name, "?")
	file = s.in(name)
	addr = "sqlite:" + filepath.ToSlash(file)
	if more {
		addr += "?" + query
	}
	return addr, file
}

// write writes the settings as a file with a comment for each value. A password in the address of the database or of the mail server goes into the file only when secrets is true.
func (s settings) write(w io.Writer, secrets bool) error {
	fmt.Fprint(w, "# The settings of learn3. A flag, as --listen, and a variable, as LEARN3_LISTEN, win over this file.\n")
	enc := toml.NewEncoder(w)
	for _, name := range known {
		f := s.flags.Lookup(name)
		if f == nil {
			continue
		}
		var value any = f.Value.String()
		switch name {
		case "insecure":
			value = s.insecure
		case "proxies":
			value = append([]string{}, parts(s.proxies)...)
		case "networks":
			value = append([]string{}, parts(s.networks)...)
		case "features":
			value = append([]string{}, s.parts...)
		case "database", "smtp":
			if u, err := url.Parse(f.Value.String()); err == nil && u.User != nil && !secrets {
				u.User = url.User(u.User.Username())
				value = u.String()
			}
		}
		_, use := flag.UnquoteUsage(f)
		fmt.Fprintf(w, "\n# %s%s.\n", strings.ToUpper(use[:1]), use[1:])
		if err := enc.Encode(map[string]any{name: value}); err != nil {
			return err
		}
	}
	return nil
}

// exists says whether there is something at a path.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
