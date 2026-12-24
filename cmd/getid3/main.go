// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command getid3 prints the metadata of media files as JSON, one object per
// file.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/Owen-oj/getid3-go"
)

// output replaces the fields of Info that read badly in a terminal.
type output struct {
	File string `json:"file"`
	*getid3.Info
	Duration float64   `json:"duration"` // seconds
	Pictures []picture `json:"pictures,omitempty"`
}

type picture struct {
	getid3.Picture
	Data omit `json:"data,omitempty"`
	Size int  `json:"size"`
}

type omit *struct{}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: getid3 file...")
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	status := 0
	for _, path := range os.Args[1:] {
		info, err := getid3.AnalyzeFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
			status = 1
		}
		if info == nil {
			continue
		}
		out := output{File: path, Info: info, Duration: info.Duration.Seconds()}
		for _, p := range info.Pictures {
			out.Pictures = append(out.Pictures, picture{Picture: p, Size: len(p.Data)})
		}
		if err := enc.Encode(out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(status)
}
