// Package full joins all features into one app. The binary learn3 is this package with a server around it.
//
// Read New to see how the features know each other. A program that needs only some of them can copy it and leave the others out.
package full

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/account/accountweb"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/blob/blobapi"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/blog/blogapi"
	"github.com/tamnd/learn3/blog/blogweb"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/chat/chatapi"
	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/crosspost"
	"github.com/tamnd/learn3/crosspost/crosspostweb"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/direct/directapi"
	"github.com/tamnd/learn3/direct/directweb"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/discuss/discussapi"
	"github.com/tamnd/learn3/discuss/discussweb"
	"github.com/tamnd/learn3/doc/docapi"
	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupapi"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/list"
	"github.com/tamnd/learn3/list/listapi"
	"github.com/tamnd/learn3/list/listweb"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/meet"
	"github.com/tamnd/learn3/meet/meetapi"
	"github.com/tamnd/learn3/meet/meetweb"
	"github.com/tamnd/learn3/moderate"
	"github.com/tamnd/learn3/moderate/moderateapi"
	"github.com/tamnd/learn3/moderate/moderateweb"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/note/noteapi"
	"github.com/tamnd/learn3/note/noteweb"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/notify/notifyapi"
	"github.com/tamnd/learn3/notify/notifyweb"
	"github.com/tamnd/learn3/outside"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/path/pathapi"
	"github.com/tamnd/learn3/path/pathweb"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postapi"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/poster"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/practice/practiceapi"
	"github.com/tamnd/learn3/practice/practiceweb"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/progress/progressapi"
	"github.com/tamnd/learn3/progress/progressweb"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/react/reactapi"
	"github.com/tamnd/learn3/react/reactweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/review/reviewapi"
	"github.com/tamnd/learn3/review/reviewweb"
	"github.com/tamnd/learn3/rhythm"
	"github.com/tamnd/learn3/rhythm/rhythmapi"
	"github.com/tamnd/learn3/rhythm/rhythmweb"
	"github.com/tamnd/learn3/room"
	"github.com/tamnd/learn3/room/roomapi"
	"github.com/tamnd/learn3/room/roomweb"
	"github.com/tamnd/learn3/search"
	"github.com/tamnd/learn3/search/searchapi"
	"github.com/tamnd/learn3/search/searchweb"
	"github.com/tamnd/learn3/share"
	"github.com/tamnd/learn3/share/shareapi"
	"github.com/tamnd/learn3/share/shareweb"
	"github.com/tamnd/learn3/shelf"
	"github.com/tamnd/learn3/shelf/shelfapi"
	"github.com/tamnd/learn3/shelf/shelfweb"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/tag/tagapi"
	"github.com/tamnd/learn3/tag/tagweb"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/want"
	"github.com/tamnd/learn3/want/wantapi"
	"github.com/tamnd/learn3/want/wantweb"
	"github.com/tamnd/learn3/webpush"
)

// Options has the settings of an installation.
type Options struct {
	DB      *db.DB
	Log     *slog.Logger
	Version string

	// Name is the name of the site.
	Name string

	// URL is the address of the site, as https://learn.example. Without it there are no passkeys and no links by mail.
	URL string

	// Mail sends letters to people. It must return at once, as mail.Queue does. Without it, or without URL, people have no mail address.
	Mail mail.Sender

	// Push sends push messages to the browsers of people. It must return at once, as webpush.Queue does. Without it, there are no push messages. Browsers take them only from a site with HTTPS.
	Push webpush.Sender

	// Outside asks other sites. Without it the server makes no request to a site that a person names. With it and URL, the server looks if a page that a person names as theirs links back, and then the link has a tick.
	Outside *outside.Client

	// Key has 32 bytes that encrypt the keys of the accounts that people have on other networks. Keep it out of the database and out of its backups. With it, Outside and URL, a new post can also go to Bluesky and Mastodon.
	Key []byte

	// Files keeps the pictures. Without it, posts and people have no pictures.
	Files blob.Store

	// SignUp says who can make an account. The default is by invite.
	SignUp account.SignUpMode

	// Insecure lets a browser sign in over plain HTTP. It is for a test on your own computer.
	Insecure bool

	// Proxies has the addresses of the proxies in front of the server, whose X-Forwarded-For is true.
	Proxies []netip.Prefix

	// Limit is the number of requests that one address or person can send, 300 in a minute when nil.
	Limit *httpx.Limiter

	// NoLimits switches off all limits of speed, and the limits for new accounts. It is for tests.
	NoLimits bool

	// Features has the names of the features that the site has, as in Parts. When it is empty, the site has all of them, and with Single the accounts, the library, the list of what to learn, the practice, the progress, the cards, the paths, the notes and the search. A feature that is not in the list has no tables, no pages and no routes.
	Features []string

	// Networks has the names of the other networks on the sheet for sharing, in their order, as in the package share. When it is empty, the sheet has all of them.
	Networks []string

	// Single is for one person on their own computer. There is no sign-in: each request has the rights of the only account, and account.Service.Sole says who that is. The server answers only programs on the same computer. See accountapi.Options.Single.
	Single bool

	// More has features of your own. They get the same database and the same address.
	More []learn3.Feature
}

// Site is the app and the services that a command of the binary needs.
type Site struct {
	App       *learn3.App
	Accounts  *account.Service
	Library   *library.Service   // nil when the site has no library
	Questions *discuss.Service   // nil when the site has no questions
	Search    *search.Service    // nil when the site has no search
	Crosspost *crosspost.Service // nil in a site without this feature. It is off without Options.Key, URL or Outside

	habits habit // what the reminder and the letter of the week say
}

//go:embed pages words assets
var files embed.FS

// Parts returns the names of all features for Options.Features.
func Parts() []string {
	return []string{"account", "post", "react", "list", "tag", "library", "want", "practice", "progress", "rhythm", "review", "path", "note", "blog", "discuss", "group", "meet", "room", "shelf", "direct", "chat", "share", "crosspost", "search", "notify", "moderate"}
}

// needs has the features that can do nothing alone. Each of them needs one of the others in its list. All features need the account.
var needs = map[string][]string{"chat": {"group", "direct"}, "direct": {"chat"}, "shelf": {"group"}, "room": {"group"}, "react": {"post", "blog", "discuss"}, "tag": {"post", "blog", "discuss"}, "list": {"post"}, "crosspost": {"post"}, "want": {"library"}, "practice": {"library"}, "progress": {"library"}, "rhythm": {"progress"}, "review": {"library", "note"}, "path": {"library"}, "search": {"library", "note", "post", "blog", "discuss"}}

// CheckParts looks for mistakes in the names of features, and says which name to add. An empty list has none.
func CheckParts(names []string) error {
	if len(names) == 0 {
		return nil
	}
	for _, n := range names {
		if !slices.Contains(Parts(), n) {
			return fmt.Errorf("there is no feature %q. The features are %s", n, strings.Join(Parts(), ", "))
		}
		if n != "account" && !slices.Contains(names, "account") {
			return fmt.Errorf("%s needs account", n)
		}
		if of := needs[n]; of != nil && !slices.ContainsFunc(of, func(o string) bool { return slices.Contains(names, o) }) {
			return fmt.Errorf("%s needs %s", n, strings.Join(of, " or "))
		}
		if n == "meet" && (!slices.Contains(names, "group") || !slices.Contains(names, "path")) {
			return errors.New("meet needs group and path") // it is the only one that needs two others
		}
	}
	return nil
}

