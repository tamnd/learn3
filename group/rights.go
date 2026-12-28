package group

import (
	"encoding/json/v2"
	"errors"
	"slices"
)

// Rights is a set of things that a member may do.
type Rights uint32

// The rights. A group can use the ones for texts only when the program has features with channels.
const (
	View           Rights = 1 << iota // see a channel. Without it, a person can do nothing there
	History                           // read what came before the person joined
	Write                             // write in a topic
	StartTopic                        // start a topic or a thread
	React                             // use reactions
	AddFiles                          // add pictures and files
	MentionAll                        // write to everybody at once
	MoveTopics                        // move messages to another topic
	Resolve                           // mark the topics of others as done
	Pin                               // keep a message at the top
	DeleteOthers                      // delete the texts of others
	CloseThreads                      // stop the answers to a thread
	EditPlan                          // change the plan and the meetings
	SeeProgress                       // see what each member did in the plan
	Invite                            // make links that let people in
	Accept                            // answer the people who ask to join
	Mute                              // stop a member from writing for a time
	Remove                            // take members out of the group
	ManageChannels                    // make and change channels
	ManageRoles                       // give roles to members, and change them
)

// All has all rights.
const All = ManageRoles<<1 - 1

var rightNames = []string{
	"view", "history", "write", "start-topic", "react", "add-files", "mention-all", "move-topics", "resolve", "pin",
	"delete-others", "close-threads", "edit-plan", "see-progress", "invite", "accept", "mute", "remove", "manage-channels", "manage-roles",
}

// Has reports whether the set has all of some rights.
func (r Rights) Has(some Rights) bool { return r&some == some }

// Names returns the names of the rights in the set, as "start-topic".
func (r Rights) Names() []string {
	out := []string{}
	for i, name := range rightNames {
		if r.Has(1 << i) {
			out = append(out, name)
		}
	}
	return out
}

// ParseRights returns the set with some names.
func ParseRights(names []string) (r Rights, err error) {
	for _, n := range names {
		i := slices.Index(rightNames, n)
		if i < 0 {
			return 0, errors.New("there is no right with this name")
		}
		r |= 1 << i
	}
	return r, nil
}

// MarshalJSON writes the names.
func (r Rights) MarshalJSON() ([]byte, error) { return json.Marshal(r.Names()) }

// UnmarshalJSON reads the names.
func (r *Rights) UnmarshalJSON(b []byte) error {
	var names []string
	err := json.Unmarshal(b, &names)
	if err == nil {
		*r, err = ParseRights(names)
	}
	return err
}

// Template says how a new group starts. A person can change all of it later, but nobody has to.
type Template string

// The templates.
const (
	Circle    Template = "circle"    // a study circle of some friends, who all may do almost everything
	Class     Template = "class"     // one teacher with students
	Community Template = "community" // many people who do not know each other
)

// Templates returns the templates, the smallest group first.
func Templates() []Template { return []Template{Circle, Class, Community} }

type start struct {
	door   Door
	rights Rights // of each member
	roles  []Role // the highest one first
	first  []first
}

// first is a channel of a new group. A group gets only the ones of the kinds that the program has.
type first struct {
	name, kind string
	quiet      bool // only people with a role write in it
}

const writer = View | History | Write | StartTopic | React | AddFiles

var starts = map[Template]start{
	Circle: {door: Hidden, rights: writer | MentionAll | MoveTopics | Resolve | Pin | EditPlan | Invite, first: []first{{"Plan", "plan", false}, {"Talk", "chat", false}, {"Notes", "shelf", false}}},
	Class: {door: Listed, rights: writer, roles: []Role{
		{Name: "Teacher", Place: 20, Rights: All},
		{Name: "Assistant", Place: 10, Rights: writer | MentionAll | MoveTopics | Resolve | Pin | DeleteOthers | CloseThreads | EditPlan | SeeProgress | Accept | Mute},
	}, first: []first{{"Announcements", "news", true}, {"Plan", "plan", false}, {"Questions", "forum", false}, {"Talk", "chat", false}}},
	Community: {door: Open, rights: writer, roles: []Role{
		{Name: "Moderator", Place: 10, Rights: writer | MentionAll | MoveTopics | Resolve | Pin | DeleteOthers | CloseThreads | Invite | Accept | Mute | Remove},
	}, first: []first{{"Announcements", "news", true}, {"Questions", "forum", false}, {"Talk", "chat", false}, {"Off topic", "chat", false}}},
}
