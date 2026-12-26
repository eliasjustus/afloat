package addon

import (
	"archive/zip"
	"bytes"
)

const toolFile = "yt-dlp"

// tool is a yt-dlp that finds a stream named after its version.
func tool(version string) []byte {
	var b bytes.Buffer
	b.WriteString("#!/usr/bin/env python3\n")
	zw := zip.NewWriter(&b)
	for name, body := range map[string]string{
		"__main__.py": "import sys\nfrom yt_dlp.version import __version__\n" +
			"print(__version__ if '--version' in sys.argv else '{\"url\":\"https://media.example/' + __version__ + '\",\"protocol\":\"https\",\"duration\":200}')\n",
		"yt_dlp/__init__.py": "", "yt_dlp/version.py": "__version__ = '" + version + "'\n",
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return b.Bytes()
}
