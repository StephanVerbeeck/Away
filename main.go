package main

// use with -> go build -ldflags="-H=windowsgui"

import (
	"time"
)

func main() {
	time.Sleep(time.Second) // wait in case any pressed button still needs to be released
	DisplayMonitorSleep()
}
