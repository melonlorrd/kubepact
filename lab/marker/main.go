package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) == 1 {
		time.Sleep(time.Hour)
		return
	}
	if os.Args[1] == "schema" || os.Args[1] == "inspect" {
		schema(os.Args[1] == "schema")
		return
	}
	if os.Args[1] == "ready" {
		if _, err := os.Stat("/ready"); err != nil {
			os.Exit(1)
		}
		return
	}
	if os.Args[1] == "lock" {
		file, err := os.OpenFile("/data/lock", os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			os.Exit(2)
		}
		defer file.Close()
		switch syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) {
		case nil:
			if os.WriteFile("/ready", nil, 0600) != nil {
				os.Exit(2)
			}
			fmt.Println("held")
			time.Sleep(time.Hour)
			return
		case syscall.EWOULDBLOCK:
			fmt.Println("contended")
			os.Exit(1)
		default:
			os.Exit(2)
		}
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

func schema(start bool) {
	const file = "/data/format"
	value, err := os.ReadFile(file)
	if start {
		switch {
		case os.IsNotExist(err) && os.Getenv("BUILD") == "initial":
			err = os.WriteFile(file, []byte("v1"), 0600)
		case err == nil && string(value) == "v1" && os.Getenv("BUILD") == "updated":
			err = os.WriteFile(file, []byte("v2"), 0600)
		}
		if err != nil {
			os.Exit(2)
		}
		time.Sleep(time.Hour)
		return
	}
	if err != nil {
		os.Exit(2)
	}
	switch string(value) {
	case "v1":
		fmt.Println("v1 readable")
	case "v2":
		if os.Getenv("BUILD") == "updated" || os.Getenv("READ_V2") == "true" {
			fmt.Println("v2 readable")
		} else {
			fmt.Println("v2 incompatible")
		}
	default:
		os.Exit(2)
	}
}
