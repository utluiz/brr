// Command nextversion sets the number in the VERSION file and prints it.
//
//	go run ./tools/nextversion patch         the next patch; also minor, major
//	go run ./tools/nextversion 1.2.0-rc.1    that number: a release candidate
//	go run ./tools/nextversion keep          the number as it is
//
// From a candidate, patch gives its release: 1.2.0-rc.1 becomes 1.2.0.
package main

import (
	"flag"
	"fmt"
	"os"

	"brr/tools/version"
)

func main() {
	file := flag.String("file", "VERSION", "the file that holds the number")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: nextversion [-file VERSION] patch|minor|major|keep|1.2.3|1.2.3-rc.1")
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	number, err := set(*file, flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "nextversion:", err)
		os.Exit(1)
	}
	fmt.Println(number)
}

// set writes the wanted number to the file and returns it. The file is
// left alone when it holds that number already, or when what is wanted
// cannot be read.
func set(file, want string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	current, err := version.Parse(string(data))
	if err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}
	next, err := current.Wanted(want)
	if err != nil {
		return "", err
	}
	if next != current {
		if err := os.WriteFile(file, []byte(next.String()+"\n"), 0o644); err != nil {
			return "", err
		}
	}
	return next.String(), nil
}
