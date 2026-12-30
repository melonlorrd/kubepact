package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if len(os.Args) == 1 {
		time.Sleep(time.Hour)
		return
	}
	path := os.Getenv("PGDATA")
	if path != "/data/db" && path != "/srv/db" {
		os.Exit(2)
	}
	if os.Args[1] == "write" {
		if os.MkdirAll(path, 0700) != nil || os.WriteFile(filepath.Join(path, "marker"), []byte("saved"), 0600) != nil {
			os.Exit(2)
		}
	}
	for _, dir := range []string{path, "/data/db"} {
		value, err := os.ReadFile(filepath.Join(dir, "marker"))
		switch {
		case os.IsNotExist(err):
			fmt.Println("missing")
		case err == nil && string(value) == "saved":
			fmt.Println("present")
		default:
			os.Exit(2)
		}
	}
}
