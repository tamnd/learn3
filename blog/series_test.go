package blog

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// part makes a public article in a series.
func (w *world) part(series, title string) Draft {
	w.t.Helper()
	return w.publish(w.must(w.Create(w.ctx, kim, Change{Title: &title, Text: new("Words."), Series: &series})))
}

// steps returns the titles of the public articles of a series.
func (w *world) steps(v access.Viewer, name string) string {
	w.t.Helper()
	x, err := w.NamedSeries(w.ctx, v, "person1", name)
	if err != nil {
		return errs.KindOf(err).String()
	}
	out := []string{x.Title}
	for _, a := range x.Articles {
		out = append(out, a.Title)
	}
	return strings.Join(out, ", ")
}

// place says where an article is in its series.
func (w *world) place(v access.Viewer, article id.ID) string {
	w.t.Helper()
	a, err := w.Read(w.ctx, v, article)
	if err != nil {
		w.t.Fatal(err)
	}
	if a.Part == nil {
		return "none"
	}
	out := fmt.Sprint(a.Part.N, "/", a.Part.Of)
	if a.Part.Before != nil {
		out += " after " + a.Part.Before.Title
	}
	if a.Part.Next != nil {
		out += " before " + a.Part.Next.Title
	}
	return out
}

func (w *world) arrange(set id.ID, c SeriesChange) Arrangement {
	w.t.Helper()
	x, err := w.Arrange(w.ctx, kim, set, c)
	if err != nil {
		w.t.Fatal(err)
	}
	return x
}

func TestSeries(t *testing.T) {
	each(t, func(w *world) {
		a := w.create("One", "Words.")
		a = w.save(a, Change{Series: new("Ten days of rank")})
		w.is("a series without public articles", w.steps(kim, "ten-days-of-rank"), errs.KindOf(errNoSeries).String())
		a = w.publish(a)
		b, c := w.part("Ten days of rank", "Two"), w.part(" Ten  days of rank ", "Three")
		if a.SeriesID == 0 || a.SeriesID != b.SeriesID || b.SeriesID != c.SeriesID || c.Series != "Ten days of rank" {
			t.Fatalf("the series are %v %v %v %q", a.SeriesID, b.SeriesID, c.SeriesID, c.Series)
		}
		set := a.SeriesID
		w.is("the series", w.steps(visitor, "ten-days-of-rank"), "Ten days of rank, One, Two, Three")
		w.is("the first", w.place(visitor, a.ID), "1/3 before Two")
		w.is("the second", w.place(visitor, b.ID), "2/3 after One before Three")
		w.is("the last", w.place(visitor, c.ID), "3/3 after Two")

		// A private article is not counted, and its author still has it in the list.
		w.must(w.Unpublish(w.ctx, kim, b.ID))
		w.is("the last", w.place(visitor, c.ID), "2/2 after One")
		if x, err := w.Arrangement(w.ctx, kim, set); err != nil || len(x.Articles) != 3 || !x.Public() {
			t.Errorf("the author has %+v, %v", x, err)
		}

		// A new order and a new name. The change is no change of the articles, and the old address stays.
		x := w.arrange(set, SeriesChange{Title: new("Rank in $n$ days"), Summary: new("Read\nslowly."), Articles: &[]id.ID{c.ID, a.ID}})
		if x.URL != "/@person1/rank-in-n-days" || x.Summary != "Read slowly." || len(x.Articles) != 2 {
			t.Errorf("the series is %+v", x)
		}
		w.is("the series", w.steps(visitor, "ten-days-of-rank"), "Rank in $n$ days, Three, One")
		if d, err := w.Get(w.ctx, kim, a.ID); err != nil || d.Changed || d.Series != "Rank in $n$ days" {
			t.Errorf("the article is %+v, %v", d, err)
		}
		if d, err := w.Get(w.ctx, kim, b.ID); err != nil || d.SeriesID != 0 {
			t.Errorf("the article that left is %+v, %v", d, err)
		}

		// Articles and series have the same addresses, so one cannot take the address of the other.
		d := w.save(w.create("Another", "Words."), Change{Slug: new("rank-in-n-days")})
		_, err := w.Publish(w.ctx, kim, d.ID, d.Version, "")
		w.is("the wrong field", field(err), "slug")
		w.is("a series named as an article", w.part("One", "Four").Series, "One")
		w.is("the series", w.steps(visitor, "one-2"), "One, Four")
		_, err = w.NamedSeries(w.ctx, visitor, "person1", "one")
		w.kind(err, errs.NotFound)
		_, err = w.Named(w.ctx, visitor, "person1", "one-2")
		w.kind(err, errs.NotFound)

		// A series without articles is gone, with its addresses.
		a, err = w.Get(w.ctx, kim, a.ID)
		a = w.save(w.must(a, err), Change{Series: new("")})
		w.is("the article", w.place(visitor, a.ID), "none")
		if err := w.Delete(w.ctx, kim, c.ID); err != nil {
			t.Fatal(err)
		}
		_, err = w.Arrangement(w.ctx, kim, set)
		w.kind(err, errs.NotFound)
		d = w.publish(d)
		w.is("the free address", d.URL, "/@person1/rank-in-n-days")
	})
}

