// Package helpers sets up the programs the engine runs (ffmpeg, ffprobe,
// yt-dlp), the sources' own lookups of streams, and what is
// remembered of how loud songs are and where they have their drops.
package helpers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/engine"
	"afloat/homeserver"
	"afloat/internal/childproc"
	"afloat/internal/programs"
	"afloat/internal/ytdlp"
	"afloat/library"
	"afloat/source"
	"afloat/state"
)

// SetUp readies the engine's helpers in cache, which is this run's alone,
// after stopping any that a crash left. known is told the page of a song that
// its source offers only encrypted, or only an excerpt of. tool gives yt-dlp. The returned
// function stops all.
func SetUp(cache string, tool *ytdlp.Keeper, from []source.Source, known func(page string, excerpt bool), log *slog.Logger) (func(), error) {
	tmp, groups := filepath.Join(cache, "tmp"), filepath.Join(cache, "groups")
	if err := childproc.SetupGroups(groups); err != nil {
		return nil, err
	}
	if err := childproc.Temp(tmp); err != nil {
		return nil, err
	}
	loud, drops := openLoudness(filepath.Join(cache, "loudness.json"), log), openDrops(filepath.Join(cache, "drops.json"), log)
	engine.SetCommands(engine.Commands{
		Loudness: loud.known,
		Measured: loud.measured,
		Drops:    drops.known,
		Dropped:  drops.found,
		Dir:      cache,
		Env: func() ([]string, func(), error) {
			env, release, err := childproc.Env(tmp)
			return append(env, "PYTHONDONTWRITEBYTECODE=1", "XDG_CACHE_HOME="+cache), release, err
		},
		Started: func(pid int) (func(), error) { return childproc.RecordGroup(groups, pid) },
		Program: func(name string) (string, []string, error) { path, err := programs.Find(name); return path, nil, err },
		YTDL:    tool.Command,
		Lookup:  lookup(from, known, log),
		Again: func(ctx context.Context, by string, failed error) (context.Context, bool) {
			o, by := finder(from, by)
			if o == nil {
				return tool.Again(ctx, by, failed)
			}
			if o.Again == nil {
				return ctx, false
			}
			way, err := o.Again(ctx, by, wayOf(ctx), failed)
			return context.WithValue(ctx, wayKey{}, way), err == nil
		},
		Played: func(ctx context.Context, by string) {
			if o, by := finder(from, by); o == nil {
				tool.Played(ctx, by)
			} else if o.Played != nil {
				o.Played(ctx, by, wayOf(ctx))
			}
		},
		Within: within(from),
	})
	return func() {
		childproc.StopLeftGroups(groups)
		childproc.CleanDir(tmp)
	}, nil
}

// whose is the source whose page it is, or -1.
func whose(from []source.Source, page string) int {
	return slices.IndexFunc(from, func(o source.Source) bool { return o.Takes != nil && o.Takes(page) })
}

// within has whatever is fetched for a page end once its source is turned off.
func within(from []source.Source) func(context.Context, string) context.Context {
	return func(ctx context.Context, page string) context.Context {
		if i := whose(from, page); i >= 0 {
			return from[i].Switch.Within(ctx)
		}
		return ctx
	}
}

// wayKey is for the way in which a source said it wants to be asked again.
type wayKey struct{}

func wayOf(ctx context.Context) string { way, _ := ctx.Value(wayKey{}).(string); return way }

// What a source found a stream by is told to the engine with the source's name
// before it, and what yt-dlp is called here as it is.
const byOf = " found by "

func finder(from []source.Source, by string) (*source.Source, string) {
	id, its, ok := strings.Cut(by, byOf)
	if i := slices.IndexFunc(from, func(o source.Source) bool { return string(o.ID) == id }); ok && i >= 0 {
		return &from[i], its
	}
	return nil, by
}

