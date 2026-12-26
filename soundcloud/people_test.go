package soundcloud

import (
	"errors"
	"testing"
)

func TestPeople(t *testing.T) {
	const ana = `{"id":7,"kind":"user","username":"Ana","permalink_url":"https://soundcloud.com/ana-7","avatar_url":"https://i1.sndcdn.com/a-large.jpg","likes_count":12,"playlist_count":3}`
	c, asked := site(t, map[string]string{
		"/search/users?limit=20&q=ana":                      `{"collection":[` + ana + `,5,{"id":8,"kind":"user","username":"Else","permalink_url":"https://example.com/x"},{"id":"x"}]}`,
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fana-7": ana,
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsong":  `{"id":9,"kind":"track","title":"Song"}`,
	})
	want := Person{ID: 7, Name: "Ana", Address: "https://soundcloud.com/ana-7", Picture: "https://i1.sndcdn.com/a-large.jpg", Likes: 12, Lists: 3}
	for _, text := range []string{"ana", "https://soundcloud.com/ana-7"} {
		if got, err := c.People(t.Context(), text); err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("%s: %+v, %v", text, got, err)
		}
	}
	if got, err := c.People(t.Context(), "https://soundcloud.com/song"); !errors.Is(err, ErrNotFound) || got != nil {
		t.Errorf("a song: %+v, %v", got, err)
	}
	if len(*asked) != 3 {
		t.Errorf("asked %v", *asked)
	}
}
