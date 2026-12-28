package groupweb

import (
	"net/http"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

type rolesData struct {
	groupData
	Roles []group.Role
}

// manages returns the group for a person who may change its roles.
func (a *Web) manages(r *http.Request) (groupData, error) {
	g, err := a.one(r)
	if err == nil && !g.MayRoles() {
		err = errs.New(errs.Denied, "you do not have the right to do this in the group")
	}
	return g, err
}

func (a *Web) roles(w http.ResponseWriter, r *http.Request) error {
	g, err := a.manages(r)
	if err != nil {
		return err
	}
	d := rolesData{groupData: g}
	if d.Roles, err = a.s.Roles(r.Context(), viewer(r), g.ID); err != nil {
		return err
	}
	return a.web.Show(w, r, "roles", d)
}

// box is one right in the form of a role.
type box struct {
	Name     string
	Has, Can bool
}

type roleData struct {
	groupData
	Role     group.Role // the zero value for a new one, and for the rights of all members
	All      bool       // the rights of all members
	Can      bool       // the viewer may change it
	Up, Down bool       // it can move
	Label    string     // the name in the form
	Boxes    []box
}

// everybody is the last part of the address of the rights of all members.
const everybody = "members"

// At is where the form goes to.
func (d roleData) At() string {
	at := d.URL() + "/roles"
	switch {
	case d.All:
		return at + "/" + everybody
	case d.Role.ID != 0:
		return at + "/" + d.Role.ID.String()
	}
	return at
}

// boxes fills the form with some rights. A viewer can change only the rights that they have.
func (a *Web) boxes(d *roleData, has group.Rights) {
	d.Boxes = nil
	for _, r := range a.s.Used().Each() {
		if d.All && r == group.ManageRoles {
			continue
		}
		d.Boxes = append(d.Boxes, box{r.Names()[0], has.Has(r), d.Can && d.Rights.Has(r)})
	}
}

// oneRole returns the form of the role in the address.
func (a *Web) oneRole(r *http.Request) (d roleData, err error) {
	if d.groupData, err = a.manages(r); err != nil {
		return d, err
	}
	name := r.PathValue("role")
	if name == "" || name == everybody {
		d.All, d.Can = name != "", true
		d.Role.Rights = d.Everybody
		if !d.All {
			d.Role.Rights = 0
		}
		a.boxes(&d, d.Role.Rights)
		return d, nil
	}
	x, err := id.Parse(name)
	if err != nil {
		return d, errPage
	}
	ctx, v := r.Context(), viewer(r)
	list, err := a.s.Roles(ctx, v, d.ID)
	if err != nil {
		return d, err
	}
	me, err := a.s.Member(ctx, v, d.ID, v.User)
	if err != nil {
		return d, err
	}
	can := func(i int) bool {
		return i >= 0 && i < len(list) && (d.Runs || len(me.Roles) > 0 && list[i].Place < me.Roles[0].Place)
	}
	for i, o := range list {
		if o.ID == x {
			d.Role, d.Label, d.Can = o, o.Name, can(i)
			d.Up, d.Down = d.Can && can(i-1), d.Can && can(i+1)
			a.boxes(&d, o.Rights)
			return d, nil
		}
	}
	return d, errPage
}

func (a *Web) rolePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneRole(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "role", d)
}

// role saves the form of a role, moves the role or deletes it. Without a role in the address it makes one.
func (a *Web) role(w http.ResponseWriter, r *http.Request) error {
	d, err := a.oneRole(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	ctx, v := r.Context(), viewer(r)
	switch do := f.Get("do"); do {
	case "up", "down":
		_, err = a.s.ChangeRole(ctx, v, d.ID, d.Role.ID, group.RoleChange{Move: group.Move(do)})
	case "delete":
		err = a.s.DeleteRole(ctx, v, d.ID, d.Role.ID)
	default:
		chosen, wrong := group.ParseRights(f["right"])
		if wrong != nil {
			return errPage
		}
		// The page does not show the other rights, so they stay as they are.
		shown := a.s.Used() & d.Rights
		rights := d.Role.Rights&^shown | chosen&shown
		d.Label = f.Get("name")
		switch {
		case d.All:
			err = a.s.SetRights(ctx, v, d.ID, rights)
		case d.Role.ID != 0:
			_, err = a.s.ChangeRole(ctx, v, d.ID, d.Role.ID, group.RoleChange{Name: &d.Label, Rights: &rights})
		default:
			_, err = a.s.MakeRole(ctx, v, d.ID, group.NewRole{Name: d.Label, Rights: rights})
		}
		if err != nil {
			a.boxes(&d, rights)
		}
	}
	if err != nil {
		return a.web.Fail(w, r, "role", d, err)
	}
	return to(w, r, d.URL()+"/roles?done=saved")
}

type recordData struct {
	groupData
	Acts []group.Act
	Next id.ID
}

func (a *Web) record(w http.ResponseWriter, r *http.Request) error {
	g, err := a.one(r)
	if err != nil {
		return err
	}
	before, _ := id.Parse(r.URL.Query().Get("before"))
	d := recordData{groupData: g}
	if d.Acts, d.Next, err = a.s.Record(r.Context(), viewer(r), g.ID, before); err != nil {
		return err
	}
	return a.web.Show(w, r, "record", d)
}
