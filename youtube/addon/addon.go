// Package addon is YouTube for Afloat as a program of its own: it answers on
// its standard input and output (see afloat/source), and looks streams up with
// yt-dlp, which it keeps up to date.
package addon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"afloat/internal/childproc"
	"afloat/internal/ytdlp"
	"afloat/source"
	"afloat/youtube"
)

const version = "0.1"

// Run answers until its input ends.
func Run() error { return run(youtube.New()) }

func run(answers youtube.Answers) error {
	folder := os.Getenv("AFLOAT_CACHE") // its own: what is there can be fetched again
	if !filepath.IsAbs(folder) {
		return errors.New("Afloat starts this program")
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	groups, temp := filepath.Join(folder, "groups"), filepath.Join(folder, "tmp")
	ctx, stop := source.Told()
	defer stop()
	look := &ytdlp.Looker{Groups: groups, Temp: temp}
	yt := youtube.Source(answers)
	yt.Stream, yt.Again, yt.Played = look.Stream, look.Again, look.Played
	s := &source.Server{Source: yt, Version: version, Sites: []string{"youtube.com", "youtu.be"},
		Tool: func() source.Tool { return look.Keeper.State() }, Keep: func(on bool) { look.Keeper.Let(on) }}
	begun := false
	s.Begin = func(ctx context.Context) error {
		if err := source.Alone(ctx, filepath.Join(folder, "lock"), source.Leaving); err != nil {
			return err
		}
		if err := errors.Join(childproc.SetupGroups(groups), childproc.Temp(temp)); err != nil {
			return err
		}
		begun = true
		// It runs only while it is wanted. Before it is asked anything it is told
		// whether it may keep yt-dlp up to date.
		look.Keeper = ytdlp.Keep(ctx, folder, false, func() bool { return true }, log)
		look.Keeper.OnChange(s.Tell)
		return nil
	}
	err := s.Run(ctx, os.Stdin, os.Stdout)
	if begun {
		childproc.StopLeftGroups(groups)
		childproc.CleanDir(temp)
	}
	return err
}
