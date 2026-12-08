package search

import "testing"

func TestTrackKey(t *testing.T) {
	same := [][2][2]string{
		{{"Daft Punk", "Get Lucky (Official Video)"}, {"get lucky", "DAFT PUNK"}},
		{{"Дайте танк (!)", "Рассвет"}, {"Рассвет", "Дайте танк (!)"}},
		{{"Artist", "Song feat. Someone"}, {"Artist", "Song"}},
		{{"Ёлка", "Город"}, {"Елка", "город"}},
	}
	for _, c := range same {
		a := TrackKey(c[0][0], c[0][1])
		b := TrackKey(c[1][0], c[1][1])
		if a == "" || a != b {
			t.Errorf("keys differ: %q vs %q", a, b)
		}
	}
	if TrackKey("Artist", "Song A") == TrackKey("Artist", "Song B") {
		t.Error("different songs must not collide")
	}
	if k := TrackKey("", "Single"); k != "" {
		t.Errorf("too short key must be empty, got %q", k)
	}
}
