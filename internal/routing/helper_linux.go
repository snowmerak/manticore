package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// pkexec passes private pipes to the helper. Closing stdin also cleans up
// routes when the unprivileged desktop process exits unexpectedly.
func Run(ctx context.Context, updates <-chan []Target, report func([]Report)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command("/usr/bin/pkexec", "--disable-internal-agent", exe, HelperFlag)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("pkexec: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer func() { _ = in.Close() }()
		enc := json.NewEncoder(in)
		for {
			select {
			case <-ctx.Done():
				return
			case next := <-updates:
				if enc.Encode(next) != nil {
					return
				}
			}
		}
	}()
	err = readReports(json.NewDecoder(out), report)
	cancel()
	if exit := cmd.Wait(); exit != nil {
		return fmt.Errorf("관리자 승인을 확인하세요: %w", exit)
	}
	return err
}

func Helper(args []string) error {
	if len(args) != 0 || os.Geteuid() != 0 {
		return errors.New("가상 어댑터에는 관리자 승인이 필요합니다")
	}
	return serve(os.Stdin, json.NewEncoder(os.Stdout))
}
