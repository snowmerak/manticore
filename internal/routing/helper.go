package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const HelperFlag = "--manticore-route"

// Target contains only a short alias and a destination on a local Manticore
// SOCKS listener. The privileged side chooses all filesystem paths and routes.
type Target struct {
	Name, Host string
	Port       int
}
type Report struct {
	Target
	Alias       string // effective short name when the requested name is already taken
	IP, Problem string
}
type event struct {
	Reports []Report
	Problem string
	Done    bool
}

func readReports(dec *json.Decoder, report func([]Report)) error {
	for {
		var e event
		if err := dec.Decode(&e); err != nil {
			return fmt.Errorf("라우팅 도우미 연결 종료: %w", err)
		}
		if e.Problem != "" {
			return errors.New(e.Problem)
		}
		if e.Done {
			return nil
		}
		report(e.Reports)
	}
}

func serve(input io.Reader, enc *json.Encoder) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates := make(chan []Target, 1)
	go func() {
		defer cancel()
		dec := json.NewDecoder(input)
		for {
			var next []Target
			if dec.Decode(&next) != nil {
				return
			}
			select {
			case <-updates:
			default:
			}
			select {
			case updates <- next:
			case <-ctx.Done():
				return
			}
		}
	}()
	err := relay(ctx, updates, func(r []Report) error { return enc.Encode(event{Reports: r}) })
	e := event{Done: true}
	if err != nil {
		e.Problem = err.Error()
	}
	return enc.Encode(e)
}
