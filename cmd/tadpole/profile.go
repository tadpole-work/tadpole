package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"tadpole.work/tadpole/internal/profile"
)

func runProfile(_ context.Context, e *env, args []string) error {
	fs := e.flags("profile", "show | set <profile.json> | validate <profile.json>")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	home, err := e.home()
	if err != nil {
		return err
	}
	if len(positional) == 0 {
		fs.Usage()
		return errUsage
	}
	switch positional[0] {
	case "show":
		p, err := profile.Load(home)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(e.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	case "set", "validate":
		if len(positional) != 2 {
			fs.Usage()
			return errUsage
		}
		p, err := readProfile(positional[1])
		if err != nil {
			return err
		}
		if positional[0] == "validate" {
			if err := p.Validate(); err != nil {
				return err
			}
			fmt.Fprintln(e.stdout, "profile is valid")
			return nil
		}
		if err := profile.Save(home, p); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "saved %s\n", profile.Path(home))
		return nil
	default:
		fs.Usage()
		return errUsage
	}
}

func readProfile(path string) (profile.Profile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return profile.Profile{}, err
	}
	var p profile.Profile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return profile.Profile{}, fmt.Errorf("%s is not valid JSON at byte %d", path, syntax.Offset)
		}
		return profile.Profile{}, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}
