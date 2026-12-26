// Package helpers sets up the programs the engine runs (ffmpeg, ffprobe,
// yt-dlp), the sources' own lookups of streams, and what is
// remembered of how loud songs are.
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
// after stopping any that a crash left. locked is told the page of a song
// that its source offers only encrypted. tool gives yt-dlp. The returned
// function stops all.
func SetUp(cache string, tool *ytdlp.Keeper, from []source.Source, locked func(page string), log *slog.Logger) (func(), error) {
	tmp, groups := filepath.Join(cache, "tmp"), filepath.Join(cache, "groups")
	if err := childproc.SetupGroups(groups); err != nil {
		return nil, err
	}
	if err := childproc.Temp(tmp); err != nil {
		return nil, err
	}
	loud := openLoudness(filepath.Join(cache, "loudness.json"), log)
	engine.SetCommands(engine.Commands{
		Loudness: loud.known,
		Measured: loud.measured,
		Dir:      cache,
		Env: func() ([]string, func(), error) {
			env, release, err := childproc.Env(tmp)
			return append(env, "PYTHONDONTWRITEBYTECODE=1", "XDG_CACHE_HOME="+cache), release, err
		},
		Started: func(pid int) (func(), error) { return childproc.RecordGroup(groups, pid) },
		Program: func(name string) (string, []string, error) { path, err := programs.Find(name); return path, nil, err },
		YTDL:    tool.Command,
		Lookup:  lookup(from, locked, log),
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
// for a source from outside, nor where a source knows of yt-dlp itself.
func lookup(from []source.Source, locked func(string), log *slog.Logger) func(context.Context, engine.Want) (engine.Found, error) {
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
		s, err := from[i].Stream(ctx, source.Want{Address: w.Page, CutOff: w.CutOff, Way: wayOf(ctx)})
		found := engine.Found{URL: s.URL, Plain: s.Plain, HLS: s.HLS, Length: s.Length, Headers: s.Headers, Cookies: s.Cookies, Relay: s.Lend}
		if s.By != "" {
			found.By = string(from[i].ID) + byOf + s.By
		}
		if source.KindOf(err) == source.Odd && !library.Outside(from[i].ID) {
			log.Info("a lookup was left to yt-dlp", "reason", err)
			return found, fmt.Errorf("%w: %v", engine.ErrLookupNotUnderstood, err)
		}
		if source.KindOf(err) == source.Locked {
			locked(w.Page)
		}
		if lacks := (source.Lacks{}); errors.As(err, &lacks) {
			return found, engine.Missing{Program: lacks.Program}
		}
		return found, err
	}
}

// loudness is how loud songs were measured to be, by marks of their pages: an
// address can hold a secret, which has no place in a cache. Lost, they are
// measured again.
type loudness struct {
	mu    sync.Mutex
	file  string
	log   *slog.Logger
	songs map[string]float64 // LUFS
}

// mark stands for a page.
func mark(page string) string {
	sum := sha256.Sum256([]byte(page))
	return hex.EncodeToString(sum[:16])
}

const loudnessLimit = 20000

func openLoudness(file string, log *slog.Logger) *loudness {
	l := &loudness{file: file, log: log}
	if raw, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(raw, &l.songs)
	}
	if l.songs == nil {
		l.songs = map[string]float64{}
	}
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
	l.mu.Lock()
	defer l.mu.Unlock()
	v, ok := l.songs[mark(page)]
	return v, ok && v > -100 && v < 20
}

// measured is called on a goroutine of the measuring, so it may write.
func (l *loudness) measured(page string, lufs float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.songs) >= loudnessLimit {
		clear(l.songs)
	}
	l.songs[mark(page)] = math.Round(lufs*10) / 10
	l.save()
}

func (l *loudness) save() {
	raw, err := json.Marshal(l.songs)
	if err == nil {
		err = state.WriteAtomic(l.file, raw)
	}
	if err != nil {
		l.log.Info("a song's loudness was not kept", "err", err)
	}
}
