package files

import "golang.org/x/sys/windows"

// Music is the music folder as Windows has it, also where it was moved to, ""
// where there is none.
func Music() string {
	at, err := windows.KnownFolderPath(windows.FOLDERID_Music, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return ""
	}
	return at
}