// New joins the features.
func New(opt Options) (*Site, error) {
	if err := CheckParts(opt.Features); err != nil {
		return nil, fmt.Errorf("full: %w", err)
	}
	if opt.Single && len(opt.Features) == 0 {
		// One person has nobody to write to.
		opt.Features = []string{"account", "library", "want", "practice", "progress", "rhythm", "review", "path", "note", "search"}
	}
	networks, err := share.Choose(opt.Networks...)
	if err != nil {
		return nil, fmt.Errorf("full: %w", err)
	}
	has := func(name string) bool { return len(opt.Features) == 0 || slices.Contains(opt.Features, name) }
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.Limit == nil {
		opt.Limit = &httpx.Limiter{PerMinute: 300, Burst: 100}
	}
	if opt.Single {
		opt.SignUp, opt.Insecure, opt.NoLimits = account.Closed, true, true
	}
	// The features have their own numbers for nil.
	var speed *pace.Limiter
	var newcomers *post.Newcomers
	var newAuthors *blog.Newcomers
	var newAskers *discuss.Newcomers
	if opt.NoLimits {
		opt.Limit, speed = nil, &pace.Limiter{PerMinute: 1e6, Burst: 1e6}
		newcomers, newAuthors, newAskers = &post.Newcomers{}, &blog.Newcomers{}, &discuss.Newcomers{}
	}
	// The services and the app need each other. These functions wait for the app, which is there before the first request.
	var app *learn3.App
	cards := func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) { return app.Cards(ctx, refs) }
	export := func(ctx context.Context, person id.ID, w io.Writer) error { return app.Export(ctx, person, w) }

	ids, err := id.NewSource(0, time.Now)
	if err != nil {
		return nil, err
	}
	math, err := mathml.New(nil)
	if err != nil {
		return nil, err
	}
	var pictures *blob.Pictures
	if opt.Files != nil {
		if pictures, err = blob.NewPictures(opt.DB, blob.Options{Store: opt.Files, IDs: ids}); err != nil {
			return nil, err
		}
	}

	// A person in a group can read what is in it.
	var groups *group.Service
	var shared *shelf.Service
	var talk *chat.Service
	var letters *direct.Service
	var spaces func(ctx context.Context, person id.ID) ([]id.ID, error)
	if has("group") {
		spaces = func(ctx context.Context, person id.ID) ([]id.ID, error) { return groups.Spaces(ctx, person) }
	}

	var page func(ctx context.Context, address string) (string, error)
	if opt.Outside != nil {
		page = opt.Outside.Page
	}

	// First the services. A service that the site does not have stays nil, and the options of the others stay empty.
	accounts, err := account.New(opt.DB, account.Options{
		Pictures: pictures,
		SignUp:   opt.SignUp,
		URL:      opt.URL,
		Mail:     opt.Mail,
		Site:     opt.Name,
		IDs:      ids,
		Math:     math,
		Pace:     speed,
		Spaces:   spaces,
		Page:     page,
		Erase:    func(ctx context.Context, person id.ID) error { return app.Erase(ctx, person) },
	})
	if err != nil {
		return nil, err
	}
	accountAPI := accountapi.New(accounts, accountapi.Options{Insecure: opt.Insecure, Cards: cards, Export: export, Single: opt.Single})
	features := []learn3.Feature{accounts, accountAPI}
	if pictures != nil {
		features = append(features, pictures, blobapi.New(pictures))
	}

	// The writers ask the moderators, and the moderators know what they wrote.
	var moderators *moderate.Service
	var mayWrite func(ctx context.Context, v access.Viewer) error
	var looks func(ctx context.Context, v access.Viewer, object ref.Ref) (bool, error)
	if has("moderate") {
		mayWrite = func(ctx context.Context, v access.Viewer) error { return moderators.MayWrite(ctx, v) }
		looks = func(ctx context.Context, v access.Viewer, object ref.Ref) (bool, error) {
			return moderators.Looks(ctx, v, object)
		}
	}
	things := map[ref.Kind]moderate.Things{ref.User: accounts}
	var tagged []ref.Kind

	var content *library.Service
	var olds func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error)
	names := func(_ context.Context, thing ref.Ref) ([]ref.Ref, error) { return []ref.Ref{thing}, nil }
	var starts func(ctx context.Context, things []ref.Ref, lang string) (map[ref.Ref]string, error)
	if has("library") {
		if content, err = library.New(opt.DB, library.Options{Subjects: subjects, Math: math, IDs: ids}); err != nil {
			return nil, err
		}
		olds, names, starts = content.Olds, content.Names, content.Starts
	}
	var exercises *practice.Service
	if has("practice") {
		exercises, err = practice.New(opt.DB, practice.Options{Find: exercise(content), Names: olds, Cards: cards, Subject: subject, Math: math, IDs: ids, Pace: speed})
		if err != nil {
			return nil, err
		}
	}
	var known *progress.Service
	if has("progress") {
		known, err = progress.New(opt.DB, progress.Options{Section: section(content), Ties: ties(content), Current: concepts(content), Names: olds, IDs: ids, Pace: speed})
		if err != nil {
			return nil, err
		}
	}
	// The posts say what a person finished. The notes come later, because they are of a later layer.
	far := reached{content: content, known: known, exercises: exercises, cards: cards}
	var posts *post.Service
	if has("post") {
		o := post.Options{
			Pictures: pictures, People: accounts, Follows: accounts.Following, Cards: cards, Subject: subject, Math: math, IDs: ids, Pace: speed, Newcomers: newcomers,
			MayWrite: mayWrite, Looks: looks,
		}
		if known != nil {
			o.Done = func(ctx context.Context, v access.Viewer, thing ref.Ref) (*post.Facts, error) {
				facts, _, err := far.finished(ctx, v, thing)
				return facts, err
			}
		}
		if has("group") {
			o.Channels = func(ctx context.Context, v access.Viewer, channel id.ID) (post.Channel, error) {
				return bulletin(ctx, groups, v, channel)
			}
		}
		posts, err = post.New(opt.DB, o)
		if err != nil {
			return nil, err
		}
		things[ref.Post], tagged = posts, append(tagged, ref.Post)
	}
	var notes *note.Service
	if has("note") {
		o := note.Options{People: accounts, Cards: cards, Names: olds, Subject: subject, Math: math, IDs: ids, Pace: speed}
		if has("shelf") {
			o.Lent = func(ctx context.Context, note ref.Ref) (bool, error) { return shared.Has(ctx, note) }
			o.Withdraw = func(tx *db.Tx, note ref.Ref) error { return shared.Withdraw(tx, note) }
		}
		if notes, err = note.New(opt.DB, o); err != nil {
			return nil, err
		}
		far.notes = notes
		things[ref.Note], things[note.SharedKind], tagged = notes, notes, append(tagged, ref.Note)
	}
	var deck *review.Service
	if has("review") {
		o := review.Options{Cards: cards, Subject: subject, Math: math, IDs: ids, Pace: speed}
		if content != nil {
			o.Faces, o.Names, o.Current = faces(content), olds, current(content)
		}
		if notes != nil {
			o.Note = sides(notes)
		}
		if deck, err = review.New(opt.DB, o); err != nil {
			return nil, err
		}
	}
	did := doings{known: known, exercises: exercises, deck: deck, notes: notes}
	var days *rhythm.Service
	if has("rhythm") {
		if days, err = rhythm.New(opt.DB, rhythm.Options{Viewer: accounts.ViewerOf, Acts: did.acts, Kinds: workKinds, Pace: speed}); err != nil {
			return nil, err
		}
	}
	wish := wishes{content, known}
	var wanted *want.Service
	if has("want") {
		o := want.Options{Kinds: wantKinds, Cards: cards, Names: current(content), Ends: wish.ends, IDs: ids, Pace: speed}
		if known != nil {
			o.Events = append(o.Events, "progress.read")
		}
		if exercises != nil {
			o.Events = append(o.Events, "practice.done")
		}
		if !opt.Single {
			// The groups come later, so the function asks for them when somebody sends a thing.
			o.People, o.Friends = accounts, func(ctx context.Context, from, to id.ID) (bool, error) {
				return mates{accounts, groups}.friends(ctx, from, to)
			}
		}
		if wanted, err = want.New(opt.DB, o); err != nil {
			return nil, err
		}
	}
	var articles *blog.Service
	if has("blog") {
		articles, err = blog.New(opt.DB, blog.Options{
			People: accounts, Follows: accounts.Following, Cards: cards, Names: names, Subject: subject, Math: math, IDs: ids, Pace: speed, Newcomers: newAuthors, MayWrite: mayWrite,
		})
		if err != nil {
			return nil, err
		}
		things[ref.Article], tagged = articles, append(tagged, ref.Article)
	}
	// The answers that helped more people come first, and the reactions know the number.
	var reactions *react.Service
	var questions *discuss.Service
	var tags *tag.Service
	if has("discuss") {
		o := discuss.Options{People: accounts, Cards: cards, Subject: subject, Math: math, IDs: ids, Pace: speed, Newcomers: newAskers, MayWrite: mayWrite, Places: func(ctx context.Context, spots []discuss.Spot) (map[discuss.Spot]discuss.Place, error) {
			return rooms{articles, notes, content, shared}.places(ctx, spots)
		}}
		if content != nil {
			o.Passage = passage(content)
		}
		if exercises != nil {
			o.Attempt = attempt(exercises)
		}
		if has("react") {
			o.Helped = func(ctx context.Context, answers []ref.Ref) (map[ref.Ref]int, error) {
				return helped(ctx, reactions, answers)
			}
		}
		if has("tag") {
			o.Mentions = func(ctx context.Context, v access.Viewer, things []ref.Ref) ([]id.ID, error) {
				list, _, err := tags.Objects(ctx, v, things, ref.Thread, 0)
				return list, err
			}
		}
		if content != nil && known != nil {
			y := helper{content, known}
			o.Concepts, o.Known = y.concepts, y.known
		}
		if has("group") {
			o.Forums = func(ctx context.Context, v access.Viewer, channel id.ID) (discuss.Forum, error) {
				return board(groups)(ctx, v, channel)
			}
		}
		if questions, err = discuss.New(opt.DB, o); err != nil {
			return nil, err
		}
		things[ref.Thread], things[ref.Comment], tagged = questions, questions, append(tagged, ref.Thread)
	}
	var paths *path.Service
	if has("path") {
		y := ways{content, known, exercises}
		o := path.Options{People: accounts, Current: y.current(cards), Done: y.done, Way: y.way, MayWrite: mayWrite, IDs: ids, Pace: speed}
		if has("group") {
			o.Channels = func(ctx context.Context, v access.Viewer, channel id.ID) (path.Channel, error) {
				return schedule(ctx, groups, v, channel)
			}
		}
		if paths, err = path.New(opt.DB, o); err != nil {
			return nil, err
		}
		things[ref.Path] = paths
	}
	var meetings *meet.Service // in the channels with a plan
	if has("meet") && has("group") && paths != nil {
		meetings, err = meet.New(opt.DB, meet.Options{
			Channels: func(ctx context.Context, v access.Viewer, channel id.ID) (meet.Channel, error) {
				return gathering(ctx, groups, v, channel)
			},
			Members: func(ctx context.Context, v access.Viewer, in ref.Ref, people []id.ID) ([]access.Person, error) {
				x, _ := in.ID()
				return groups.Among(ctx, v, x, people)
			},
			Viewer: accounts.ViewerOf, MayWrite: mayWrite, IDs: ids, Pace: speed,
		})
		if err != nil {
			return nil, err
		}
	}
	if has("group") {
		o := group.Options{People: accounts, MayWrite: mayWrite, IDs: ids, Pace: speed}
		var moves []func(*db.Tx, id.ID, access.Audience) error
		if has("chat") {
			o.Kinds = append(o.Kinds, talks)
			moves = append(moves, func(tx *db.Tx, channel id.ID, to access.Audience) error { return talk.Shift(tx, channel, to) })
		}
		if questions != nil {
			o.Kinds, moves = append(o.Kinds, forums), append(moves, questions.Shift)
		}
		if posts != nil {
			o.Kinds, moves = append(o.Kinds, bulletins), append(moves, posts.Shift)
		}
		if has("shelf") {
			o.Kinds = append(o.Kinds, racks)
			moves = append(moves, func(tx *db.Tx, channel id.ID, to access.Audience) error { return shared.Shift(tx, channel, to) })
		}
		if paths != nil {
			o.Kinds, moves = append(o.Kinds, schedules), append(moves, paths.Shift)
		}
		if meetings != nil {
			moves = append(moves, meetings.Shift)
		}
		o.Shift = shifts(moves...)
		if content != nil && known != nil {
			o.Goal = func(ctx context.Context, section ref.Ref) (ref.Ref, error) { return opening(ctx, content, section) }
		}
		if groups, err = group.New(opt.DB, o); err != nil {
			return nil, err
		}
		things[ref.Group] = group.Moderated{Service: groups}
	}
	var studies *room.Service
	if has("room") {
		studies, err = room.New(opt.DB, room.Options{
			Group: ours(groups), Members: groups.Among, Hidden: accounts.Hidden, Live: func() *live.Hub { return app.Live() }, MayWrite: mayWrite, IDs: ids, Pace: speed,
		})
		if err != nil {
			return nil, err
		}
	}
	give := lender{groups, notes, articles}
	if has("shelf") {
		o := shelf.Options{
			Shelves: give.rack, Open: give.open, Mine: give.mine, Cards: give.cards, Text: give.text, People: accounts, MayWrite: mayWrite, IDs: ids, Pace: speed,
			Member: func(ctx context.Context, person, group id.ID) (bool, error) {
				v, err := accounts.ViewerOf(ctx, person)
				if errs.KindOf(err) == errs.NotFound {
					return false, nil
				}
				return v.Member(group), err
			},
		}
		if shared, err = shelf.New(opt.DB, o); err != nil {
			return nil, err
		}
		if notes != nil {
			things[ref.Entry] = lent{notes, shared}
		}
	}
	var bell *notify.Service
	if has("direct") {
		o := direct.Options{
			People: accounts, Follows: accounts.Following, MayWrite: mayWrite, IDs: ids, Pace: speed,
			Texts: func(ctx context.Context, v access.Viewer, n int, messages []id.ID) (map[id.ID]direct.Text, error) {
				return words(talk)(ctx, v, n, messages)
			},
			Answered: func(tx *db.Tx, person, space id.ID) error {
				return passed(bell, tx, person, []chat.Mark{{Space: space}})
			},
			Gone: func(tx *db.Tx, space id.ID) error { return talk.Shift(tx, space, access.Audience{}) },
		}
		if groups != nil {
			o.Together = groups.Together
		}
		if letters, err = direct.New(opt.DB, o); err != nil {
			return nil, err
		}
	}
	if has("chat") {
		o := chat.Options{People: accounts, Place: venue(groups, letters), Cards: cards, Subject: subject, Math: math, MayWrite: mayWrite, IDs: ids, Pace: speed}
		if known != nil {
			o.Known = met(known)
		}
		o.Read = func(tx *db.Tx, person id.ID, marks []chat.Mark) error {
			if letters != nil {
				for _, m := range marks {
					if err := letters.Read(tx, person, m.Space, m.Message); err != nil {
						return err
					}
				}
			}
			return passed(bell, tx, person, marks)
		}
		o.Live = func() *live.Hub { return app.Live() }
		if letters != nil {
			o.Sent, o.Deleted = letters.Sent, letters.Deleted
		}
		if talk, err = chat.New(opt.DB, o); err != nil {
			return nil, err
		}
	}
	if talk != nil {
		things[ref.Message] = talk
	}
	// The cards that a person shares with a link. Somebody who works alone has no other people to show them to.
	var shown *share.Service
	study := has("library") && (has("path") || has("progress") || has("review") || has("practice"))
	lesson := taught{reached: far, days: days, posts: posts != nil}
	if has("share") && content != nil && !opt.Single {
		if shown, err = share.New(opt.DB, share.Options{People: accounts, MayWrite: mayWrite, IDs: ids, Pace: speed}); err != nil {
			return nil, err
		}
		things[share.SecretKind], things[share.LinkKind] = shown, shown
	}
	if has("moderate") {
		if moderators, err = moderate.New(opt.DB, moderate.Options{People: accounts, Cards: reported(cards, letters), IDs: ids, Things: things, Closed: []ref.Kind{ref.Message}}); err != nil {
			return nil, err
		}
	}
	book := terms{content}
	if has("tag") {
		o := tag.Options{People: accounts, Things: tagged}
		if content != nil {
			o.Cards, o.Linked = book.cards, []ref.Kind{ref.Article}
		}
		if tags, err = tag.New(opt.DB, o); err != nil {
			return nil, err
		}
	}
	var finder *search.Service
	if has("search") {
		o := search.Options{Sources: map[ref.Kind]search.Source{}, Cards: cards, People: accounts, Names: called(tags, tagged, cards, book), Math: math}
		if content != nil {
			o.Books = shelves(content)
		}
		if posts != nil {
			o.Sources[ref.Post] = posts.Texts
		}
		if notes != nil {
			o.Sources[ref.Note] = notes.Texts
		}
		if articles != nil {
			o.Sources[ref.Article] = articles.Texts
		}
		if questions != nil {
			for _, k := range []ref.Kind{ref.Thread, ref.Comment} {
				o.Sources[k] = func(ctx context.Context, from, to id.ID, limit int) ([]access.Text, error) {
					return questions.Texts(ctx, k, from, to, limit)
				}
			}
		}
		if finder, err = search.New(opt.DB, o); err != nil {
			return nil, err
		}
	}
	var lists *list.Service
	if has("list") {
		if lists, err = list.New(opt.DB, list.Options{People: accounts, IDs: ids}); err != nil {
			return nil, err
		}
	}

	var habits habit // the pages that it needs come later
	if has("notify") {
		o := notify.Options{
			Kinds: told, News: news{questions, tags, content, groups, talk, letters}.of, Gone: gone, Cards: cards, People: accounts, Viewer: accounts.ViewerOf,
			Mail: opt.Mail, Address: accounts.Address, URL: opt.URL, Site: opt.Name, IDs: ids,
			Push: opt.Push,
			Sessions: func(ctx context.Context, person id.ID) (map[id.ID]string, error) {
				list, err := accounts.Sessions(ctx, person, 0)
				names := make(map[id.ID]string, len(list))
				for _, x := range list {
					names[x.ID] = x.Device
				}
				return names, err
			},
		}
		if questions != nil && content != nil && known != nil {
			o.Offer = offer(questions)
		}
		if study {
			o.Next = func(ctx context.Context, v access.Viewer) (notify.Lesson, error) { return habits.next(ctx, v) }
			if lesson.has(share.Week) {
				o.Week = func(ctx context.Context, v access.Viewer) (notify.Work, error) { return habits.week(ctx, v) }
			}
		}
		if groups == nil {
			o.Without = append(o.Without, notify.Groups)
		}
		if letters == nil && (wanted == nil || !wanted.Sends()) {
			o.Without = append(o.Without, notify.Messages)
		}
		if bell, err = notify.New(opt.DB, o); err != nil {
			return nil, err
		}
	}

	// Then the pages. They are in one frame, and a page can show a part of another feature.
	var moderateWeb *moderateweb.Web
	look := ui.Options{
		Name: opt.Name, People: accounts.People, Insecure: opt.Insecure, Log: opt.Log, Single: opt.Single,
		SaveLang: func(ctx context.Context, person id.ID, lang string) error {
			return accounts.Edit(ctx, person, account.Edit{Lang: &lang})
		},
		SaveZone: func(ctx context.Context, person id.ID, zone string) error {
			return accounts.Edit(ctx, person, account.Edit{Zone: &zone})
		},
	}
	var contentWeb *libraryweb.Web // the posts, the notes and the previews have the covers of the books
	sharing := previews{site: cmp.Or(opt.Name, "learn3"), url: opt.URL, cards: cards, creator: accounts.Mastodon, books: func() *libraryweb.Web { return contentWeb }, frames: has("share")}
	if !opt.Single {
		look.Live, look.Preview = learn3.Stream, sharing.Preview
		if has("share") {
			look.Share = shareweb.Page
		}
		features = append(features, sharing)
	}
	var groupWeb *groupweb.Web
	var shareWeb *shareweb.Web
	var networksPage string // with the accounts of a person on other networks
	var joining string      // the page where a visitor makes an account, when everybody can
	if accounts.Mode() == account.Open {
		joining = "/signup"
	}
	if has("group") {
		look.Around = func(r *http.Request, address string) ([]ui.NavItem, error) { return groupWeb.Tabs(r, address) }
	}
	var roomWeb *roomweb.Web
	if studies != nil {
		look.Bar = func(r *http.Request) (template.HTML, error) { return roomWeb.Bar(r) }
	}
	if has("moderate") {
		look.Notice = func(r *http.Request) (template.HTML, error) { return moderateWeb.Notice(r) }
	}
	if has("tag") && content != nil {
		look.Concepts = "/api/v1/concepts/find"
	}
	shell, err := ui.New(look)
	if err != nil {
		return nil, err
	}
	lesson.books, lesson.word = func() *libraryweb.Web { return contentWeb }, shell.Word
	var links []ui.Link
	if study {
		links = []ui.Link{{URL: "/today", Key: "g t", Word: "today", Icon: "today", Order: 5, Member: true}}
	}
	pages, err := shell.Web("full", files, links...)
	if err != nil {
		return nil, err
	}
	docAPI := docapi.New(docapi.Options{Subject: subject, Math: math, Cards: cards, Word: func(ctx context.Context) func(string) string {
		return shell.WordIn(access.From(ctx).Lang)
	}})
	features = append(append(features, opt.More...), shell, docAPI)

	report := has("moderate")
	show := map[ref.Kind]func(r *http.Request, object ref.Ref) (template.HTML, error){}
	var reactor ui.Reactor
	if has("react") {
		reactions, err = react.New(opt.DB, react.Options{Cards: cards, People: accounts, IDs: ids, Pace: speed})
		if err != nil {
			return nil, err
		}
		reactWeb, err := reactweb.New(reactions, shell)
		if err != nil {
			return nil, err
		}
		reactor = reactWeb.React
		features = append(features, reactions, reactapi.New(reactions), reactWeb)
	}
	// The addresses of the forms. A page has no link to a form that is not there.
	var newPost, newNote, newArticle string
	if has("post") {
		newPost = "/posts/new"
	}
	if has("note") {
		newNote = "/notes/new"
	}
	if has("blog") {
		newArticle = "/articles/new"
	}
	// A post or an article can begin with the text of a note.
	var begin func(r *http.Request, from string) (title, text string, err error)
	if has("note") {
		begin = func(r *http.Request, from string) (title, text string, err error) {
			x, _ := id.Parse(from) // no note has the id zero
			c, err := notes.Extract(r.Context(), access.From(r.Context()), x)
			return c.Title, c.Text, err
		}
	}

	// A text that gives a solution away is open for a person who finished the exercise.
	var opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)
	if has("practice") {
		opened = func(ctx context.Context, x []ref.Ref) (map[ref.Ref]bool, error) {
			return exercises.Opened(ctx, access.From(ctx), x...)
		}
	}
	// The timeline Near your study. The pages of the articles and the questions come later than this function, and before the first request.
	var blogWeb *blogweb.Web
	var discussWeb *discussweb.Web // the pages of the articles and the notes have a part of it
	var nearby func(r *http.Request, before id.ID) (postweb.Near, error)
	if has("tag") && has("library") && (has("path") || has("progress")) {
		nearby = func(r *http.Request, before id.ID) (postweb.Near, error) {
			return near{ways{content, known, exercises}, pages, tags, cards, paths, blogWeb, questions, discussWeb, time.Now}.find(r, before)
		}
	}

	// The posts and the questions with a tag, or about a theorem. A text can have an old name of the theorem.
	uses := func(thing ref.Ref, kind ref.Kind) func(ctx context.Context, v access.Viewer, before id.ID) ([]id.ID, id.ID, error) {
		return func(ctx context.Context, v access.Viewer, before id.ID) ([]id.ID, id.ID, error) {
			all, err := names(ctx, thing)
			if err != nil {
				return nil, 0, err
			}
			return tags.Objects(ctx, v, all, kind, before)
		}
	}
	about := func(thing ref.Ref) post.Find { return uses(thing, ref.Post) }
	var postsAbout func(r *http.Request, thing ref.Ref) (template.HTML, error)
	var postWeb *postweb.Web
	var wantWeb *wantweb.Web // the posts have its small buttons
	var sender *crosspost.Service
	if has("post") {
		var elsewhere postweb.Elsewhere
		if has("crosspost") && !opt.Single {
			// The feature is there also without an address, because "learn3 migrate" does not know the address.
			out := outward{posts, sharing, poster.NewShop()}
			sender, err = crosspost.New(opt.DB, crosspost.Options{Key: opt.Key, Site: sharing.site, URL: opt.URL, Back: crosspostweb.Back, Client: opt.Outside, Text: out.text, IDs: ids, Pace: speed})
			if err != nil {
				return nil, err
			}
			features = append(features, sender)
		}
		if sender != nil && sender.On() {
			crossWeb, err := crosspostweb.New(sender, shell, crosspostweb.Options{Cards: cards, Mastodon: accounts.Mastodon})
			if err != nil {
				return nil, err
			}
			elsewhere = postweb.Elsewhere{Choices: crossWeb.Choices, Send: func(r *http.Request, post id.ID, chosen []string) error {
				err := crossWeb.Send(r, post, chosen)
				if err != nil {
					opt.Log.ErrorContext(r.Context(), "full: a post does not go to other networks", "post", post, "err", err)
				}
				return err
			}}
			networksPage = crosspostweb.Page
			features = append(features, crossWeb)
		}
		o := postweb.Options{Elsewhere: elsewhere, React: reactor, Starts: starts, Begin: begin, Opened: opened, Near: nearby, Report: report}
		if has("group") {
			o.Aside = groupweb.AboutChannel
		}
		if known != nil {
			o.Today = far.today // with the notes, which are there now
		}
		if content != nil {
			o.Spots = far.spots(func() *libraryweb.Web { return contentWeb })
		}
		if has("discuss") || has("blog") {
			o.Others = func(r *http.Request, following bool, before id.ID) ([]postweb.Thing, id.ID, error) {
				return between{accounts.Following, questions, discussWeb, articles, blogWeb}.find(r, following, before)
			}
		}
		if has("tag") && known != nil && content != nil {
			o.Meet = readers{far, pages, tags, accounts, []ref.Kind{ref.Post, ref.Article, ref.Thread}}.find
		}
		if has("want") {
			o.Want = func(r *http.Request, things []ui.Thing) (map[ref.Ref]template.HTML, error) {
				return wantWeb.Wants(r, things)
			}
		}
		if postWeb, err = postweb.New(posts, shell, o); err != nil {
			return nil, err
		}
		show[ref.Post] = postWeb.Inspect
		api := postapi.Options{Find: accounts.Find}
		if has("list") {
			api.List = lists.Members
		}
		if has("tag") {
			postsAbout = func(r *http.Request, thing ref.Ref) (template.HTML, error) {
				return postWeb.About(r, thing, about(thing))
			}
			api.About = about
			api.Tagged = func(name string) (post.Find, error) {
				t, err := tag.Read(name)
				return about(t), err
			}
		}
		features = append(features, posts, postapi.New(posts, api), postWeb)
	}
	var shelfWeb *shelfweb.Web // the page to share a note has a part of it
	if has("blog") {
		o := blogweb.Options{URL: opt.URL, React: reactor, Write: newPost, Begin: begin, Opened: opened, Report: report}
		if has("discuss") {
			o.Comments = func(r *http.Request, article ref.Ref) (template.HTML, error) {
				return discussWeb.Comments(r, article, "")
			}
		}
		if shared != nil {
			o.Shelve = shelfweb.PutURL
		}
		if blogWeb, err = blogweb.New(articles, shell, o); err != nil {
			return nil, err
		}
		show[ref.Article] = blogWeb.Inspect
		features = append(features, articles, blogapi.New(articles), blogWeb)
	}
	var noteWeb *noteweb.Web
	if has("note") {
		o := noteweb.Options{URL: opt.URL, Post: newPost, Article: newArticle, Opened: opened, Report: report}
		if shown != nil {
			o.Share = func(section ref.Ref) string { return lesson.address(share.Sentence, section) }
		}
		if has("discuss") {
			if content != nil {
				o.Error, o.Ask = "/questions/errors/new", "/threads/new"
			}
			o.Comments = func(r *http.Request, note ref.Ref, secret string) (template.HTML, error) {
				return discussWeb.Comments(r, note, secret)
			}
		}
		if shared != nil {
			o.Shelves = func(r *http.Request, note ref.Ref) (template.HTML, error) { return shelfWeb.Of(r, note) }
		}
		if deck != nil {
			o.Card = "/review/cards"
		}
		if content != nil {
			o.Books = func(r *http.Request, things []ref.Ref) (map[ref.Ref]noteweb.Spot, error) {
				spots, err := contentWeb.Spots(r, things)
				out := make(map[ref.Ref]noteweb.Spot, len(spots))
				for x, s := range spots {
					out[x] = noteweb.Spot{Book: s.Book, Title: s.Title, Plain: s.Plain, Cover: s.Cover, Number: s.Number, Section: s.Section, At: s.At}
				}
				return out, err
			}
		}
		if noteWeb, err = noteweb.New(notes, shell, o); err != nil {
			return nil, err
		}
		show[ref.Note] = noteWeb.Inspect
		features = append(features, notes, noteapi.New(notes), noteWeb)
	}
	if has("discuss") {
		about := names
		if content != nil {
			about = inside(content)
		}
		o := discussweb.Options{React: reactor, Names: about, Opened: opened, Report: report, URL: opt.URL, Talks: content != nil}
		if postWeb != nil {
			o.Places = postWeb.Places
		}
		if content != nil {
			o.Source = source(content)
		}
		if exercises != nil {
			o.Work, o.Proofs = work(exercises), true
		}
		if o.Near = content != nil && known != nil; o.Near && bell != nil {
			o.Wishes = notify.SettingsPath
		}
		if groups != nil {
			o.Above = func(ctx context.Context, v access.Viewer, f discuss.Forum) (ref.Card, error) {
				return groupOf(ctx, groups, v, f.ID)
			}
			o.Aside = func(f discuss.Forum) string { return groupweb.AboutChannel(f.ID) }
		}
		if discussWeb, err = discussweb.New(questions, shell, o); err != nil {
			return nil, err
		}
		show[ref.Thread], show[ref.Comment] = discussWeb.Inspect, discussWeb.Inspect
		features = append(features, questions, discussapi.New(questions, discussapi.Options{Names: about, Find: accounts.Find}), discussWeb)
	}
	if has("list") {
		listWeb, err := listweb.New(lists, accounts, shell, listweb.Options{Find: accounts.Find, Posts: postWeb.By})
		if err != nil {
			return nil, err
		}
		features = append(features, lists, listapi.New(lists, accounts.Find), listWeb)
	}

	start := "/settings" // the first page of a member
	switch {
	case study:
		start = "/today"
	case has("post"):
		start = "/feed"
	case has("blog"):
		start = "/articles"
	case has("discuss"):
		start = "/questions"
	case has("note"):
		start = "/notes"
	case has("library"):
		start = "/library"
	}
	accountOptions := accountweb.Options{
		Cards: cards, Export: true, Feed: has("blog"), Scopes: func() []string { return app.Scopes() }, Lists: has("list"), Report: report, Home: start, Single: opt.Single,
	}
	if shown != nil {
		accountOptions.Links = shareweb.LinksPage
	}
	accountOptions.Networks = networksPage
	if letters != nil {
		accountOptions.Message = "/direct/new?to="
	}
	whose := &persona{web: pages, posts: posts, articles: articles, paths: paths, wanted: wanted, known: known, content: content, postWeb: postWeb, blogWeb: blogWeb}
	if has("group") {
		accountOptions.Arrive = guests{groups: groups}.arrive
	}
	accountOptions.Person = whose.page
	around := &circle{posts: postWeb, questions: discussWeb}
	accountWeb, err := accountweb.New(accounts, accountAPI, shell, accountOptions)
	if err != nil {
		return nil, err
	}
	features = append(features, accountWeb)
	var tagWeb *tagweb.Web
	if has("tag") {
		o := tagweb.Options{Write: newPost, Follow: bell != nil, Texts: func(r *http.Request, x ref.Ref) (template.HTML, error) {
			var t tabs
			if has("post") {
				t = append(t, tab{key: "posts", show: func() (template.HTML, error) { return postWeb.Found(r, about(x)) }})
			}
			if has("blog") {
				t = append(t, tab{key: "articles", show: func() (template.HTML, error) { return blogWeb.Tagged(r, x) }, has: func() (bool, error) {
					list, err := articles.About(r.Context(), access.From(r.Context()), x, 0)
					return len(list.Articles) > 0, err
				}})
			}
			if has("discuss") {
				find := uses(x, ref.Thread)
				t = append(t, tab{key: "questions", show: func() (template.HTML, error) { return discussWeb.Tagged(r, find) }, has: func() (bool, error) {
					list, _, err := find(r.Context(), access.From(r.Context()), 0)
					return len(list) > 0, err
				}})
			}
			return t.show(r, pages)
		}}
		api := tagapi.Options{Subject: subject, Follow: bell != nil}
		if content != nil {
			o.Concepts, api.Find = book.called, book.find
		}
		if tagWeb, err = tagweb.New(tags, shell, o); err != nil {
			return nil, err
		}
		features = append(features, tags, tagapi.New(tags, api), tagWeb)
	}
	day := today{web: pages, cards: cards, known: known, exercises: exercises, deck: deck, paths: paths, wanted: wanted, days: days, notes: notes}
	if known != nil {
		day.needs = wish.ready
	}
	var deckWeb *reviewweb.Web
	if has("review") {
		o := reviewweb.Options{}
		if study {
			o.Home, o.End = "/today", func(r *http.Request) (got, next template.HTML, err error) { return day.after(r) }
		}
		if content != nil {
			o.Questions, o.Reader = asks(content), "reader.css"
		}
		if deckWeb, err = reviewweb.New(deck, shell, o); err != nil {
			return nil, err
		}
		features = append(features, deck, reviewapi.New(deck), deckWeb)
	}
	var newPath string
	var onWay func(r *http.Request) (template.HTML, error)
	if has("path") {
		y := ways{content, known, exercises}
		o := pathweb.Options{Cards: cards, Search: y.search, Places: y.places, Page: libraryweb.Item, Starts: starts, Report: report}
		if known != nil {
			o.Ask, o.Say = y.ask, y.say
		}
		if groups != nil {
			o.Aside = groupweb.AboutChannel
		}
		if meetings != nil {
			meetWeb, err := meetweb.New(meetings, shell, meetweb.Options{URL: opt.URL, Home: path.PlanURL})
			if err != nil {
				return nil, err
			}
			o.Meetings, o.Next, day.meetings = meetweb.URL, meetWeb.Next, meetWeb.Today
			around.meetings = meetWeb
			features = append(features, meetings, meetapi.New(meetings), meetWeb)
		}
		pathWeb, err := pathweb.New(paths, shell, o)
		if err != nil {
			return nil, err
		}
		newPath, show[ref.Path], onWay, whose.pathWeb = "/paths/new", pathWeb.Inspect, pathWeb.Learning, pathWeb
		features = append(features, paths, pathapi.New(paths), pathWeb)
	}
	if has("library") {
		reading := func(r *http.Request) (template.HTML, error) { return contentWeb.Reading(r) }
		on := libraryweb.Options{Note: newNote, Path: newPath, Posts: postsAbout}
		if postsAbout != nil {
			on.Write = newPost
		}
		if has("note") {
			on.Notes = noteWeb.Margin
		}
		if deckWeb != nil {
			on.Card = deckWeb.Button
		}
		if has("blog") {
			on.Articles = blogWeb.About
		}
		if has("tag") {
			on.Follow = tagWeb.Button
			on.Close = book.close(tags, tagged, cards, accounts.People, pages)
		}
		if has("discuss") {
			on.Questions, on.Talks, on.Errors = discussWeb.Box, discussWeb.Prompts, discussWeb.Errors
		}
		if has("practice") {
			o := practiceweb.Options{Cards: cards, Page: libraryweb.Item, Starts: starts, Next: func(r *http.Request, concepts, not []ref.Ref) (string, error) { return day.give(r, concepts, not) }}
			if known != nil {
				o.Changed = day.changed(content)
			}
			if has("discuss") {
				o.After = discussWeb.Proofs
			}
			practiceWeb, err := practiceweb.New(exercises, shell, o)
			if err != nil {
				return nil, err
			}
			on.Practice, on.Tries, on.Untried = practiceWeb.Work, practiceWeb.Tries, untried(exercises)
			features = append(features, exercises, practiceapi.New(exercises), practiceWeb)
		}
		if has("progress") {
			o := progressweb.Options{Cards: cards, Volumes: volumes(content), Books: reading, Work: did.diary}
			if exercises != nil {
				o.Tried = exercises.Tried
			}
			if days != nil {
				week := rhythmweb.Options{}
				if shown != nil {
					week.Share = lesson.address(share.Week, ref.Ref{})
				}
				daysWeb, err := rhythmweb.New(days, shell, week)
				if err != nil {
					return nil, err
				}
				o.Days = daysWeb.Part
				features = append(features, days, rhythmapi.New(days), daysWeb)
			}
			progressWeb, err := progressweb.New(known, shell, o)
			if err != nil {
				return nil, err
			}
			finish := ends{known: progressWeb, notes: noteWeb, cards: deckWeb}
			switch {
			case shown != nil:
				on.Tell = func(book ref.Ref) string { return lesson.address(share.Book, book) }
				finish.books, finish.tell = content, func(first ref.Ref) string { return lesson.address(share.Chapter, first) }
			case posts != nil:
				finish.books, finish.tell = content, func(first ref.Ref) string { return postweb.Write(post.Finished, first, "") }
			}
			if has("group") && groups.Goals() {
				finish.friend = func(r *http.Request, section ref.Ref) (string, error) {
					return guests{groups, contentWeb}.friend(r, section)
				}
			}
			on.Finish, on.Finished, on.State = finish.finish, progressWeb.Finished, progressWeb.State
			on.Tiles, on.Learner = tiles(known), learner(known)
			features = append(features, known, progressapi.New(known), progressWeb)
		}
		if wanted != nil {
			o := wantweb.Options{
				Alone: opt.Single, Cards: cards, Paths: onWay, Search: ways{content, known, exercises}.search, Books: "/library",
				Covers: func(r *http.Request, things []ref.Ref) (map[ref.Ref]ui.Cover, error) {
					return contentWeb.Covers(r, things)
				},
				Next:    func(r *http.Request) (template.HTML, error) { return contentWeb.Next(r) },
				Friends: mates{accounts, groups}.list,
			}
			if known != nil {
				o.Learning = func(r *http.Request) (template.HTML, error) { return contentWeb.Learning(r) }
				o.Ready = wish.ready
			}
			if wantWeb, err = wantweb.New(wanted, shell, o); err != nil {
				return nil, err
			}
			on.Want, on.Learned, whose.wantWeb = wish.button(wantWeb), wantWeb.Learned, wantWeb
			features = append(features, wanted, wantapi.New(wanted), wantWeb)
		}
		if contentWeb, err = libraryweb.New(content, shell, on); err != nil {
			return nil, err
		}
		whose.books = contentWeb
		features = append(features, content, contentWeb)
	}
	if study {
		day.books = contentWeb
		if groups != nil {
			day.circles = func(r *http.Request) (template.HTML, error) { return groupWeb.Today(r) }
			if groups.Goals() {
				day.groups = groups
			}
		}
		habits = habit{day, lesson, accounts, groups}
		features = append(features, day)
	}
	if has("group") {
		o := groupweb.Options{Find: accounts.Find, URL: opt.URL, Report: report, SignUp: joining}
		if look.Share != "" {
			o.Sheet = func(r *http.Request, code string) (string, *ui.Preview, error) { return shareWeb.Invite(r, code) }
		}
		if has("chat") {
			o.Places, o.Settings = doors(talk), map[string]string{talks.Name: chatweb.SettingsPage}
			o.Hooks = hooks
		}
		if questions != nil {
			o.Places = boards(o.Places)
		}
		if shared != nil {
			o.Places = placed(o.Places, racks.Name, shelfweb.URL)
		}
		if posts != nil {
			o.Places = placed(o.Places, bulletins.Name, postweb.NewsURL)
		}
		if paths != nil {
			o.Places = placed(o.Places, schedules.Name, path.PlanURL)
		}
		o.News = around.news
		if groups.Goals() {
			o.Reading = together{contentWeb, known, days}
			if has("chat") {
				o.Room = door
			}
		}
		if studies != nil {
			o.Study = func(r *http.Request, group id.ID) (template.HTML, error) { return roomWeb.Line(r, group) }
			o.Now = func(r *http.Request, group id.ID) (template.HTML, error) { return roomWeb.Now(r, group) }
		}
		if groupWeb, err = groupweb.New(groups, shell, o); err != nil {
			return nil, err
		}
		features = append(features, groups, groupapi.New(groups, accounts.Find), groupWeb)
	}
	if shared != nil {
		o := shelfweb.Options{Own: give.own, Card: give.card, Opened: opened, Report: report, Aside: groupweb.AboutChannel}
		if questions != nil {
			o.Comments = func(r *http.Request, entry ref.Ref) (template.HTML, error) { return discussWeb.Comments(r, entry, "") }
		}
		if shelfWeb, err = shelfweb.New(shared, shell, o); err != nil {
			return nil, err
		}
		features = append(features, shared, shelfapi.New(shared, shelfapi.Options{Word: shell.WordIn, Opened: opened}), shelfWeb)
	}
	if letters != nil {
		letterWeb, err := directweb.New(letters, shell, directweb.Options{Find: accounts.Find, Open: chatweb.URL, Max: chat.MaxText, Settings: chatweb.SettingsPage, Report: report, Send: func(ctx context.Context, v access.Viewer, space id.ID, text, nonce string) error {
			_, err := talk.Send(ctx, v, space, chat.Draft{Text: text, Nonce: nonce})
			return err
		}})
		if err != nil {
			return nil, err
		}
		features = append(features, letters, directapi.New(letters, accounts.Find), letterWeb)
	}
	if has("chat") {
		o := chatweb.Options{Above: above(groups), About: aside, URL: opt.URL, Opened: opened, Report: report}
		if contentWeb != nil {
			o.Chapter = chapters(contentWeb)
		}
		if groups != nil && groups.Goals() {
			o.Room = reads(groups)
		}
		chatWeb, err := chatweb.New(talk, shell, o)
		if err != nil {
			return nil, err
		}
		around.talks = chatWeb
		features = append(features, talk, chatapi.New(talk), chatWeb)
	}
	if studies != nil {
		x := desk{groups: groups, next: groupWeb.Next, talks: around.talks, pages: map[string]string{}}
		for doing, page := range map[string][2]string{room.Read: {"library", "/library"}, room.Cards: {"review", "/review"}, room.Exercises: {"practice", "/practice"}, room.Notes: {"note", "/notes"}} {
			if has(page[0]) {
				x.pages[doing] = page[1]
			}
		}
		o := roomweb.Options{Doings: x.doings(), Go: x.page, Insecure: opt.Insecure}
		if has("chat") {
			o.Talk = x.talk
		}
		if roomWeb, err = roomweb.New(studies, shell, o); err != nil {
			return nil, err
		}
		features = append(features, studies, roomapi.New(studies), roomWeb)
	}
	if look.Share != "" {
		o := shareweb.Options{Cards: cards, Poster: sharing.card, URL: opt.URL, Site: sharing.site, Networks: networks, Find: located(cards)}
		if has("group") {
			come := guests{groups: groups}
			if groups.Goals() {
				come.books = contentWeb
			}
			o.Invites = come.invite
		}
		if posts != nil {
			o.Post = tell
		}
		if has("chat") {
			o.Near = company{groups, letters}.places
		}
		if letters != nil {
			o.Message = directweb.Page + "/new" + said
		}
		if shown != nil {
			o.Own = &shareweb.Cards{Links: shown, Learned: lesson.learned, SignUp: joining, Follows: accounts.Following, Report: report}
			if wantWeb != nil {
				o.Own.Want = wantWeb.Wants
			}
			features = append(features, shown, shareapi.New(shown))
		}
		if wantWeb != nil && wanted.Sends() {
			o.Send = send
		}
		if shareWeb, err = shareweb.New(shell, o); err != nil {
			return nil, err
		}
		features = append(features, shareWeb)
	}
	if has("search") {
		searchWeb, err := searchweb.New(finder, shell)
		if err != nil {
			return nil, err
		}
		features = append(features, finder, searchapi.New(finder), searchWeb)
	}
	if bell != nil {
		o := notifyweb.Options{Address: accounts.Address, AddMail: "/settings/mail", Followers: "/settings/people?list=followers", Waiting: "/settings/people?list=waiting", Decisions: "/moderation", Sent: "/learn#offers"}
		bellWeb, err := notifyweb.New(bell, shell, o)
		if err != nil {
			return nil, err
		}
		features = append(features, bell, notifyapi.New(bell), bellWeb)
	}
	if has("moderate") {
		moderateWeb, err = moderateweb.New(moderators, shell, moderateweb.Options{
			People: accounts.Anybody, Cards: cards, Show: show,
			Closed: func(r *http.Request, handle, password string) (id.ID, error) {
				return accounts.Closed(r.Context(), handle, password, accountapi.Device(r.Context(), r.UserAgent()))
			},
		})
		if err != nil {
			return nil, err
		}
		features = append(features, moderators, moderateapi.New(moderators), moderateWeb)
	}

	app, err = learn3.New(learn3.Config{
		DB: opt.DB, Log: opt.Log, Name: opt.Name, Version: opt.Version,
		HTTP: httpx.Options{Authenticate: who(accountAPI, shell), ErrorPage: shell.ErrorPage, Proxies: opt.Proxies, Limit: opt.Limit},
	}, append(features, home{web: pages, accounts: accounts, start: start, books: contentWeb, notes: notes != nil, talks: questions != nil || posts != nil})...)
	if err != nil {
		return nil, err
	}
	return &Site{app, accounts, content, questions, finder, sender, habits}, nil
}