func TestWrongSeries(t *testing.T) {
	each(t, func(w *world) {
		a, b := w.part("Rank", "One"), w.part("Kernel", "Two")
		other := w.must(w.Create(w.ctx, lan, Change{Title: new("Three"), Series: new("Rank")}))
		if other.SeriesID == a.SeriesID {
			t.Error("two people share a series")
		}
		_, err := w.Create(w.ctx, kim, Change{Title: new("x"), Series: new("???")})
		w.is("the wrong field", field(err), "series")
		for want, c := range map[string]SeriesChange{
			"title":    {Title: new("Kernel")},
			"articles": {Articles: &[]id.ID{a.ID, a.ID}},
			"summary":  {Summary: new(strings.Repeat("x", MaxSummary+1))},
		} {
			_, err := w.Arrange(w.ctx, kim, a.SeriesID, c)
			w.is("the wrong field", field(err), want)
		}
		_, err = w.Arrange(w.ctx, kim, a.SeriesID, SeriesChange{Title: new(" ")})
		w.is("the wrong field", field(err), "title")
		_, err = w.Arrange(w.ctx, kim, a.SeriesID, SeriesChange{Articles: &[]id.ID{a.ID, other.ID}})
		w.kind(err, errs.NotFound)
		_, err = w.Arrange(w.ctx, lan, a.SeriesID, SeriesChange{Title: new("Mine")})
		w.kind(err, errs.NotFound)
		_, err = w.Arrangement(w.ctx, visitor, a.SeriesID)
		w.kind(err, errs.NotFound)
		w.is("the series", w.steps(visitor, "rank"), "Rank, One")

		// An article can go to another series, and then its old one is empty.
		w.arrange(b.SeriesID, SeriesChange{Articles: &[]id.ID{b.ID, a.ID}})
		w.is("the series", w.steps(visitor, "kernel"), "Kernel, Two, One")
		if l, err := w.MySeries(w.ctx, kim); err != nil || len(l) != 1 {
			t.Errorf("the series are %+v, %v", l, err)
		}
		if x := w.arrange(b.SeriesID, SeriesChange{Articles: &[]id.ID{}}); x.ID != 0 {
			t.Errorf("the empty series is %+v", x)
		}

		// Someone who is blocked and a visitor of a closed account see nothing.
		w.part("Rank", "Four")
		w.blocked = true
		w.is("a blocked person", w.steps(lan, "rank"), errs.KindOf(errNoSeries).String())
		w.blocked, w.closed = false, 1
		w.is("a closed account", w.steps(visitor, "rank"), errs.KindOf(errNoSeries).String())
	})
}

func TestHiddenPart(t *testing.T) {
	each(t, func(w *world) {
		a, b := w.part("Rank", "One"), w.part("Rank", "Two")
		if err := w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Article, a.ID), true) }); err != nil {
			t.Fatal(err)
		}
		w.is("the series", w.steps(visitor, "rank"), "Rank, Two")
		w.is("the place", w.place(visitor, b.ID), "1/1")
	})
}

