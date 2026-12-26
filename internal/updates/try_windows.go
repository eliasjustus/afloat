package updates

// apart is the environment of a program that is only to say its version.
func apart(home string) []string {
	return []string{"USERPROFILE=" + home, "LOCALAPPDATA=" + home, "APPDATA=" + home, "TEMP=" + home, "TMP=" + home, `PATH=C:\nowhere`}
}
