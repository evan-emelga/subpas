package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/evan-emelga/subpas/internal/job"
)

// matchCommand runs without a window: subpas match [-mkv] VIDEO SUBTITLE.
// It exits with 0 for a sure match, 2 for a doubtful one (not saved), and 1
// for an error.
func matchCommand(args []string) int {
	flags := flag.NewFlagSet("match", flag.ExitOnError)
	mkv := flags.Bool("mkv", false, "also make one MKV file with the subtitle inside")
	_ = flags.Parse(args)
	if flags.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "usage: subpas match [-mkv] VIDEO SUBTITLE")
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	ctx := context.Background()
	m, err := job.Run(ctx, flags.Arg(0), flags.Arg(1), func(job.Stage, float64) {})
	if err != nil {
		return fail(err)
	}
	out := struct {
		Result
		Saved *job.Saved `json:"saved,omitempty"`
		MKV   string     `json:"mkv,omitempty"`
	}{Result: newResult(m)}
	if m.Sure {
		saved, err := m.Save(0)
		if err != nil {
			return fail(err)
		}
		out.Saved = &saved
		if *mkv {
			if out.MKV, err = m.Combine(ctx, 0, func(float64) {}); err != nil {
				return fail(err)
			}
		}
	}
	out.Lines = nil // only the window needs them
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return fail(err)
	}
	if !m.Sure {
		return 2
	}
	return 0
}