// lookup finds a stream's address by the source whose page it is. Where that
// can't tell, or doesn't understand the answer, it is left to yt-dlp, but not
// for a source from outside, nor where a source knows of yt-dlp itself. An
// excerpt is refused the first time: whoever asks again wants it.
func lookup(from []source.Source, known func(page string, excerpt bool), log *slog.Logger) func(context.Context, engine.Want) (engine.Found, error) {
	var told sync.Map // pages of which only an excerpt is offered
	return func(ctx context.Context, w engine.Want) (engine.Found, error) {
		i := whose(from, w.Page)
		if i >= 0 && !from[i].On() {
			return engine.Found{}, source.Fail(source.Off, from[i].Name+" is turned off")
		}
		if i >= 0 && from[i].Stream == nil && library.Outside(from[i].ID) {
			return engine.Found{}, source.Fail(source.Missing, "the source gives no sound")
		}
		if i < 0 && homeserver.Own(w.Page) {
			return engine.Found{}, source.Fail(source.Missing, "that home server isn't connected")
		}
		if i < 0 || from[i].Stream == nil {
			return engine.Found{}, engine.ErrLookupNotUnderstood
		}
		s, err := from[i].Stream(ctx, source.Want{Address: w.Page, CutOff: w.CutOff, Way: wayOf(ctx), Early: w.Early})
		found := engine.Found{URL: s.URL, Plain: s.Plain, HLS: s.HLS, Length: s.Length, Headers: s.Headers, Cookies: s.Cookies, Quiet: s.Quiet, Relay: s.Lend}
		if s.By != "" {
			found.By = string(from[i].ID) + byOf + s.By
		}
		if source.KindOf(err) == source.Odd && !library.Outside(from[i].ID) {
			log.Info("a lookup was left to yt-dlp", "reason", err)
			return found, fmt.Errorf("%w: %v", engine.ErrLookupNotUnderstood, err)
		}
		if source.KindOf(err) == source.Locked && !w.Early {
			known(w.Page, false)
		}
		if err == nil && s.Excerpt && w.Early {
			return found, source.ErrExcerpt
		}
		if err == nil && s.Excerpt {
			if _, again := told.LoadOrStore(mark(w.Page), true); !again {
				known(w.Page, true)
				return engine.Found{By: found.By}, source.ErrExcerpt
			}
		}
		if lacks := (source.Lacks{}); errors.As(err, &lacks) {
			return found, engine.Missing{Program: lacks.Program}
		}
		return found, err
	}
}

// kept is what was measured of songs, by marks of their pages: an address can
// hold a secret, which has no place in a cache. Lost, it is measured again.
type kept[V any] struct {
	mu    sync.Mutex
	file  string
	log   *slog.Logger
	songs map[string]V
}

// mark stands for a page.
func mark(page string) string {
	sum := sha256.Sum256([]byte(page))
	return hex.EncodeToString(sum[:16])
}

const keptLimit = 20000

func openKept[V any](file string, log *slog.Logger) kept[V] {
	songs := map[string]V{}
	if raw, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(raw, &songs)
	}
	if songs == nil { // the file said null
		songs = map[string]V{}
	}
	return kept[V]{file: file, log: log, songs: songs}
}

func (k *kept[V]) of(page string) (V, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.songs[mark(page)]
	return v, ok
}

// keep is called on a goroutine of the measuring, so it may write.
func (k *kept[V]) keep(page string, v V) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.songs) >= keptLimit {
		clear(k.songs)
	}
	k.songs[mark(page)] = v
	k.save()
}

func (k *kept[V]) save() {
	raw, err := json.Marshal(k.songs)
	if err == nil {
		err = state.WriteAtomic(k.file, raw)
	}
	if err != nil {
		k.log.Info("what was measured of a song was not kept", "file", filepath.Base(k.file), "err", err)
	}
}

// loudness is how loud songs were measured to be, in LUFS.
type loudness struct{ kept[float64] }

func openLoudness(file string, log *slog.Logger) *loudness {
	l := &loudness{openKept[float64](file, log)}
	pages := 0
	for page, v := range maps.Clone(l.songs) {
		if strings.Contains(page, "/") { // as it was kept until December 2026
			delete(l.songs, page)
			l.songs[mark(page)] = v
			pages++
		}
	}
	if pages > 0 {
		l.save()
	}
	return l
}

func (l *loudness) known(page string) (float64, bool) {
	v, ok := l.of(page)
	return v, ok && v > -100 && v < 20
}

func (l *loudness) measured(page string, lufs float64) { l.keep(page, math.Round(lufs*10)/10) }

// drops are where songs have theirs.
type drops struct{ kept[dropsOf] }

// dropsOf is a song's: for each its second and how much it is one. An excerpt
// and the whole song have one page, so the length says which of them was read.
type dropsOf struct {
	Long  float64      `json:"long"` // seconds, 0: unknown
	Drops [][2]float64 `json:"drops"`
}

func openDrops(file string, log *slog.Logger) *drops {
	return &drops{openKept[dropsOf](file, log)}
}

func (d *drops) known(page string, long time.Duration) ([]engine.Drop, bool) {
	v, ok := d.of(page)
	if !ok || v.Drops == nil || long > 0 && v.Long > 0 && math.Abs(long.Seconds()-v.Long) > 3 {
		return nil, false
	}
	found := make([]engine.Drop, 0, len(v.Drops))
	last := 0.0
	for _, one := range v.Drops {
		if !(one[0] > last && one[0] < 1e6 && one[1] > 0 && one[1] <= 1) {
			return nil, false // that can't be: it is looked for again
		}
		last = one[0]
		found = append(found, engine.Drop{At: time.Duration(one[0] * float64(time.Second)), Hard: one[1]})
	}
	return found, true
}

func (d *drops) found(page string, long time.Duration, found []engine.Drop) {
	v := dropsOf{Long: math.Round(long.Seconds()*10) / 10, Drops: make([][2]float64, 0, len(found))}
	for _, one := range found {
		v.Drops = append(v.Drops, [2]float64{math.Round(one.At.Seconds()*1000) / 1000, math.Round(one.Hard*100) / 100})
	}
	d.keep(page, v)
}
