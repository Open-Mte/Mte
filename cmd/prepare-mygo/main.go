package main

import (
	"flag"
	"fmt"
	"os"

	"mte/internal/mygopatch"
)

func main() {
	rebuild := flag.Bool("rebuild", false, "force re-extracting and re-applying all MyGo patches")
	root := flag.String("root", "", "repository root (default: current working directory)")
	flag.Parse()

	res, err := mygopatch.Prepare(mygopatch.Options{
		RootDir: *root,
		Rebuild: *rebuild,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "prepare-mygo: %v\n", err)
		os.Exit(1)
	}
	status := "prepared"
	if res.Reused {
		status = "reused"
	}
	fmt.Printf("prepare-mygo: %s %s (fingerprint %s)\n", status, res.Dir, res.Fingerprint[:16])
}
