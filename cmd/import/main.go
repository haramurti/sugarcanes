// Command import uploads every letter in a folder at once.
//
//	go run ./cmd/import            # imports ./letters
//	go run ./cmd/import -n         # dry run: show what would happen
//	go run ./cmd/import some/dir
package main

import (
	"flag"
	"fmt"
	"log"

	"sugarcubes"
)

func main() {
	dry := flag.Bool("n", false, "dry run: show what would change, upload nothing")
	noFetch := flag.Bool("no-itunes", false, "don't look up album covers on iTunes")
	flag.Parse()
	dir := "letters"
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	sugarcubes.LoadDotEnv(".env")
	fmt.Println("Importing", dir)
	if err := sugarcubes.ImportFolder(dir, *dry, !*noFetch, func(f string, a ...any) { fmt.Printf(f+"\n", a...) }); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Done.")
}
