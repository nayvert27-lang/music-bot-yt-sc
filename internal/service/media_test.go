package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseYandexTrackLink(t *testing.T) {
	for _, in := range []string{
		"https://music.yandex.ru/album/123/track/456",
		"смотри https://music.yandex.com/track/456?utm=1 круто",
	} {
		if _, ok := ParseYandexTrackLink(in); !ok {
			t.Errorf("not parsed: %s", in)
		}
	}
	if _, ok := ParseYandexTrackLink("https://music.yandex.ru/album/123"); ok {
		t.Error("album must not match")
	}
}

func TestMediaClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/recognize":
			f, _, err := r.FormFile("file")
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			b, _ := io.ReadAll(f)
			if string(b) != "audio" {
				http.Error(w, "bad", 400)
				return
			}
			_, _ = w.Write([]byte(`{"found":true,"artist":"A","title":"T"}`))
		case "/resolve/yandex":
			_, _ = w.Write([]byte(`{"artist":"A","title":"T","query":"A T"}`))
		}
	}))
	defer srv.Close()

	c := NewMediaClient(srv.URL, 5*time.Second)
	ctx := context.Background()
	res, err := c.Recognize(ctx, "v.ogg", strings.NewReader("audio"))
	if err != nil || !res.Found || res.Artist != "A" {
		t.Fatalf("recognize: %+v %v", res, err)
	}
	y, err := c.ResolveYandex(ctx, "https://music.yandex.ru/track/1")
	if err != nil || y.Query != "A T" {
		t.Fatalf("yandex: %+v %v", y, err)
	}
	var off *MediaClient
	if off.Enabled() {
		t.Error("nil client must be disabled")
	}
}
