package httpx

import (
	"encoding"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/errs"
)

// binder fills a request type.
//
//	type SaveReq struct {
//		ID       id.ID  `path:"id" json:"-"`
//		Revision int    `header:"If-Match" json:"-"`
//		Draft    bool   `query:"draft" json:"-"`
//		Title    string `json:"title"`
//	}
//
// The fields with "json" names come from the body. The other fields need json:"-", so that a body cannot set them.
//
// A route that takes a file has a field for the whole body instead:
//
//	Body io.Reader `body:"image/*" json:"-"`
type binder struct {
	fields []field
	body   bool
	raw    *field // the field for the whole body. Its name is the media type
}

type field struct {
	in, name string // "path", "query" or "header"
	index    []int
	t        reflect.Type
}

var textType = reflect.TypeFor[encoding.TextUnmarshaler]()

func newBinder(method, path string, t reflect.Type) (*binder, error) {
	b := &binder{}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("the request type %s is not a struct", t)
	}
	for _, f := range reflect.VisibleFields(t) {
		if !f.IsExported() || f.Anonymous {
			continue
		}
		in, name := "", ""
		for _, k := range []string{"path", "query", "header"} {
			if v, ok := f.Tag.Lookup(k); ok {
				in, name = k, v
			}
		}
		js := f.Tag.Get("json")
		if kind, ok := f.Tag.Lookup("body"); ok {
			if f.Type != reflect.TypeFor[io.Reader]() || js != "-" {
				return nil, fmt.Errorf("the field %s of %s has the whole body, so it needs the type io.Reader and json:\"-\"", f.Name, t)
			}
			b.raw = &field{name: kind, index: f.Index}
			continue
		}
		if in == "" {
			if js != "-" {
				b.body = true
			}
			continue
		}
		if js != "-" {
			return nil, fmt.Errorf("the field %s of %s comes from the %s and needs json:\"-\"", f.Name, t, in)
		}
		if in == "path" && !strings.Contains(path, "{"+name+"}") && !strings.Contains(path, "{"+name+"...}") {
			return nil, fmt.Errorf("the path has no {%s} for the field %s of %s", name, f.Name, t)
		}
		if !canSet(f.Type) && (in != "query" || f.Type.Kind() != reflect.Slice || !canSet(f.Type.Elem())) {
			return nil, fmt.Errorf("the field %s of %s has a type that a %s cannot fill", f.Name, t, in)
		}
		b.fields = append(b.fields, field{in, name, f.Index, f.Type})
	}
	if b.body && b.raw != nil {
		return nil, fmt.Errorf("%s has a field for the whole body and other fields from the body", t)
	}
	if (b.body || b.raw != nil) && (method == http.MethodGet || method == http.MethodDelete) {
		return nil, fmt.Errorf("%s has no body, but %s has body fields", method, t)
	}
	return b, checkNames(t)
}

func (b *binder) bind(r *http.Request, v reflect.Value) error {
	if b.body {
		if err := readBody(r, v.Addr().Interface()); err != nil {
			return err
		}
	}
	if b.raw != nil {
		v.FieldByIndex(b.raw.index).Set(reflect.ValueOf(Body(r)))
	}
	var query url.Values
	for _, f := range b.fields {
		var list []string
		switch f.in {
		case "path":
			list = []string{r.PathValue(f.name)}
		case "query":
			if query == nil {
				query = r.URL.Query()
			}
			list = query[f.name]
		case "header":
			// An ETag has quotes around it.
			if h := strings.Trim(r.Header.Get(f.name), `"`); h != "" {
				list = []string{h}
			}
		}
		if len(list) == 0 {
			continue
		}
		if err := setField(v.FieldByIndex(f.index), list); err != nil {
			if f.in == "path" {
				return errs.Wrap(errs.NotFound, err, "this page does not exist")
			}
			return &errs.Error{Kind: errs.Invalid, Field: f.name, Msg: "the value of " + f.name + " is not valid", Err: err}
		}
	}
	return nil
}

func readBody(r *http.Request, into any) error {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		return errs.New(errs.Invalid, "the body must have the type application/json")
	}
	err := json.UnmarshalRead(r.Body, into, json.RejectUnknownMembers(true))
	if err == nil {
		return nil
	}
	if err = tooLarge(err); errs.KindOf(err) == errs.TooLarge {
		return err
	}
	if sem, ok := errors.AsType[*json.SemanticError](err); ok {
		name := strings.ReplaceAll(strings.TrimPrefix(string(sem.JSONPointer), "/"), "/", ".")
		if errors.Is(err, json.ErrUnknownName) {
			return &errs.Error{Kind: errs.Invalid, Field: name, Msg: "the field " + name + " is not known", Err: err}
		}
		return &errs.Error{Kind: errs.Invalid, Field: name, Msg: "the value of " + name + " is not valid", Err: err}
	}
	if _, ok := errors.AsType[*jsontext.SyntacticError](err); ok || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errs.Wrap(errs.Invalid, err, "the body is not valid JSON")
	}
	return errs.Wrap(errs.Invalid, err, "the body cannot be read")
}

// tooLarge gives the error of a body with too many bytes its kind.
func tooLarge(err error) error {
	if big, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errs.Wrap(errs.TooLarge, err, "the request is larger than %d bytes", big.Limit)
	}
	return err
}

// Body returns the whole body of a request, for a file. When it is too large, the error of a read says so to the person who sent it.
func Body(r *http.Request) io.Reader { return body{r.Body} }

type body struct{ r io.Reader }

func (b body) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = tooLarge(err)
	}
	return n, err
}

func canSet(t reflect.Type) bool {
	if reflect.PointerTo(t).Implements(textType) {
		return true
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float64:
		return true
	}
	return false
}

func setField(v reflect.Value, list []string) error {
	if v.Kind() == reflect.Slice && !v.Addr().Type().Implements(textType) {
		// "kind=thread,article" and "kind=thread&kind=article" are the same.
		for _, s := range list {
			for part := range strings.SplitSeq(s, ",") {
				e := reflect.New(v.Type().Elem()).Elem()
				if err := set(e, part); err != nil {
					return err
				}
				v.Set(reflect.Append(v, e))
			}
		}
		return nil
	}
	return set(v, list[0])
}

func set(v reflect.Value, s string) error {
	if u, ok := v.Addr().Interface().(encoding.TextUnmarshaler); ok {
		return u.UnmarshalText([]byte(s))
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return err
		}
		v.SetBool(b)
	case reflect.Float64:
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		v.SetFloat(f)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(s, 10, v.Type().Bits())
		if err != nil {
			return err
		}
		v.SetUint(n)
	default:
		n, err := strconv.ParseInt(s, 10, v.Type().Bits())
		if err != nil {
			return err
		}
		v.SetInt(n)
	}
	return nil
}
