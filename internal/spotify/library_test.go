package spotify

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestSaveOnlyNewAndUndo(t *testing.T) {
	first, existing, last := strings.Repeat("a", 22), strings.Repeat("b", 22), strings.Repeat("c", 22)
	var calls []string
	h := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		q := r.URL.Query().Get("uris")
		if r.Method == "GET" {
			if q != "spotify:track:"+first+",spotify:track:"+existing+",spotify:track:"+last {
				t.Fatal(q)
			}
			return response(200, "[false,true,false]"), nil
		}
		if q != "spotify:track:"+last+",spotify:track:"+first {
			t.Fatal("unexpected write", q)
		}
		return response(204, ""), nil
	})}
	c := Client{http: h}
	var added []string
	err := c.SaveNew(context.Background(), []string{first, existing, last, first}, func(ids []string) error {
		if len(calls) != 1 || strings.Join(ids, ",") != last+","+first {
			t.Fatal("incorrect write intent", calls, ids)
		}
		return nil
	}, func(ids []string, old int) error {
		if old != 1 {
			t.Fatal(old)
		}
		added = ids
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveBatch(context.Background(), added); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "GET /v1/me/library/contains,PUT /v1/me/library,DELETE /v1/me/library" {
		t.Fatal(calls)
	}
}

func TestUnknownLibraryStateDoesNotWrite(t *testing.T) {
	for _, body := range []string{"[true]", "[]", "[null]"} {
		c := Client{http: &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" {
				t.Fatal("unexpected library write")
			}
			return response(200, body), nil
		})}}
		err := c.SaveNew(context.Background(), []string{strings.Repeat("a", 22)}, func([]string) error {
			t.Fatal("unexpected intent")
			return nil
		}, func(ids []string, old int) error {
			if len(ids) > 0 || old != 1 {
				t.Fatal("existing track recorded for rollback")
			}
			return nil
		})
		if (body == "[true]") != (err == nil) {
			t.Fatal(body, err)
		}
	}
}
