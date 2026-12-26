package soundcloud

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"afloat/library"
	"afloat/source"
)

// Person is somebody on SoundCloud, with what tells them from another one of
// the same name.
type Person = source.Person

const peopleLimit = 20

type person struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"username"`
	Page    string `json:"permalink_url"`
	Picture string `json:"avatar_url"`
	Likes   int    `json:"likes_count"`
	Lists   int    `json:"playlist_count"`
}

func (p person) person() (Person, bool) {
	page, ok := ProfilePage(p.Page)
	if !ok || p.ID <= 0 || p.Kind != "user" || p.Name == "" {
		return Person{}, false
	}
	return Person{ID: p.ID, Name: library.Short(p.Name), Address: page, Picture: p.Picture, Likes: max(0, p.Likes), Lists: max(0, p.Lists)}, true
}

// People finds people by their name, or the one whose page an address is.
func (c *Client) People(ctx context.Context, text string) ([]Person, error) {
	if page, ok := ProfilePage(text); ok && Link(text) {
		var p person
		if err := c.ask(ctx, "/resolve", url.Values{"url": {page}}, &p); err != nil {
			return nil, err
		}
		if one, ok := p.person(); ok {
			return []Person{one}, nil
		}
		return nil, ErrNotFound
	}
	var r struct {
		People []json.RawMessage `json:"collection"`
	}
	if err := c.ask(ctx, "/search/users", url.Values{"q": {text}, "limit": {strconv.Itoa(peopleLimit)}}, &r); err != nil {
		return nil, err
	}
	if r.People == nil {
		return nil, errBadData
	}
	out := []Person{}
	for _, raw := range r.People {
		var p person
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		if one, ok := p.person(); ok {
			out = append(out, one)
		}
	}
	return out, nil
}
