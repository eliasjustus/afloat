package player

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"afloat/internal/programs"
	"afloat/library"
	"afloat/source"
)

// Where the music comes from: which sources are on, and the music folder.

// toldSource is a source as a window shows it.
type toldSource struct {
	ID      library.Source `json:"id"`
	Name    string         `json:"name"`
	On      bool           `json:"on"`
	Fixed   bool           `json:"fixed,omitempty"`   // it can't be turned off
	Missing bool           `json:"missing,omitempty"` // it isn't added: On says nothing
	Asked   bool           `json:"asked,omitempty"`   // what is searched for goes there
	Who     string         `json:"who,omitempty"`     // whose likes and lists are read
	Folder  string         `json:"folder,omitempty"`  // of the listener's music
	Chosen  bool           `json:"chosen,omitempty"`  // they chose it: it isn't the desktop's
	Songs   int            `json:"songs,omitempty"`   // in it
	Trouble string         `json:"trouble,omitempty"` // why it gives nothing now
	Server  toldServer     `json:"server,omitzero"`   // of the home server only
	Tool    toldTool       `json:"tool,omitzero"`     // the program that it needs, if that can be kept up to date
	AddOn   toldAddOn      `json:"addon,omitzero"`    // of one that comes and goes
}

// toldTool is a program that a source needs.
type toldTool struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Ours    bool   `json:"ours,omitempty"` // Afloat's own copy runs
	Kept    bool   `json:"kept,omitempty"` // Afloat keeps it up to date
}

func (c *Control) toldSources() (all []toldSource) {
	for _, o := range c.from.All {
		t := toldSource{ID: o.ID, Name: o.Name, On: o.On(), Fixed: o.Switch == nil, Missing: o.Empty(), Asked: o.Asks()}
		if o.ID == library.File {
			c.music.tell(&t)
			all = append([]toldSource{t}, all...)
			continue
		}
		if o.Account != nil {
			of, _ := c.account()
			t.Who = of.Name
		}
		if t.On {
			t.Trouble = c.troubleAt(o)
		}
		if tool, ok := c.toolOf(o); ok {
			t.Tool = toldTool{tool.Program, tool.Version, tool.Ours, tool.Kept}
		}
		if o.ID == library.Server && c.Server != nil {
			c.home.tell(&t)
		}
		all = append(all, t)
	}
	return c.shelf.tell(all)
}

// troubleAt is what keeps a source from being of use now, as far as that is
// known without asking it.
func (c *Control) troubleAt(o source.Source) string {
	tool, kept := c.toolOf(o)
	switch {
	case kept && tool.Fetched:
		return "Fetching " + tool.Program + ", which its songs need…"
	case kept && tool.Kept && tool.Trouble != "":
		return tool.Trouble
	}
	for _, program := range o.Needs {
		if c.lacks[program] && !(kept && tool.Program == program && (tool.Here || tool.Kept)) { // that is fetched with the first song
			return "Its songs need " + program + ", which isn't installed."
		}
	}
	if err := o.Switch.Trouble(); source.Soon(err) || source.Has(err, source.SignIn) {
		return say(o.Name, err).Error()
	}
	return ""
}

// toolOf is the program that o needs and that can be kept up to date.
func (c *Control) toolOf(o source.Source) (source.Tool, bool) {
	if c.Tool == nil {
		return source.Tool{}, false
	}
	t := c.Tool.State()
	return t, slices.Contains(o.Needs, t.Program)
}

// waitsForTool: a song waits until it is fetched.
func (c *Control) waitsForTool() (string, bool) {
	if c.Tool == nil {
		return "", false
	}
	t := c.Tool.State()
	return t.Program, t.Fetched
}

// keepTool has it kept up to date, or left as the listener has it.
func (c *Control) keepTool(on bool) (string, error) {
	if c.Tool == nil {
		return "", problem("There is nothing to keep up to date.")
	}
	return c.on(func() (string, error) {
		c.set.LeaveTool = !on
		c.keep()
		c.Tool.Let(on)
		c.seekPrograms()
		if name := c.Tool.State().Program; !on {
			return "Afloat leaves " + name + " to you.", nil
		} else {
			return "Afloat keeps " + name + " up to date.", nil
		}
	})
}

