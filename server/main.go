// PWB, the personal website builder: one small program that is the API, the public CV pages, the
// website and the admin.
package main

import (
	"os"

	"pwb/internal/app"
)

func main() { os.Exit(app.Main(os.Args[1:])) }
