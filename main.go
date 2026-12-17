package main

// use with -> go build -ldflags="-H=windowsgui" -o away.exea

import (
	"time"
)

func main() {
	time.Sleep(time.Second)
	DisplayMonitorSleep()
}
