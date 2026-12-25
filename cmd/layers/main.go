// Command layers is a spike of the hook check-layers: it prints one line and checks nothing.
package main

import (
	"fmt"
	"runtime"
)

func main() {
	fmt.Println("layers spike: checks nothing, built with " + runtime.Version())
}
