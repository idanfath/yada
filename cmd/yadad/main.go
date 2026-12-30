package main

import (
	"log"

	"yada/internal/daemon"
)

func main() {
	log.SetFlags(0)
	if err := daemon.Run(); err != nil {
		log.Fatal(err)
	}
}