// seekPrograms looks which programs the sources need and aren't there.
func (c *Control) seekPrograms() {
	c.lacks = map[string]bool{}
	for _, o := range c.from.All {
		for _, program := range o.Needs {
			_, err := programs.Find(program)
			c.lacks[program] = err != nil
		}
	}
}

// turn turns a source on or off. What came from it stays.
func (c *Control) turn(id library.Source, on bool) (string, error) {
	o, ok := c.from.Source(id)
	if ok && o.Empty() {
		return "", problem(o.Away())
	}
	if !ok || o.Switch == nil {
		return "", problem("That can't be turned off.")
	}
	if !on && o.Account != nil {
		c.door.callOff() // a sign-in under way
	}
	return c.on(func() (string, error) {
		if o.Switch.Set(on) {
			if c.set.Off = slices.DeleteFunc(slices.Clone(c.set.Off), func(s library.Source) bool { return s == id }); !on {
				c.set.Off = append(c.set.Off, id)
			}
			c.keep()
			if o.Account != nil {
				c.reader.stop()
				if on {
					c.reader.again.now()
				}
			}
			if on && o.Songs != nil {
				c.music.changed.now() // files can hold its numbers
			}
			if on && id == library.Server {
				c.home.wanted.now()
			}
			c.seekPrograms()
			c.Switched(id, on)
		}
		if on {
			return o.Name + " is turned on.", nil
		}
		return o.Name + " is turned off. Its songs stay in your lists.", nil
	})
}

// sources shows where the music comes from, or changes it.
func (c *Control) sources(ctx context.Context, folder, what string) (string, error) {
	name, rest, _ := strings.Cut(what, " ")
	rest = strings.TrimSpace(rest)
	switch {
	case what == "":
		return c.on(func() (string, error) {
			c.seekPrograms()
			c.shelf.lookAgain()
			rows := []string{"Your music comes from"}
			for _, t := range c.toldSources() {
				state := "on"
				if !t.On {
					state = "off"
				}
				if t.ID == library.File {
					state = fmt.Sprintf("%s, %d songs", t.Folder, t.Songs)
					if t.Folder == "" {
						state = "no folder"
					}
				}
				if t.ID == library.Server && t.Server.Address == "" {
					state = "not connected"
				} else if t.ID == library.Server {
					state += ", " + strings.TrimPrefix(t.Server.Address, "https://")
				}
				if t.Who != "" {
					state += ", " + t.Who
				}
				if t.Missing {
					state = "not added"
				}
				if t.AddOn.Later {
					state = "used once Afloat is started again"
				}
				if t.AddOn.Damaged {
					state = "damaged. Remove it, or add it again: afloat sources add <file>"
				}
				rows = append(rows, fmt.Sprintf("  %-12s %s", t.Name, state))
				if t.Tool.Name != "" && t.On {
					with := strings.TrimSpace(t.Tool.Name + " " + t.Tool.Version)
					switch {
					case t.Tool.Kept && !t.Tool.Ours && t.Tool.Version != "":
						with = "your own " + with + ", until Afloat has a newer one"
					case t.Tool.Kept:
						with += ", kept up to date by Afloat"
					}
					rows = append(rows, "    with "+with)
				}
				if t.Trouble != "" {
					rows = append(rows, "    "+t.Trouble)
				}
			}
			return strings.Join(rows, "\n"), nil
		})
	case strings.EqualFold(name, "add"):
		return c.shelf.add(ctx, folder, rest)
	case strings.EqualFold(name, "remove"):
		return c.shelf.remove(ctx, rest)
	case strings.EqualFold(name, "update"):
		return c.shelf.update(ctx, rest)
	case strings.EqualFold(name, "music") && rest == "usual":
		return c.music.choose(ctx, "")
	case strings.EqualFold(name, "music") && rest != "":
		if !filepath.IsAbs(rest) {
			rest = filepath.Join(folder, rest)
		}
		return c.music.choose(ctx, rest)
	case strings.EqualFold(what, "server leave"):
		return c.home.leave()
	case rest == "on" || rest == "off":
		if c.Tool != nil && strings.EqualFold(name, c.Tool.State().Program) {
			return c.keepTool(rest == "on")
		}
		for _, o := range c.from.All {
			if (strings.EqualFold(o.Name, name) || strings.EqualFold(string(o.ID), name)) && o.ID != library.File {
				return c.turn(o.ID, rest == "on")
			}
		}
	}
	return "", problem("Which one? For example: afloat sources youtube off, or: afloat sources music <folder>.")
}
