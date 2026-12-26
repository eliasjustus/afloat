package signin

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	chromiums = []string{"chrome", "msedge", "brave", "vivaldi", "opera", "chromium", "helium", "thorium"}
	foxes     = []string{"firefox", "librewolf", "zen", "waterfox", "floorp"}
	// Nobody but it can open the file of its cookies while it runs: they are read
	// once the listener has closed it.
	chromiumToo []string
)

// called is a program's name.
func called(program string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(program)), ".exe")
}

// find is the listener's usual browser if it fits, else one that is there.
func find(context.Context) string {
	const choice = `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\`
	for _, at := range []string{`UserChoiceLatest\ProgId`, "UserChoice"} {
		if id := said(registry.CURRENT_USER, choice+at, "ProgId"); id != "" {
			if p := program(said(registry.CLASSES_ROOT, id+`\shell\open\command`, "")); p != "" {
				return p
			}
		}
	}
	for _, f := range families {
		for _, name := range f.programs {
			for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
				if p := program(said(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+name+".exe", "")); p != "" {
					return p
				}
			}
		}
	}
	return ""
}

// said is a text of the registry, or nothing.
func said(root registry.Key, at, name string) string {
	k, err := registry.OpenKey(root, at, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	text, kind, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	if kind == registry.EXPAND_SZ {
		text, _ = registry.ExpandString(text)
	}
	return text
}

// program is the one that a command begins with, if it is one of those.
func program(command string) string {
	words, err := windows.DecomposeCommandLine(command)
	if err != nil || len(words) == 0 {
		return ""
	}
	for _, p := range []string{words[0], strings.Trim(command, `"`)} { // the second as App Paths has it, with spaces and no quotes
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && filepath.IsAbs(p) && kind(p) != nil {
			return p
		}
	}
	return ""
}
