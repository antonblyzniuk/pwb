package web

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"log/slog"
	"strings"
)

// pages prepares the website's HTML: "shell" for every address, and the pages that the build has
// finished for guests (web/scripts/prerender.mjs). The address of the API is known only now.
func pages(apiBaseURL string) map[string]string {
	if apiBaseURL == "" {
		apiBaseURL = "http://localhost:8000"
	}
	// json.Marshal also escapes "<", so the value can't end the script it is in.
	address, _ := json.Marshal(apiBaseURL)
	found := map[string]string{}
	for at, name := range map[string]string{"shell": "index", "/": "landing", "/login": "login", "/register": "register"} {
		html, err := dist.ReadFile("dist/" + name + ".html")
		if err != nil {
			slog.Error("website not built", "file", name, "error", err.Error())
			continue
		}
		var packed bytes.Buffer
		z, _ := gzip.NewWriterLevel(&packed, gzip.BestCompression)
		_, _ = z.Write([]byte(strings.Replace(string(html), `"%API%"`, string(address), 1)))
		_ = z.Close()
		found[at] = packed.String()
	}
	return found
}
