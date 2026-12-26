package updates

// apart is the environment of a program that is only to say its version.
func apart(home string) []string {
	return []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + home, "PATH=/nowhere", "LC_ALL=C.UTF-8"}
}