// tab is a list of the texts of a person, or of the texts with a tag.
type tab struct {
	key  string                        // its name in the address: posts, articles or questions
	has  func() (bool, error)          // whether it has something. A tab without it is always there
	show func() (template.HTML, error) // the list
	area bool                          // the list needs an area around it, because the page has no white sheet
}

func (x tab) list() (template.HTML, error) {
	list, err := x.show()
	if err != nil || !x.area {
		return list, err
	}
	return `<div class="area">` + list + `</div>`, nil
}

// tabs joins such lists. Each list has pages, so a page shows only one of them. A tab is there when it has something. One tab alone has no bar.
type tabs []tab

func (t tabs) show(r *http.Request, web *ui.Web) (template.HTML, error) {
	show := r.URL.Query().Get("show")
	at := 0
	var shown tabs
	for _, x := range t {
		has := x.has == nil || x.key == show
		if !has {
			var err error
			if has, err = x.has(); err != nil {
				return "", err
			}
		}
		if has {
			if x.key == show {
				at = len(shown)
			}
			shown = append(shown, x)
		}
	}
	if len(shown) == 0 {
		return "", nil
	}
	if len(shown) == 1 {
		return shown[0].list()
	}
	list, err := shown[at].list()
	if err != nil {
		return "", err
	}
	list = template.HTML(strings.TrimSpace(string(list))) //nolint:gosec // it is the HTML of the other feature
	if list == "" && show == "" && !r.URL.Query().Has("before") {
		// A person who writes only articles has them on the page at once.
		at = 1
		if list, err = shown[at].list(); err != nil {
			return "", err
		}
	}
	d := struct {
		Keys []string
		Here string
		List template.HTML

		Parts bool // the tabs are between the areas of a page
	}{Here: shown[at].key, List: list, Parts: slices.ContainsFunc(t, func(x tab) bool { return x.area })}
	for _, x := range shown {
		d.Keys = append(d.Keys, x.key)
	}
	return web.Part(r, "tabs", d)
}

// subject is the subject of a reference that does not name one.
const subject = "math"

// subjects has the subjects that a site can have.
var subjects = []string{subject, "physics", "chemistry", "biology"}

// who finds the person of a request. Someone who chose no language in the settings has the one that the browser asks for, so that the cards on a page are in the language of the page.
func who(accounts *accountapi.API, shell *ui.UI) func(*http.Request) (access.Viewer, error) {
	return func(r *http.Request) (access.Viewer, error) {
		v, err := accounts.Authenticate(r)
		if v.Lang == "" {
			v.Lang = shell.Asked(r)
		}
		return v, err
	}
}
