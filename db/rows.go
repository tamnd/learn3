package db

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"iter"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tamnd/learn3/errs"
)

type list struct{ v any }

// List makes a slice of ids, integers or texts one parameter, for {{in ids}}, {{in texts}} and {{rows ids}}.
func List[S ~[]E, E ~int64 | ~string](s S) any { return list{plain(s)} }

func plain[S ~[]E, E ~int64 | ~string](s S) any {
	var zero E
	if reflect.TypeOf(zero).Kind() == reflect.String {
		out := make([]string, len(s))
		for i, v := range s {
			out[i] = reflect.ValueOf(v).String()
		}
		return out
	}
	out := make([]int64, len(s))
	for i, v := range s {
		out[i] = reflect.ValueOf(v).Int()
	}
	return out
}

// args makes each parameter an int64, a float64, a string or bytes. So both drivers see the same types.
func (t *Tx) args(args []any) ([]any, error) {
	out := make([]any, len(args))
	for i, a := range args {
		v, err := t.arg(a)
		if err != nil {
			return nil, fmt.Errorf("db: parameter %d: %w", i+1, err)
		}
		out[i] = v
	}
	return out, nil
}

func (t *Tx) arg(a any) (any, error) {
	switch a := a.(type) {
	case nil:
		return nil, nil
	case int64, float64, string, []byte:
		return a, nil
	case list:
		return t.db.dialect.List(a.v)
	case time.Time:
		return Millis(a), nil
	case driver.Valuer:
		return a.Value()
	}
	v := reflect.ValueOf(a)
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return int64(1), nil
		}
		return int64(0), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil
	case reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return int64(v.Uint()), nil
	case reflect.Float32, reflect.Float64:
		return v.Float(), nil
	case reflect.String:
		return v.String(), nil
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return v.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("the type %T is not supported", a)
}

// Millis returns the stored form of a time. The zero time is 0.
func Millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// Rows runs a query and returns its rows one by one. T is a struct, or a single value for a query with one column.
//
// A column goes to the field with the tag `db:"name"`, or to the field whose name in lower case with underscores is the name of the column. Fields of embedded structs count as fields of T.
func (t *Tx) Rows[T any](query string, args ...any) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		a, err := t.args(args)
		if err != nil {
			yield(zero, err)
			return
		}
		rows, err := t.tx.QueryContext(t.ctx, t.db.rewrite(query), a...)
		if err != nil {
			yield(zero, t.fail(query, err))
			return
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			yield(zero, t.fail(query, err))
			return
		}
		p, err := planFor(reflect.TypeFor[T](), cols)
		if err != nil {
			yield(zero, fmt.Errorf("%w in %q", err, strings.Join(strings.Fields(query), " ")))
			return
		}
		dest := make([]any, len(cols))
		for rows.Next() {
			var v T
			p.fill(reflect.ValueOf(&v).Elem(), dest)
			if err := rows.Scan(dest...); err != nil {
				yield(zero, t.fail(query, err))
				return
			}
			if !yield(v, nil) {
				// Postgres can send an error after some rows, and the transaction is broken then.
				if err := rows.Close(); err != nil {
					t.lost = t.fail(query, err)
				}
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(zero, t.fail(query, err))
		}
	}
}

// All returns all rows of a query.
func (t *Tx) All[T any](query string, args ...any) ([]T, error) {
	key, keeps := t.asks[T](query, true, args)
	if keeps {
		if had, ok := t.open.kept[key].([]T); ok {
			return slices.Clone(had), nil
		}
	}
	var out []T
	for v, err := range t.Rows[T](query, args...) {
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if keeps && len(out) <= keepRows {
		t.open.kept[key] = slices.Clone(out)
	}
	return out, nil
}

// One returns the first row of a query. With no row, the error is of the kind errs.NotFound.
func (t *Tx) One[T any](query string, args ...any) (T, error) {
	key, keeps := t.asks[T](query, false, args)
	if keeps {
		if had, ok := t.open.kept[key].(T); ok {
			return had, nil
		}
	}
	var out T
	err := errs.New(errs.NotFound, "not found")
	for v, e := range t.Rows[T](query, args...) {
		out, err = v, e
		break
	}
	if t.lost != nil {
		return out, t.lost
	}
	if keeps && err == nil {
		t.open.kept[key] = out
	}
	return out, err
}

// plan says where each column goes.
type plan struct {
	single bool
	fields [][]int
}

type planKey struct {
	t    reflect.Type
	cols string
}

var plans sync.Map

func planFor(t reflect.Type, cols []string) (*plan, error) {
	key := planKey{t, strings.Join(cols, ",")}
	if p, ok := plans.Load(key); ok {
		return p.(*plan), nil
	}
	p, err := newPlan(t, cols)
	if err != nil {
		return nil, err
	}
	plans.Store(key, p)
	return p, nil
}

var (
	timeType    = reflect.TypeFor[time.Time]()
	scannerType = reflect.TypeFor[sql.Scanner]()
)

func newPlan(t reflect.Type, cols []string) (*plan, error) {
	if t.Kind() != reflect.Struct || t == timeType || reflect.PointerTo(t).Implements(scannerType) {
		if len(cols) != 1 {
			return nil, fmt.Errorf("db: %d columns for one value of type %s", len(cols), t)
		}
		return &plan{single: true}, nil
	}
	byName := map[string][]int{}
	for _, f := range reflect.VisibleFields(t) {
		if !f.IsExported() {
			continue
		}
		name, ok := f.Tag.Lookup("db")
		if f.Anonymous && !ok {
			continue // its fields are in the list too
		}
		if !ok {
			name = snake(f.Name)
		}
		if name != "-" {
			byName[name] = f.Index
		}
	}
	p := &plan{fields: make([][]int, len(cols))}
	for i, c := range cols {
		ix, ok := byName[c]
		if !ok {
			return nil, fmt.Errorf("db: the type %s has no field for the column %q", t, c)
		}
		p.fields[i] = ix
	}
	return p, nil
}

func (p *plan) fill(v reflect.Value, dest []any) {
	if p.single {
		dest[0] = target(v)
		return
	}
	for i, ix := range p.fields {
		dest[i] = target(v.FieldByIndex(ix))
	}
}

func target(v reflect.Value) any {
	if v.Type() == timeType {
		return millis{v.Addr().Interface().(*time.Time)}
	}
	return v.Addr().Interface()
}

// millis reads a time from an integer column.
type millis struct{ t *time.Time }

func (m millis) Scan(v any) error {
	n, ok := v.(int64)
	if !ok {
		return fmt.Errorf("a time in a column of type %T", v)
	}
	if n == 0 {
		*m.t = time.Time{}
	} else {
		*m.t = time.UnixMilli(n).UTC()
	}
	return nil
}

// snake turns "HTMLVersion" into "html_version" and "AudID" into "aud_id".
func snake(s string) string {
	var b strings.Builder
	r := []rune(s)
	for i, c := range r {
		if unicode.IsUpper(c) {
			if i > 0 && (!unicode.IsUpper(r[i-1]) || i+1 < len(r) && unicode.IsLower(r[i+1])) {
				b.WriteByte('_')
			}
			c = unicode.ToLower(c)
		}
		b.WriteRune(c)
	}
	return b.String()
}
