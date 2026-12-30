package ui

import (
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// words has the words of one package in one language. A word with forms has one text for each plural form of the language.
type words struct {
	tag    language.Tag
	texts  map[string]string
	forms  map[string]map[plural.Form]string
	errors map[string]string // from the English format to this language
}

var formNames = map[string]plural.Form{"zero": plural.Zero, "one": plural.One, "two": plural.Two, "few": plural.Few, "many": plural.Many, "other": plural.Other}

// readWords reads one TOML file for each language.
func readWords(files fs.FS) (map[string]*words, error) {
	list, err := fs.Glob(files, "*.toml")
	if err != nil {
		return nil, err
	}
	all := map[string]*words{}
	for _, name := range list {
		lang := strings.TrimSuffix(path.Base(name), ".toml")
		tag, err := language.Parse(lang)
		if err != nil {
			return nil, fmt.Errorf("ui: %s: %w", name, err)
		}
		var raw map[string]any
		if _, err := toml.DecodeFS(files, name, &raw); err != nil {
			return nil, fmt.Errorf("ui: %s: %w", name, err)
		}
		w := &words{tag, map[string]string{}, map[string]map[plural.Form]string{}, map[string]string{}}
		for key, v := range raw {
			switch v := v.(type) {
			case string:
				if strings.Contains(v, "%d") || strings.Contains(v, "%s") {
					return nil, fmt.Errorf("ui: %s: %s must have {0} as the place of an argument", name, key)
				}
				w.texts[key] = v
			case map[string]any:
				if err := w.table(key, v); err != nil {
					return nil, fmt.Errorf("ui: %s: %w", name, err)
				}
			default:
				return nil, fmt.Errorf("ui: %s: %s is not a text", name, key)
			}
		}
		all[lang] = w
	}
	return all, sameKeys(all)
}

func (w *words) table(key string, v map[string]any) error {
	forms := map[plural.Form]string{}
	for k, text := range v {
		s, ok := text.(string)
		if !ok {
			return fmt.Errorf("%s.%s is not a text", key, k)
		}
		if key == "errors" {
			w.errors[k] = s
			continue
		}
		f, ok := formNames[k]
		if !ok {
			return fmt.Errorf("%s.%s is not a plural form", key, k)
		}
		forms[f] = s
	}
	if key == "errors" {
		return nil
	}
	// Try enough numbers to meet every form that the language has for whole numbers.
	for n := range 200 {
		if f := plural.Cardinal.MatchPlural(w.tag, n, 0, 0, 0, 0); forms[f] == "" {
			return fmt.Errorf("%s has no text for the number %d", key, n)
		}
	}
	w.forms[key] = forms
	return nil
}

// sameKeys returns an error when a word is missing in one language.
func sameKeys(all map[string]*words) error {
	var list []error
	for a, wa := range all {
		for b, wb := range all {
			for key := range wa.texts {
				if _, ok := wb.texts[key]; !ok {
					list = append(list, fmt.Errorf("ui: the word %s is in %s and not in %s", key, a, b))
				}
			}
			for key := range wa.forms {
				if _, ok := wb.forms[key]; !ok {
					list = append(list, fmt.Errorf("ui: the word %s is in %s and not in %s", key, a, b))
				}
			}
		}
	}
	return errors.Join(list...)
}

func (w *words) has(key string) bool { return w.texts[key] != "" || w.forms[key] != nil }

var place = regexp.MustCompile(`\{(\d)\}`)

// say returns a word. {0} is the first argument. When the word has forms, the first argument is the number that chooses one. When an argument is HTML, the result is HTML, and the word and the other arguments are escaped.
func (w *words) say(key string, args ...any) (any, error) {
	text, ok := w.texts[key]
	if forms := w.forms[key]; forms != nil {
		if len(args) == 0 {
			return nil, fmt.Errorf("ui: the word %s needs a number", key)
		}
		n, isInt := args[0].(int)
		if !isInt {
			return nil, fmt.Errorf("ui: the word %s needs a number of the type int, not %T", key, args[0])
		}
		text, ok = forms[plural.Cardinal.MatchPlural(w.tag, max(n, -n)%1_000_000, 0, 0, 0, 0)], true
	}
	if !ok {
		return nil, fmt.Errorf("ui: there is no word %s", key)
	}
	rich := false
	for _, a := range args {
		if _, ok := a.(template.HTML); ok {
			rich = true
		}
	}
	if rich {
		text = html.EscapeString(text)
	}
	text = place.ReplaceAllStringFunc(text, func(m string) string {
		i, _ := strconv.Atoi(m[1:2])
		if i >= len(args) {
			return m
		}
		switch a := args[i].(type) {
		case template.HTML:
			return string(a)
		case int:
			return w.number(a)
		default:
			if rich {
				return html.EscapeString(fmt.Sprint(a))
			}
			return fmt.Sprint(a)
		}
	})
	if rich {
		return template.HTML(text), nil //nolint:gosec // the word and all arguments that are not HTML are escaped above
	}
	return text, nil
}

func (w *words) number(n int) string { return message.NewPrinter(w.tag).Sprint(number.Decimal(n)) }

// must is for the words of the shell, which a test reads in each language.
func (w *words) must(key string, args ...any) string {
	v, err := w.say(key, args...)
	if err != nil {
		return key
	}
	return fmt.Sprint(v)
}

// date returns a day, as "2 January 2026".
func (w *words) date(t time.Time) string {
	return w.must("date", strconv.Itoa(t.Day()), w.must("month_"+strconv.Itoa(int(t.Month()))), strconv.Itoa(t.Year()))
}

// month returns a month with its year, as "January 2026".
func (w *words) month(t time.Time) string {
	return w.must("month_year", w.must("month_"+strconv.Itoa(int(t.Month()))), strconv.Itoa(t.Year()))
}

// short returns a time as the line over a post has it: "5m", "2h", "3d", and then the day.
func (w *words) short(t, now time.Time) string {
	switch d := now.Sub(t); {
	case d >= 0 && d < time.Minute:
		return w.must("now")
	case d >= 0 && d < time.Hour:
		return w.must("short_minutes", int(d/time.Minute))
	case d >= 0 && d < 24*time.Hour:
		return w.must("short_hours", int(d/time.Hour))
	case d >= 0 && d < 7*24*time.Hour:
		return w.must("short_days", int(d/(24*time.Hour)))
	case t.Year() == now.Year():
		return w.must("short_date", strconv.Itoa(t.Day()), w.must("month_"+strconv.Itoa(int(t.Month()))))
	}
	return w.date(t)
}

// ago returns a time in short words: how long ago for a week, and then the day.
func (w *words) ago(t, now time.Time) string {
	switch d := now.Sub(t); {
	case d < 0, d >= 7*24*time.Hour:
		return w.date(t)
	case d < time.Minute:
		return w.must("now")
	case d < time.Hour:
		return w.must("minutes", int(d/time.Minute))
	case d < 24*time.Hour:
		return w.must("hours", int(d/time.Hour))
	default:
		return w.must("days", int(d/(24*time.Hour)))
	}
}
