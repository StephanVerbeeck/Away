package main

// use with -> go build -ldflags="-H=windowsgui"

import (
	"os"
	"strconv"
	"time"
)

func main() {
	sleepMinutes := 0
	for _, arg := range os.Args[1:] {
		if minutes, err := strconv.Atoi(arg); err == nil && minutes > 0 {
			sleepMinutes = minutes
			break
		}
	}

	time.Sleep(time.Second) // wait in case any pressed button still needs to be released
	DisplayMonitorSleep(sleepMinutes)
}