func TestCorrections(t *testing.T) {
	each(t, func(w *world) {
		a := w.create("Rank", "The rank of $I$ is 0.")
		_, err := w.Publish(w.ctx, kim, a.ID, a.Version, "Not yet read.")
		w.is("the wrong field", field(err), "correction")
		a = w.publish(a)
		a = w.save(a, Change{Text: new("The rank of $I$ is $n$.")})
		_, err = w.Publish(w.ctx, kim, a.ID, a.Version, strings.Repeat("x", MaxSummary+1))
		w.is("the wrong field", field(err), "correction")
		a = w.must(w.Publish(w.ctx, kim, a.ID, a.Version, "The rank of $I$\nwas wrong <b>."))
		w.publish(w.save(a, Change{Text: new("The rank of $I_n$ is $n$.")}))
		a = w.must(w.Get(w.ctx, kim, a.ID))
		w.must(w.Publish(w.ctx, kim, a.ID, a.Version, "One thing more."))

		r, err := w.Read(w.ctx, visitor, a.ID)
		if err != nil || len(r.Corrections) != 2 {
			t.Fatalf("the article is %+v, %v", r, err)
		}
		c := r.Corrections[0]
		w.is("the correction", c.Text, "The rank of $I$ was wrong <b>.")
		if !strings.Contains(c.HTML, `<code class="tex">I</code>`) || strings.Contains(c.HTML, "<b>") || c.At.IsZero() {
			t.Errorf("the correction is %+v", c)
		}
		w.is("the last one", r.Corrections[1].Text, "One thing more.")
	})
}

func TestTranslations(t *testing.T) {
	each(t, func(w *world) {
		write := func(lang string, origin id.ID) (Draft, error) {
			return w.Create(w.ctx, kim, Change{Title: new("Rank " + lang), Text: new("Words."), Lang: &lang, Origin: &origin})
		}
		others := func(article id.ID) string {
			a, err := w.Read(w.ctx, visitor, article)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, l := range a.Translations {
				out = append(out, l.Lang+" "+l.URL)
			}
			return strings.Join(out, ", ")
		}
		en := w.publish(w.must(write("en", 0)))
		vi := w.must(write("vi", en.ID))
		w.is("the original", others(en.ID), "")
		vi = w.publish(vi)
		fr := w.publish(w.must(write("fr", en.ID)))
		w.is("the original", others(en.ID), "fr /@person1/rank-fr, vi /@person1/rank-vi")
		w.is("the translation", others(vi.ID), "en /@person1/rank-en, fr /@person1/rank-fr")

		_, err := write("en", en.ID)
		w.is("the same language", field(err), "translation_of")
		_, err = write("de", vi.ID)
		w.is("a translation of a translation", field(err), "translation_of")
		_, err = write("de", 12345)
		w.is("no article", field(err), "translation_of")
		_, err = w.Save(w.ctx, kim, en.ID, Change{Version: en.Version, Origin: &en.ID})
		w.is("the article itself", field(err), "translation_of")
		_, err = w.Create(w.ctx, lan, Change{Title: new("x"), Lang: new("de"), Origin: &en.ID})
		w.is("the article of another person", field(err), "translation_of")
		de := w.must(write("de", 0))
		_, err = w.Save(w.ctx, kim, en.ID, Change{Version: en.Version, Origin: &de.ID})
		w.is("an article with translations", field(err), "translation_of")
		if l, err := w.Originals(w.ctx, kim, de.ID); err != nil || len(l) != 1 || l[0].ID != en.ID {
			t.Errorf("the originals are %+v, %v", l, err)
		}

		// The public link goes at the next publishing.
		fr = w.save(fr, Change{Origin: new(id.ID(0))})
		w.is("the original", others(en.ID), "fr /@person1/rank-fr, vi /@person1/rank-vi")
		w.publish(fr)
		w.is("the original", others(en.ID), "vi /@person1/rank-vi")

		// Without the original, a change of a translation still works.
		if err := w.Delete(w.ctx, kim, en.ID); err != nil {
			t.Fatal(err)
		}
		w.publish(w.save(vi, Change{Text: new("More words.")}))
		w.is("the translation", others(vi.ID), "")
	})
}

func TestAroundJSON(t *testing.T) {
	each(t, func(w *world) {
		a := w.part("Rank", "One")
		r, err := w.Read(w.ctx, visitor, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"n":1`) || strings.Contains(string(b), "translations") || strings.Contains(string(b), "corrections") {
			t.Errorf("the article is %s", b)
		}
	})
}
