// Command adapter is a sample tracker adapter for the tests of package trackertest.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

func main() {
	brk := flag.String("break", "", "the case to break")
	answer := flag.String("answer", "", "none, garbage, schema, hang or env")
	flag.Parse()

	var req gungnir.TrackerRequest
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		fmt.Fprintln(os.Stderr, "bad request:", err)
		os.Exit(1)
	}
	switch *answer {
	case "none":
		return
	case "garbage":
		fmt.Print("not json")
		return
	case "schema":
		fmt.Printf(`{"version":1,"op":%q,"surprise":true}`, string(req.Op))
		return
	case "hang":
		time.Sleep(10 * time.Minute)
		return
	}
	var ans any
	switch req.Op {
	case gungnir.TrackerOpDescribe:
		versions := []int{1}
		if *brk == "describe" {
			versions = []int{2}
		}
		tracker := "sample"
		if *answer == "env" {
			tracker = envNames()
		}
		ans = map[string]any{
			"version": 1, "op": req.Op, "versions": versions, "tracker": tracker,
			"fields": []string{}, "can": gungnir.TrackerCan{Comment: true, Move: true, Create: true},
			"public": "unknown",
		}
	default:
		ans = gungnir.TrackerAnswer{Version: 1, Op: req.Op, Error: &gungnir.TrackerError{
			Kind: gungnir.TrackerErrorUnsupported, Message: "not supported",
		}}
	}
	if err := json.NewEncoder(os.Stdout).Encode(ans); err != nil {
		os.Exit(1)
	}
}

func envNames() string {
	var names []string
	for _, kv := range os.Environ() {
		names = append(names, strings.SplitN(kv, "=", 2)[0])
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}
