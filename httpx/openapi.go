package httpx

import (
	"cmp"
	"encoding"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type object = map[string]any

// OpenAPI returns the OpenAPI 3.1 document of the JSON routes. It comes from the Go types, so it cannot differ from the code.
func (m *Mux) OpenAPI(title, version string) ([]byte, error) {
	s := &schemas{done: map[string]object{}, types: map[string]reflect.Type{}}
	paths := object{}
	for _, r := range m.routes {
		if !r.json {
			continue
		}
		path := strings.ReplaceAll(strings.ReplaceAll(r.path, "...}", "}"), "{$}", "")
		p, ok := paths[path].(object)
		if !ok {
			p = object{}
			paths[path] = p
		}
		p[strings.ToLower(r.method)] = s.operation(r)
	}
	problem := s.of(reflect.TypeFor[Problem]())
	doc := object{
		"openapi": "3.1.0",
		"info":    object{"title": title, "version": version},
		"paths":   paths,
		"components": object{
			"schemas":         s.done,
			"securitySchemes": object{"token": object{"type": "http", "scheme": "bearer"}},
			"responses":       object{"Problem": object{"description": "An error", "content": object{"application/problem+json": object{"schema": problem}}}},
		},
	}
	return json.Marshal(doc, json.Deterministic(true), jsontext.WithIndent("  "))
}

func (s *schemas) operation(r *route) object {
	op := object{}
	if r.summary != "" {
		op["summary"] = r.summary
	}
	if r.scope != "" {
		op["security"] = []object{{"token": []string{r.scope}}}
	}
	var params []object
	for _, f := range r.bind.fields {
		params = append(params, object{"in": f.in, "name": f.name, "required": f.in == "path", "schema": s.of(f.t)})
	}
	if r.once {
		params = append(params, object{"in": "header", "name": onceHeader, "required": false, "schema": object{"type": "string", "maxLength": onceMax},
			"description": "A name that you make for this request. The same request with the same name gives the first answer again for 24 hours"})
	}
	if params != nil {
		op["parameters"] = params
	}
	if r.bind.body {
		op["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": s.of(r.req)}}}
	}
	if raw := r.bind.raw; raw != nil {
		op["requestBody"] = object{"required": true, "content": object{raw.name: object{"schema": object{"type": "string", "format": "binary"}}}}
	}
	good := object{"description": http.StatusText(r.status)}
	if r.status != http.StatusNoContent {
		good["content"] = object{"application/json": object{"schema": s.of(r.resp)}}
	}
	op["responses"] = object{strconv.Itoa(r.status): good, "default": object{"$ref": "#/components/responses/Problem"}}
	return op
}

type schemas struct {
	done  map[string]object
	types map[string]reflect.Type
}

var (
	timeType  = reflect.TypeFor[time.Time]()
	valueType = reflect.TypeFor[jsontext.Value]()
	marshaler = reflect.TypeFor[encoding.TextMarshaler]()
)

func isText(t reflect.Type) bool {
	return t.Implements(marshaler) || reflect.PointerTo(t).Implements(marshaler)
}

func (s *schemas) of(t reflect.Type) object {
	switch {
	case t == timeType:
		return object{"type": "string", "format": "date-time"}
	case t == valueType:
		return object{}
	case isText(t):
		return object{"type": "string"}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return s.of(t.Elem())
	case reflect.String:
		return object{"type": "string"}
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.Float32, reflect.Float64:
		return object{"type": "number"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return object{"type": "integer"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return object{"type": "string", "contentEncoding": "base64"}
		}
		return object{"type": "array", "items": s.of(t.Elem())}
	case reflect.Map:
		return object{"type": "object", "additionalProperties": s.of(t.Elem())}
	case reflect.Struct:
		if t.Name() == "" {
			return s.fields(t)
		}
		name := s.name(t)
		if _, ok := s.done[name]; !ok {
			s.done[name] = object{} // stops a type that contains itself
			s.done[name] = s.fields(t)
		}
		return object{"$ref": "#/components/schemas/" + name}
	}
	return object{}
}

var notName = regexp.MustCompile(`[^A-Za-z0-9]+`)
var pathOf = regexp.MustCompile(`[\w./-]*\.`)

// name returns "Note" for note.Note, and "note.Note" for a second type with the same name.
func (s *schemas) name(t reflect.Type) string {
	short := strings.Trim(notName.ReplaceAllString(pathOf.ReplaceAllString(t.Name(), ""), "_"), "_")
	for _, n := range []string{short, notName.ReplaceAllString(t.String(), "_")} {
		if old, ok := s.types[n]; !ok || old == t {
			s.types[n] = t
			return n
		}
	}
	panic(fmt.Sprintf("httpx: two types have the name %s", t))
}

func (s *schemas) fields(t reflect.Type) object {
	props, need := object{}, []string{}
	for _, f := range jsonFields(t) {
		props[f.name] = s.of(f.t)
		if !f.optional {
			need = append(need, f.name)
		}
	}
	o := object{"type": "object", "properties": props}
	if len(need) > 0 {
		slices.Sort(need)
		o["required"] = need
	}
	return o
}

type jsonField struct {
	name     string
	goName   string
	t        reflect.Type
	optional bool
	tagged   bool
}

func jsonFields(t reflect.Type) []jsonField {
	var out []jsonField
	for i := range t.NumField() {
		f := t.Field(i)
		tag, tagged := f.Tag.Lookup("json")
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			out = append(out, jsonFields(f.Type)...)
			continue
		}
		if !f.IsExported() || tag == "-" {
			continue
		}
		out = append(out, jsonField{cmp.Or(name, f.Name), f.Name, f.Type, strings.Contains(opts, "omit"), tagged && name != ""})
	}
	return out
}

var lower = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// checkNames reports a field in t, or in a type inside t, that has no JSON name in lower case.
func checkNames(t reflect.Type) error { return checkType(t, map[reflect.Type]bool{}) }

func checkType(t reflect.Type, seen map[reflect.Type]bool) error {
	if seen[t] || t == timeType || t == valueType || isText(t) {
		return nil
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return checkType(t.Elem(), seen)
	case reflect.Struct:
		for _, f := range jsonFields(t) {
			if !f.tagged || !lower.MatchString(f.name) {
				return fmt.Errorf("the field %s of %s needs a JSON name in lower case", f.goName, t)
			}
			if err := checkType(f.t, seen); err != nil {
				return err
			}
		}
	}
	return nil
}
