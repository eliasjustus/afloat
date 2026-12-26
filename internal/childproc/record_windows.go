package childproc

import "os"

// Nothing has to be on record: a job ends with this process.

func RecordGroup(groupsDir string, pid int) (func(), error) { return func() {}, nil }
func SetupGroups(dir string) error                          { return os.MkdirAll(dir, 0o700) }
func StopLeftGroups(dir string) int                         { return 0 }
